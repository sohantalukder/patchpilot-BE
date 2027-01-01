package dev.patchpilot.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/** A flag's answer for this device: the variant served and its value. */
public data class FlagResult(val variant: String, val value: ConfigValue)

/**
 * The values the app sees at one moment: the active signed revision (null [revisionId] means none) over the
 * embedded defaults. Immutable; [PatchPilotData.changes] emits a new one after each switch or withdrawal.
 */
public class DataSnapshot internal constructor(
    public val revisionId: String?,
    internal val remote: DataManifest?,
    internal val embedded: Embedded,
    internal val resourceDir: String?,
) {
    /** The signed value for key, else the embedded default; null when neither exists. */
    public fun value(key: String): ConfigValue? = remote?.config?.get(key) ?: embedded.config[key]

    /** The first value of type V: signed, then embedded. A signed value of another type is skipped, never cast. */
    internal inline fun <reified V : ConfigValue> pick(key: String): V? =
        remote?.config?.get(key) as? V ?: embedded.config[key] as? V

    internal fun flag(key: String): Flag? = remote?.flags?.firstOrNull { it.key == key }

    internal fun resource(path: String): String? =
        remote?.resources?.firstOrNull { it.path == path }?.let { "$resourceDir/${it.path}" }

    /** The screen `ui/<id>.json` of the active revision, checked and resolved; throws [Fail] when it isn't usable. */
    internal fun screen(id: String): SignedScreen {
        val m = remote ?: throw Fail("missing")
        val r = m.resources.firstOrNull { it.path == "ui/$id.json" } ?: throw Fail("missing")
        if (r.sizeBytes > Screens.MAX_BYTES) throw Fail("limit")
        val s = Screens.parse(Fs.read("$resourceDir/${r.path}") ?: throw Fail("missing"))
        if (s.id != id) throw Fail("parse")
        return Screens.resolve(s, m.config, m.resources.associate { it.path to it.contentType }) { "$resourceDir/$it" }
    }
}

/**
 * Signed remote config, feature flags and resources (data protocol v1) for one app build.
 *
 * Values come from the active signed revision, then the embedded defaults, then the default the caller passes.
 * Nothing unverified is ever used, and a failed refresh of any kind keeps the current values.
 *
 * @param embedded the bytes of PatchPilotData.embedded.json (see README).
 * @param directory a private directory the SDK owns, for its state and downloaded resources.
 * @param appVersion the store build's version, for `appVersion` flag conditions.
 */
public class PatchPilotData internal constructor(
    embedded: ByteArray,
    directory: String,
    private val appVersion: String,
    private val http: DataHttp,
    now: () -> Long,
) {
    public constructor(embedded: ByteArray, directory: String, appVersion: String, http: DataHttp = defaultHttp()) :
        this(embedded, directory, appVersion, http, ::nowSeconds)

    public companion object;

    private val engine = Engine(directory.trimEnd('/'), Embedded.parse(embedded), http, now)
    private val lock = Mutex()
    private val state = MutableStateFlow(snapshot())

    /** The current values, and every change to them. */
    public val changes: StateFlow<DataSnapshot> = state.asStateFlow()

    /** The random, app-scoped installation ID used for rollouts and flag splits. */
    public val installationId: String get() = engine.state.installationId

    public fun bool(key: String, default: Boolean): Boolean = state.value.pick<BoolValue>(key)?.value ?: default

    public fun int(key: String, default: Long): Long = state.value.pick<IntValue>(key)?.value ?: default

    public fun double(key: String, default: Double): Double = state.value.pick<DoubleValue>(key)?.value ?: default

    public fun string(key: String, default: String): String = state.value.pick<StringValue>(key)?.value ?: default

    /** A `json` value as JSON text, or null. */
    public fun json(key: String): String? = state.value.pick<JsonValue>(key)?.json

    /** The value for key as T (Boolean, Long, Double, String, or String for json), or null when absent or another type. */
    public inline fun <reified T : Any> config(key: String): T? = when (val v = changes.value.value(key)) {
        is BoolValue -> v.value
        is IntValue -> v.value
        is DoubleValue -> v.value
        is StringValue -> v.value
        is JsonValue -> v.json
        null -> null
    } as? T

    /**
     * Evaluates flag key on the device with the given attributes (they never leave it). Null when no active signed
     * revision defines the flag; the app then uses its own default.
     */
    public fun flag(key: String, attributes: Map<String, String> = emptyMap()): FlagResult? {
        val f = state.value.flag(key) ?: return null
        val e = engine.embedded
        val ctx = FlagContext(e.appId, e.platform, e.channel, appVersion, installationId, attributes)
        val variant = Flags.evaluate(f, ctx)
        return FlagResult(variant, f.variants.getValue(variant))
    }

    /** The local file of a resource of the active revision, or null. Hand SVG to an image decoder, never a web view. */
    public fun resource(path: String): String? = state.value.resource(path)

    /**
     * The signed UI screen [id] (ADR-0035, `ui/<id>.json` in the active revision), parsed and resolved for catalog
     * [Screens.CATALOG], or null. Null means show the app's built-in screen: there is no such screen, or it failed a
     * check; [screenFailure] says which. The resource file was verified against the signed manifest when it was
     * downloaded.
     */
    public fun screen(id: String): SignedScreen? = try { state.value.screen(id) } catch (_: Fail) { null }

    /** Why [screen] returns null for [id] ("missing", or a ui-v1 failure class), or null when it returns a screen. */
    public fun screenFailure(id: String): String? = try { state.value.screen(id); null } catch (f: Fail) { f.code }

    /** Checks for new signed data and switches to it when everything verifies. Never throws. */
    public suspend fun refresh(): RefreshResult = lock.withLock {
        withContext(Dispatchers.Default) {
            val result = engine.refresh()
            val next = snapshot()
            if (next.revisionId != state.value.revisionId) state.value = next
            result
        }
    }

    /**
     * Reports one app session to delivery-api (ADR-0039), for the dashboard's installations, reach, OS, SDK, app
     * version and country charts. Call it once per launch, and only if your privacy policy covers it. It sends the
     * IDs from the embedded file, the installation ID, the OS's major.minor version, this SDK's version and
     * [appVersion]; the server keeps the country of the address, never the address. True when delivery-api took it;
     * never throws, and a failed report is dropped.
     */
    public suspend fun reportSession(): Boolean =
        withContext(Dispatchers.Default) { Session.report(http, engine.embedded, installationId, appVersion, nowSeconds()) }

    /** The numeric App Store ID from the embedded file, or null when it has none. */
    public val appStoreId: String? get() = engine.embedded.appStoreId

    /**
     * Asks delivery-api whether the store has a newer build than [appVersion] (`POST /v1/store/check`). Throws the
     * platform's I/O exception on network errors and [Fail] on HTTP or parse errors. Prompting is up to the app; patchpilot-store wraps this with Play's answer.
     */
    public suspend fun storeStatus(): StoreStatus =
        withContext(Dispatchers.Default) { StoreCheck.run(http, engine.embedded, appVersion) }

    private fun snapshot(): DataSnapshot {
        val a = engine.state.active
        return DataSnapshot(a?.manifest?.revisionId, a?.manifest, engine.embedded, a?.let { engine.revisionDir(it.manifest.revisionId) })
    }
}
