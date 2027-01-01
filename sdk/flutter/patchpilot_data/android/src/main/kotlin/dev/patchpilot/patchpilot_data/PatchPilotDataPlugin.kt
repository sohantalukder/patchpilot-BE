package dev.patchpilot.patchpilot_data

import android.content.Context
import dev.patchpilot.data.BoolValue
import dev.patchpilot.data.DoubleValue
import dev.patchpilot.data.IntValue
import dev.patchpilot.data.JsonValue
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.StringValue
import dev.patchpilot.data.create
import dev.patchpilot.data.toJson
import io.flutter.embedding.engine.plugins.FlutterPlugin
import io.flutter.embedding.engine.plugins.activity.ActivityAware
import io.flutter.embedding.engine.plugins.activity.ActivityPluginBinding
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map

/** Forwards the Pigeon host API to the PatchPilot Kotlin data SDK; all verification happens there. */
class PatchPilotDataPlugin : FlutterPlugin, ActivityAware, PatchPilotDataHostApi {
    private lateinit var context: Context
    private var store: StoreHost? = null

    /** One SDK per process: it owns its state directory, and every Flutter engine shares it. */
    private val data: PatchPilotData get() = shared(context)

    override fun onAttachedToEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        context = binding.applicationContext
        PatchPilotDataHostApi.setUp(binding.binaryMessenger, this)
        store = StoreHost(context).also { PatchPilotStoreHostApi.setUp(binding.binaryMessenger, it) }
    }

    override fun onDetachedFromEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        PatchPilotDataHostApi.setUp(binding.binaryMessenger, null)
        PatchPilotStoreHostApi.setUp(binding.binaryMessenger, null)
        store = null
    }

    override fun onAttachedToActivity(binding: ActivityPluginBinding) {
        store?.activity = binding.activity
    }

    override fun onDetachedFromActivityForConfigChanges() {
        store?.activity = null
    }

    override fun onReattachedToActivityForConfigChanges(binding: ActivityPluginBinding) {
        store?.activity = binding.activity
    }

    override fun onDetachedFromActivity() {
        store?.activity = null
    }

    override fun getBool(key: String): Boolean? = (value(key) as? BoolValue)?.value

    override fun getInt(key: String): Long? = (value(key) as? IntValue)?.value

    override fun getDouble(key: String): Double? = (value(key) as? DoubleValue)?.value

    override fun getString(key: String): String? = (value(key) as? StringValue)?.value

    override fun getJson(key: String): String? = data.json(key)

    /** One read from one snapshot, so a refresh between calls can't mix revisions. */
    private fun value(key: String) = data.changes.value.value(key)

    override fun flag(key: String, attributes: Map<String, String>): FlagMessage? {
        val f = data.flag(key, attributes) ?: return null
        val value: Any = when (val v = f.value) {
            is BoolValue -> v.value
            is IntValue -> v.value
            is DoubleValue -> v.value
            is StringValue -> v.value
            is JsonValue -> v.json
        }
        return FlagMessage(f.variant, f.value.type, value)
    }

    override fun resource(path: String): String? = data.resource(path)

    override fun revisionId(): String? = data.changes.value.revisionId

    override fun screen(id: String): ScreenMessage =
        data.screen(id)?.let { ScreenMessage(json = it.toJson()) } ?: ScreenMessage(failure = data.screenFailure(id) ?: "missing")

    override suspend fun refresh(): RefreshMessage =
        data.refresh().let { RefreshMessage(it.status, it.revisionId, it.error) }

    override suspend fun reportSession(): Boolean = data.reportSession()

    override fun changes(): Flow<ChangeMessage> = data.changes.map { ChangeMessage(it.revisionId) }

    companion object {
        @Volatile private var instance: PatchPilotData? = null

        internal fun shared(context: Context): PatchPilotData =
            instance ?: synchronized(this) { instance ?: PatchPilotData.create(context).also { instance = it } }
    }
}
