package dev.patchpilot.data

/** What a refresh did. status: data_available, withdrawn, no_update, temporarily_unavailable or error. */
public data class RefreshResult(val status: String, val revisionId: String? = null, val error: String? = null)

/**
 * The data engine: check, verify, download, switch. Layout under [base]: state.json, revisions/<revisionId>/<paths>,
 * tmp/. Every state change is one atomic write of state.json, so a crash leaves the old revision or the new one.
 * Not thread-safe; [PatchPilotData] serializes calls.
 */
internal class Engine(
    private val base: String,
    val embedded: Embedded,
    private val http: DataHttp,
    private val now: () -> Long = ::nowSeconds,
) {
    companion object {
        private const val MAX_CHECK_RESPONSE = 4 * 1024 * 1024
    }

    private val revisions = "$base/revisions"
    private val tmp = "$base/tmp"
    private val stateFile = "$base/state.json"

    /** The current state; replaced only after it was written. */
    var state: State = load()
        private set

    fun revisionDir(revisionId: String) = "$revisions/$revisionId"

    fun refresh(): RefreshResult = try {
        doRefresh()
    } catch (f: Fail) {
        record(f.code)
        RefreshResult("error", error = f.code)
    } catch (e: Exception) {
        record("network")
        RefreshResult("error", error = "network")
    }

    private fun doRefresh(): RefreshResult {
        val st = state
        val trusted = trustedRoot(st)
        val body = JsonOut.write(
            linkedMapOf(
                "protocol" to 1L,
                "organizationId" to embedded.organizationId,
                "appId" to embedded.appId,
                "platform" to embedded.platform,
                "channel" to embedded.channel,
                "schema" to linkedMapOf("name" to embedded.schema.name, "major" to embedded.schema.major),
                "installationId" to st.installationId,
                "generation" to generation(st),
                "rootVersion" to trusted.version,
            ),
        ).encodeToByteArray()
        val res = http.post("${embedded.deliveryUrl}/v1/data/check", body, MAX_CHECK_RESPONSE)
        if (res.status == 503 || res.status == 429) return RefreshResult("temporarily_unavailable").also { record(null) }
        if (res.status != 200) throw Fail("http_${res.status}")
        val r = Protocol.fields(Json.parse(res.body), setOf("status", "deployment", "data", "roots", "resources"), setOf("status"))
        val kind = Protocol.str(r["status"])
        if (kind != "data_available" && kind != "withdrawn") return RefreshResult(kind).also { record(null) }

        // Newer roots first: everything after is verified against the newest trusted root.
        var root = trusted
        val newRoots = (r["roots"]?.let { Protocol.list(it) } ?: emptyList()).map { Protocol.envelope(it) }
        for (env in newRoots) root = Protocol.verifyRoot(root, env, now())
        val d = Data.verifyDeployment(root, Protocol.envelope(r["deployment"] ?: throw Fail("parse")), now())
        return if (kind == "withdrawn") withdraw(d, newRoots) else activate(d, r, root, newRoots)
    }

    private fun withdraw(d: DataDeployment, newRoots: List<Protocol.Envelope>): RefreshResult {
        if (!d.withdraw) throw Fail("parse")
        val st = state
        Data.checkDevice(d, embedded.appId, embedded.platform, embedded.schema, embedded.channel, generation(st), null)
        val gone = st.active?.takeIf { it.manifest.revisionId == d.revisionId || it.contentDigest == d.contentDigest }
        save(
            st.copy(
                roots = st.roots + newRoots,
                generations = st.generations + (embedded.target to d.generation),
                active = if (gone != null) null else st.active,
                lastError = null,
                lastCheck = now(),
            ),
        )
        gone?.let { Fs.delete(revisionDir(it.manifest.revisionId)) }
        return RefreshResult("withdrawn", d.revisionId)
    }

    private fun activate(d: DataDeployment, r: Map<String, Any?>, root: Protocol.Root, newRoots: List<Protocol.Envelope>): RefreshResult {
        if (d.withdraw) throw Fail("parse")
        val st = state
        val dataEnv = Protocol.envelope(r["data"] ?: throw Fail("parse"))
        Data.checkDevice(d, embedded.appId, embedded.platform, embedded.schema, embedded.channel, generation(st), dataEnv.payload)
        val m = Data.verifyData(root, dataEnv, now())
        Data.checkTarget(m, embedded.appId, embedded.platform, embedded.schema)
        if (m.revisionId != d.revisionId) throw Fail("digest")
        if (Protocol.bucket(embedded.appId, embedded.channel, d.rolloutSeed, st.installationId) >= d.rolloutBasisPoints) {
            return RefreshResult("no_update").also { record(null) }
        }
        val old = st.active
        val same = old?.manifest?.revisionId == m.revisionId
        if (!same) download(m, r)
        save(
            st.copy(
                roots = st.roots + newRoots,
                generations = st.generations + (embedded.target to d.generation),
                active = Active(embedded.target, d.generation, d.contentDigest, dataEnv.payload),
                lastError = null,
                lastCheck = now(),
            ),
        )
        if (old != null && !same) Fs.delete(revisionDir(old.manifest.revisionId))
        return RefreshResult("data_available", m.revisionId)
    }

    /**
     * Downloads every resource into tmp/, refusing more bytes than the signed size and checking SHA-256, then
     * renames the folder into revisions/. Nothing outside tmp/ changes until every file checked out.
     */
    private fun download(m: DataManifest, r: Map<String, Any?>) {
        val urls = HashMap<String, String>()
        for (raw in r["resources"]?.let { Protocol.list(it) } ?: emptyList()) {
            val o = Protocol.fields(raw, setOf("path", "url", "sha256", "sizeBytes", "expireTime"), setOf("path", "url"))
            urls[Protocol.str(o["path"])] = Protocol.str(o["url"])
        }
        val work = "$tmp/${Codec.hex(randomBytes(8))}"
        Fs.mkdirs(work)
        try {
            for (res in m.resources) {
                val url = urls[res.path] ?: throw Fail("parse")
                Urls.check(url)
                // shortcut: whole file in memory (at most 10 MiB, the signed limit); stream to disk if that limit grows.
                val bytes = try {
                    http.get(url, res.sizeBytes)
                } catch (f: Fail) {
                    throw if (f.code == "too_large") Fail("digest") else f
                }
                Data.checkBytes(res, bytes)
                val dest = "$work/${res.path}"
                Fs.mkdirs(dest.substringBeforeLast('/'))
                Fs.write(dest, bytes)
            }
            val final = revisionDir(m.revisionId)
            Fs.delete(final)
            Fs.mkdirs(revisions)
            if (!Fs.rename(work, final)) throw Fail("storage")
        } finally {
            Fs.delete(work)
        }
    }

    private fun generation(st: State) = st.generations[embedded.target] ?: 0L

    /** The newest trusted root: the embedded one, then every stored newer root re-verified in order. */
    private fun trustedRoot(st: State): Protocol.Root {
        var root = Protocol.embeddedRoot(embedded.root, embedded.appId)
        for (env in st.roots) root = Protocol.verifyRoot(root, env, now())
        return root
    }

    private fun record(error: String?) {
        try {
            save(state.copy(lastError = error, lastCheck = now()))
        } catch (e: Exception) {
            Unit
        }
    }

    private fun save(st: State) {
        Fs.mkdirs(base)
        writeAtomic(stateFile, st.toJson())
        state = st
    }

    /**
     * Loads the state. Missing or unreadable: a fresh one. A new embedded file (a new store build) changes nothing
     * stored, since data targets aren't tied to the binary and dropping generations would reopen replays: the
     * installation ID and every target's generation stay. Only the stored roots that still verify from the embedded
     * root are kept (the longest such prefix), and the active revision only while its target is the embedded one and
     * its files are intact. Leftover downloads and revision folders nothing refers to are deleted.
     */
    private fun load(): State {
        var st = try { Fs.read(stateFile)?.let { State.parse(it) } } catch (e: Exception) { null }
            ?: State.fresh(Codec.base64Encode(randomBytes(24)).replace('+', '-').replace('/', '_'))
        st = st.copy(roots = verifiedRoots(st.roots))
        val a = st.active
        if (a != null && (a.target != embedded.target || !intact(a))) st = st.copy(active = null)
        Fs.delete(tmp)
        val keep = st.active?.manifest?.revisionId
        Fs.list(revisions).filter { it != keep }.forEach { Fs.delete("$revisions/$it") }
        return try {
            Fs.mkdirs(base)
            writeAtomic(stateFile, st.toJson())
            st
        } catch (e: Exception) {
            st
        }
    }

    /** The longest prefix of roots that verifies, in order, from the embedded root. */
    private fun verifiedRoots(roots: List<Protocol.Envelope>): List<Protocol.Envelope> {
        var root = try { Protocol.embeddedRoot(embedded.root, embedded.appId) } catch (e: Exception) { return emptyList() }
        val kept = ArrayList<Protocol.Envelope>()
        for (env in roots) {
            root = try { Protocol.verifyRoot(root, env, now()) } catch (e: Exception) { break }
            kept += env
        }
        return kept
    }

    private fun intact(a: Active): Boolean = a.manifest.resources.all { res ->
        val bytes = Fs.read("${revisionDir(a.manifest.revisionId)}/${res.path}")
        bytes != null && bytes.size.toLong() == res.sizeBytes && Codec.sha256Hex(bytes) == res.sha256
    }
}
