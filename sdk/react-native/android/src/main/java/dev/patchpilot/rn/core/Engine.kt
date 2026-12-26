package dev.patchpilot.rn.core

import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.io.RandomAccessFile
import java.net.URI
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/** The network, kept behind an interface so the engine runs (and is tested) on a plain JVM. */
interface Http {
    /** POSTs a JSON body; returns the status and at most maxBytes of the response body. */
    fun postJson(url: String, body: ByteArray, maxBytes: Int): Pair<Int, ByteArray>

    /** GETs url and hands the body to read; throws on any status but 200. */
    fun get(url: String, read: (InputStream) -> Unit)
}

/** The build-time configuration from PatchPilot.embedded.json (ADR-0016 §3). */
class Embedded(
    val deliveryUrl: String,
    val organizationId: String,
    val appId: String,
    val platform: String,
    val runtimeId: String,
    val channel: String,
    val root: Protocol.Envelope,
    /** SHA-256 of the file, part of the binary identity. */
    val digest: String,
    /** Whether the build may send events (ADR-0017 §4); off when the field is missing. */
    val telemetry: Boolean = false,
) {
    companion object {
        fun parse(bytes: ByteArray): Embedded {
            val o = Protocol.fields(
                Json.parse(bytes),
                setOf("schema", "deliveryUrl", "organizationId", "appId", "platform", "runtimeId", "fingerprint", "channel", "telemetry", "root"),
                setOf("schema", "deliveryUrl", "organizationId", "appId", "platform", "runtimeId", "fingerprint", "channel", "root"),
            )
            val telemetry = o["telemetry"]?.let { it as? Boolean ?: throw Fail("parse") } ?: false
            if (Protocol.long(o["schema"]) != 1L) throw Fail("parse")
            val ids = listOf("organizationId", "appId", "runtimeId").map { Protocol.str(o[it]) }
            if (ids.any { !Codec.isUuid(it) }) throw Fail("parse")
            val platform = Protocol.str(o["platform"])
            if (platform != "android" && platform != "ios") throw Fail("parse")
            val url = Protocol.str(o["deliveryUrl"]).trimEnd('/')
            Engine.checkUrl(url)
            return Embedded(url, ids[0], ids[1], platform, ids[2], Protocol.str(o["channel"]), Protocol.envelope(o["root"]), Codec.hex(Codec.sha256(bytes)), telemetry)
        }
    }
}

/** What a check did, for the JavaScript API and diagnostics. */
data class CheckResult(val status: String, val updateId: String? = null, val error: String? = null)

/**
 * The update engine (ADR-0016 §5–§7): state, startup recovery, check, download, withdrawal and promotion.
 *
 * Layout under [base]: state.json, state.lock, updates/<updateId>/<artifact paths>, tmp/. Every state change
 * happens under an in-process lock plus an exclusive file lock, and is written atomically.
 */
class Engine(
    private val base: File,
    val embedded: Embedded,
    /** Identifies the store build (version code and install time on Android); a change drops downloaded updates. */
    binaryVersion: String,
    private val http: Http,
    private val now: () -> Long = { System.currentTimeMillis() / 1000 },
    /** OS and SDK version for event batches; unset fields are left out. */
    private val device: DeviceInfo = DeviceInfo(),
) {
    companion object {
        const val MAX_ATTEMPTS = 2
        private const val MAX_CHECK_RESPONSE = 4 * 1024 * 1024
        private val LOOPBACK = setOf("127.0.0.1", "localhost", "[::1]", "::1")

        /** https, or plain http only to this device's loopback (local testing through adb reverse or a simulator). */
        fun checkUrl(url: String) {
            val u = try { URI(url) } catch (e: Exception) { throw Fail("url") }
            val ok = u.scheme == "https" || (u.scheme == "http" && u.host in LOOPBACK)
            if (!ok || u.host.isNullOrEmpty() || u.userInfo != null) throw Fail("url")
        }
    }

    private val binary = "${embedded.runtimeId}:${embedded.digest}:$binaryVersion"
    private val lock = ReentrantLock()
    private val updates = File(base, "updates")
    private val tmp = File(base, "tmp")
    private val stateFile = File(base, "state.json")
    private val events = Events(base, embedded.telemetry)

    /** The update this process launched, if any. Set by [launchBundle]. */
    @Volatile var launched: Installed? = null
        private set

    // ---- startup ----

    /**
     * Picks the bundle to start, before React exists (ADR-0016 §6). Returns the entry file of a verified update,
     * or null for the embedded bundle. Never throws: any problem means the embedded bundle.
     */
    fun launchBundle(): File? = try {
        locked {
            var st = load()
            tmp.deleteRecursively()
            var pick: Installed? = null
            val t = now()
            st.candidate?.let { c ->
                st = when {
                    c.attempts >= MAX_ATTEMPTS -> drop(st.copy(candidate = null).quarantine(c.updateId, "update ${c.updateId} wasn't confirmed healthy after $MAX_ATTEMPTS starts"), c)
                        .also { events.add("update_rolled_back", t, c.updateId, "unhealthy") }
                    !filesIntact(c) -> drop(st.copy(candidate = null).quarantine(c.updateId, "update ${c.updateId} files changed on disk"), c)
                        .also { events.add("update_rolled_back", t, c.updateId, "files_changed") }
                    else -> c.withAttempts(c.attempts + 1).let { next ->
                        pick = next
                        if (next.attempts == 1) events.add("update_started", t, next.updateId)
                        st.copy(candidate = next)
                    }
                }
            }
            if (pick == null) st.current?.let { c ->
                if (filesIntact(c)) {
                    pick = c
                } else {
                    st = drop(st.copy(current = null).quarantine(c.updateId, "update ${c.updateId} files changed on disk"), c)
                    events.add("update_rolled_back", t, c.updateId, "files_changed")
                }
            }
            events.add("session_start", t, pick?.updateId)
            save(st)
            // Folders no update refers to any more (a replaced candidate that was running, say) go now.
            val keep = setOfNotNull(st.current?.updateId, st.candidate?.updateId)
            updates.listFiles()?.filter { it.name !in keep }?.forEach { it.deleteRecursively() }
            launched = pick
            pick?.let { File(dir(it.updateId), it.entry) }
        }
    } catch (e: Exception) {
        launched = null
        null
    }

    /**
     * Promotes the launched candidate to current once JavaScript reported health and the stability window passed.
     * Older updates are deleted; the embedded bundle always stays.
     */
    fun promote() = locked {
        val st = load()
        val c = st.candidate
        val running = launched
        if (c != null && running != null && c.updateId == running.updateId) {
            val old = st.current
            save(st.copy(current = c.withAttempts(0), candidate = null, lastError = null))
            events.add("update_healthy", now(), c.updateId)
            if (old != null && old.updateId != c.updateId) dir(old.updateId).deleteRecursively()
        }
    }

    // ---- check and download ----

    /** Asks the delivery API for an update and stages it for the next launch, then sends queued events. Never throws. */
    fun check(): CheckResult {
        val result = try {
            doCheck()
        } catch (f: Fail) {
            record("check failed: ${f.code}")
            CheckResult("error", error = f.code)
        } catch (e: Exception) {
            record("check failed: ${e.javaClass.simpleName}")
            CheckResult("error", error = "network")
        }
        sendEvents()
        return result
    }

    /** Turns events on or off for this installation; off deletes queued events. */
    fun setTelemetry(on: Boolean) = locked { events.setEnabled(on) }

    /**
     * Sends the oldest queued events (ADR-0017 §1). A stored (202) or unfixable (400, 413) batch leaves the queue;
     * anything else keeps it for the next check. Never throws.
     */
    private fun sendEvents() {
        try {
            val (installationId, batch) = locked { load().installationId to events.peek() }
            if (batch.isEmpty()) return
            val body = JsonOut.write(
                linkedMapOf<String, Any?>(
                    "protocol" to 1L,
                    "organizationId" to embedded.organizationId,
                    "appId" to embedded.appId,
                    "platform" to embedded.platform,
                    "runtimeId" to embedded.runtimeId,
                    "channel" to embedded.channel,
                    "installationId" to installationId,
                ).apply {
                    DeviceInfo.majorMinor(device.osVersion)?.let { put("osVersion", it) }
                    device.sdkVersion?.let { put("sdkVersion", it) }
                    put("events", batch)
                },
            ).toByteArray(Charsets.UTF_8)
            val (status, _) = http.postJson("${embedded.deliveryUrl}/v1/events", body, 4096)
            if (status == 202 || status == 400 || status == 413) locked { events.remove(batch.map { it["id"] }.toSet()) }
        } catch (e: Exception) {
            Unit
        }
    }

    private fun doCheck(): CheckResult {
        val st0 = locked { load() }
        val trusted = trustedRoot(st0)
        val body = JsonOut.write(
            linkedMapOf(
                "protocol" to 1L,
                "organizationId" to embedded.organizationId,
                "appId" to embedded.appId,
                "platform" to embedded.platform,
                "runtimeId" to embedded.runtimeId,
                "channel" to embedded.channel,
                "installationId" to st0.installationId,
                "generation" to st0.generation,
                "rootVersion" to trusted.version,
            ),
        ).toByteArray(Charsets.UTF_8)
        val (status, bytes) = http.postJson("${embedded.deliveryUrl}/v1/check", body, MAX_CHECK_RESPONSE)
        if (status == 503 || status == 429) return CheckResult("temporarily_unavailable").also { record(null) }
        if (status != 200) throw Fail("http_$status")
        val r = Protocol.fields(Json.parse(bytes), setOf("status", "deployment", "content", "roots", "downloads"), setOf("status"))
        val kind = Protocol.str(r["status"])
        if (kind != "update_available" && kind != "withdrawn") return CheckResult(kind).also { record(null) }

        // Newer roots first: everything after is verified against the newest trusted root.
        var root = trusted
        val newRoots = (r["roots"]?.let { Protocol.list(it) } ?: emptyList()).map { Protocol.envelope(it) }
        for (env in newRoots) root = Protocol.verifyRoot(root, env, now())
        val deployment = Protocol.envelope(r["deployment"] ?: throw Fail("parse"))
        if (deployment.payloadType != Protocol.DEPLOYMENT_TYPE) throw Fail("payload_type")
        val d = Protocol.verifyDeployment(root, deployment, now())

        return if (kind == "withdrawn") withdraw(d, newRoots) else stage(d, r, root, newRoots)
    }

    private fun withdraw(d: Protocol.Deployment, newRoots: List<Protocol.Envelope>): CheckResult {
        if (!d.withdraw) throw Fail("parse")
        return locked {
            var st = load()
            Protocol.checkDevice(d, embedded.appId, embedded.platform, embedded.runtimeId, embedded.channel, st.generation, null)
            val hit = { i: Installed? -> i != null && (i.updateId == d.updateId || i.contentDigest == d.contentDigest) }
            val gone = listOfNotNull(st.current?.takeIf(hit), st.candidate?.takeIf(hit))
            st = st.copy(
                generation = d.generation,
                roots = st.roots + newRoots,
                current = st.current?.takeUnless(hit),
                candidate = st.candidate?.takeUnless(hit),
                lastError = null,
                lastCheck = now(),
            )
            save(st)
            gone.forEach { if (it.updateId != launched?.updateId) dir(it.updateId).deleteRecursively() }
            CheckResult("withdrawn", d.updateId)
        }
    }

    private fun stage(d: Protocol.Deployment, r: Map<String, Any?>, root: Protocol.Root, newRoots: List<Protocol.Envelope>): CheckResult {
        if (d.withdraw) throw Fail("parse")
        val content = Protocol.envelope(r["content"] ?: throw Fail("parse"))
        val st0 = locked { load() }
        Protocol.checkDevice(d, embedded.appId, embedded.platform, embedded.runtimeId, embedded.channel, st0.generation, content.payload)
        val m = Protocol.verifyContent(root, content, now())
        Protocol.checkTarget(m, embedded.appId, embedded.platform, embedded.runtimeId)
        if (m.updateId != d.updateId) throw Fail("digest")
        if (Protocol.bucket(embedded.appId, embedded.channel, d.rolloutSeed, st0.installationId) >= d.rolloutBasisPoints) {
            return CheckResult("no_update").also { record(null) }
        }
        if (m.updateId in st0.quarantined) return CheckResult("quarantined", m.updateId).also { record(null) }

        val have = listOfNotNull(st0.current, st0.candidate).firstOrNull { it.updateId == m.updateId }
        if (have == null) {
            try {
                download(m, r)
            } catch (e: Exception) {
                locked { events.add("update_download_failed", now(), m.updateId, events.downloadError((e as? Fail)?.code ?: "network")) }
                throw e
            }
            locked { events.add("update_downloaded", now(), m.updateId) }
        }
        val installed = Installed(m.updateId, d.generation, d.contentDigest, m.entry, m.artifacts)
        locked {
            val st = load()
            if (d.generation <= st.generation) throw Fail("generation")
            val next = when {
                st.current?.updateId == m.updateId -> st.copy(current = installed, candidate = null)
                st.candidate?.updateId == m.updateId -> st.copy(candidate = installed.withAttempts(st.candidate.attempts))
                else -> st.copy(candidate = installed)
            }
            // The previous candidate, if replaced and not running, is no longer needed.
            st.candidate?.takeIf { it.updateId != m.updateId && it.updateId != launched?.updateId }?.let { dir(it.updateId).deleteRecursively() }
            save(next.copy(generation = d.generation, roots = st.roots + newRoots, lastError = null, lastCheck = now()))
        }
        return CheckResult("update_available", m.updateId)
    }

    /** Downloads every file into tmp/, checking size and SHA-256 while streaming, then renames the folder into place. */
    private fun download(m: Protocol.Manifest, r: Map<String, Any?>) {
        val urls = HashMap<String, String>()
        for (raw in Protocol.list(r["downloads"] ?: throw Fail("parse"))) {
            val o = Protocol.fields(raw, setOf("path", "url", "sha256", "sizeBytes", "expireTime"))
            urls[Protocol.str(o["path"])] = Protocol.str(o["url"])
        }
        val total = m.artifacts.sumOf { it.sizeBytes }
        base.mkdirs()
        if (base.usableSpace < total + 16L * 1024 * 1024) throw Fail("storage")
        val work = File(tmp, "${m.updateId}-${SecureRandom().nextInt(Int.MAX_VALUE)}")
        work.mkdirs()
        try {
            for (a in m.artifacts) {
                val url = urls[a.path] ?: throw Fail("parse")
                checkUrl(url)
                val dest = File(work, a.path)
                dest.parentFile?.mkdirs()
                http.get(url) { input -> copyChecked(input, dest, a) }
            }
            val final = dir(m.updateId)
            final.deleteRecursively()
            updates.mkdirs()
            if (!work.renameTo(final)) throw Fail("storage")
        } finally {
            work.deleteRecursively()
        }
    }

    private fun copyChecked(input: InputStream, dest: File, a: Protocol.Artifact) {
        val md = MessageDigest.getInstance("SHA-256")
        var n = 0L
        FileOutputStream(dest).use { out ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val k = input.read(buf)
                if (k < 0) break
                n += k
                if (n > a.sizeBytes) throw Fail("digest")
                md.update(buf, 0, k)
                out.write(buf, 0, k)
            }
            out.fd.sync()
        }
        if (n != a.sizeBytes || Codec.hex(md.digest()) != a.sha256) throw Fail("digest")
    }

    // ---- status ----

    fun status(): Map<String, Any?> = locked {
        val st = load()
        linkedMapOf(
            "running" to (launched?.updateId ?: "embedded"),
            "currentUpdateId" to st.current?.updateId,
            "pendingUpdateId" to st.candidate?.updateId,
            "generation" to st.generation,
            "channel" to embedded.channel,
            "runtimeId" to embedded.runtimeId,
            "installationId" to st.installationId,
            "quarantined" to st.quarantined,
            "lastError" to st.lastError,
            "lastCheck" to st.lastCheck,
            "telemetry" to events.enabled,
        )
    }

    // ---- internals ----

    /** The newest trusted root: the embedded one, then every stored newer root re-verified in order. */
    private fun trustedRoot(st: State): Protocol.Root {
        var root = Protocol.embeddedRoot(embedded.root, embedded.appId)
        for (env in st.roots) root = Protocol.verifyRoot(root, env, now())
        return root
    }

    private fun filesIntact(i: Installed): Boolean = i.artifacts.all { a ->
        val f = File(dir(i.updateId), a.path)
        f.isFile && f.length() == a.sizeBytes && Codec.hex(sha256File(f)) == a.sha256
    }

    private fun sha256File(f: File): ByteArray {
        val md = MessageDigest.getInstance("SHA-256")
        f.inputStream().use { input ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val k = input.read(buf)
                if (k < 0) break
                md.update(buf, 0, k)
            }
        }
        return md.digest()
    }

    private fun drop(st: State, i: Installed): State {
        dir(i.updateId).deleteRecursively()
        return st
    }

    private fun dir(updateId: String) = File(updates, updateId)

    private fun record(error: String?) = try {
        locked { save(load().copy(lastError = error, lastCheck = now())) }
    } catch (e: Exception) {
        Unit
    }

    /**
     * Loads the state. Missing, unreadable or from another store build: a fresh state, keeping the installation ID
     * when it can be read, and deleting downloaded updates.
     */
    private fun load(): State {
        val old = try { if (stateFile.isFile) State.parse(stateFile.readBytes()) else null } catch (e: Exception) { null }
        if (old != null && old.binary == binary) {
            // A stored root chain that no longer verifies (tampering, or an expired root) is dropped.
            return try { trustedRoot(old); old } catch (e: Fail) { old.copy(roots = emptyList()) }
        }
        updates.deleteRecursively()
        return State.fresh(binary, old?.installationId ?: newInstallationId())
    }

    private fun save(st: State) {
        base.mkdirs()
        val t = File(base, "state.json.tmp")
        FileOutputStream(t).use { out ->
            out.write(st.toJson().toByteArray(Charsets.UTF_8))
            out.fd.sync()
        }
        if (!t.renameTo(stateFile)) throw Fail("storage")
    }

    private fun newInstallationId(): String {
        val b = ByteArray(24)
        SecureRandom().nextBytes(b)
        return Codec.base64Encode(b).replace('+', '-').replace('/', '_')
    }

    private fun <T> locked(block: () -> T): T = lock.withLock {
        base.mkdirs()
        RandomAccessFile(File(base, "state.lock"), "rw").use { raf ->
            raf.channel.lock().use { block() }
        }
    }
}
