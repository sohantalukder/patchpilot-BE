package dev.patchpilot.rn.core

import java.io.ByteArrayInputStream
import java.io.File
import java.io.InputStream
import java.nio.file.Files
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import kotlin.system.exitProcess

/**
 * Engine scenarios on a plain JVM with real signatures and a fake network: staging, promotion, crash quarantine,
 * tampering, replay, bad downloads, withdrawal, store upgrades and outages (ADR-0016 §5–§7).
 */
private const val APP = "11111111-1111-4111-8111-111111111111"
private const val ORG = "22222222-2222-4222-8222-222222222222"
private const val RUNTIME = "33333333-3333-4333-8333-333333333333"
private const val SEED = "seed-for-engine-tests"

private fun key(): KeyPair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
private fun kid(k: KeyPair) = Codec.hex(Codec.sha256(k.public.encoded))

private fun sign(type: String, payload: String, vararg keys: KeyPair): Map<String, Any?> {
    val body = payload.toByteArray()
    return linkedMapOf(
        "payloadType" to type,
        "payload" to Codec.base64Encode(body),
        "signatures" to keys.map { k ->
            val s = Signature.getInstance("SHA256withECDSA").apply { initSign(k.private); update(Protocol.pae(type, body)) }
            linkedMapOf("keyid" to kid(k), "sig" to Codec.base64Encode(s.sign()))
        },
    )
}

private class Keys(val root: KeyPair = key(), val content: KeyPair = key(), val deploy: KeyPair = key())

private fun rootDoc(k: Keys, version: Long = 1): Map<String, Any?> {
    val keys = listOf(k.root, k.content, k.deploy).associate { kid(it) to linkedMapOf("alg" to "ecdsa-p256-sha256", "publicKey" to Codec.base64Encode(it.public.encoded)) }
    val payload = JsonOut.write(
        linkedMapOf(
            "schema" to 1L, "version" to version, "appId" to APP, "expiresAt" to "2099-01-01T00:00:00Z", "keys" to keys,
            "roles" to linkedMapOf(
                "root" to linkedMapOf("keyids" to listOf(kid(k.root)), "threshold" to 1L),
                "content" to linkedMapOf("keyids" to listOf(kid(k.content)), "threshold" to 1L),
                "deployment" to linkedMapOf("keyids" to listOf(kid(k.deploy)), "threshold" to 1L, "channels" to listOf("production", "staging")),
            ),
        ),
    )
    return sign(Protocol.ROOT_TYPE, payload, k.root)
}

private class Update(val id: String, val files: Map<String, ByteArray>) {
    val manifest: String = JsonOut.write(
        linkedMapOf(
            "manifestVersion" to 1L, "appId" to APP, "platform" to "android", "runtimeId" to RUNTIME, "updateId" to id,
            "format" to "rn-hermes-bundle-v1", "entry" to "index.android.bundle",
            "dataSchema" to linkedMapOf("from" to 0L, "to" to 0L),
            "artifacts" to files.keys.sorted().map { p -> linkedMapOf("path" to p, "sha256" to Codec.hex(Codec.sha256(files.getValue(p))), "sizeBytes" to files.getValue(p).size.toLong()) },
            "createdAt" to "2026-12-25T00:00:00Z",
        ),
    )
}

private fun deployment(u: Update, gen: Long, action: String = "activate", bp: Long = 10000, channel: String = "production"): String = JsonOut.write(
    linkedMapOf(
        "deploymentVersion" to 1L, "deploymentId" to "44444444-4444-4444-8444-444444444444", "appId" to APP, "platform" to "android",
        "runtimeId" to RUNTIME, "channel" to channel, "generation" to gen, "action" to action, "updateId" to u.id,
        "contentDigest" to Codec.hex(Codec.sha256(u.manifest.toByteArray())), "rolloutBasisPoints" to bp, "rolloutSeed" to SEED,
        "notBefore" to "2026-01-01T00:00:00Z", "expiresAt" to "2026-12-31T00:00:00Z", "policyVersion" to 1L, "approvalDigest" to "ab".repeat(32),
    ),
)

private class FakeHttp : Http {
    var check: () -> Pair<Int, String> = { 200 to """{"status":"no_update"}""" }
    var events: () -> Int = { 202 }
    val blobs = HashMap<String, ByteArray>()
    var lastBody = ""
    val eventBodies = ArrayList<String>()
    override fun postJson(url: String, body: ByteArray, maxBytes: Int): Pair<Int, ByteArray> {
        if (url.endsWith("/v1/events")) {
            eventBodies += String(body)
            return events() to ByteArray(0)
        }
        lastBody = String(body)
        return check().let { (s, b) -> s to b.toByteArray() }
    }
    override fun get(url: String, read: (InputStream) -> Unit) = read(ByteArrayInputStream(blobs[url] ?: throw java.io.IOException("404")))
}

private fun offer(http: FakeHttp, k: Keys, u: Update, gen: Long, bp: Long = 10000, signer: KeyPair = k.deploy, urlBase: String = "https://cdn.test") {
    val downloads = u.files.keys.sorted().map { p ->
        http.blobs["$urlBase/${u.id}/$p"] = u.files.getValue(p)
        linkedMapOf("path" to p, "url" to "$urlBase/${u.id}/$p", "sha256" to Codec.hex(Codec.sha256(u.files.getValue(p))), "sizeBytes" to u.files.getValue(p).size.toLong(), "expireTime" to "2026-12-25T01:00:00Z")
    }
    val body = JsonOut.write(
        linkedMapOf(
            "status" to "update_available",
            "deployment" to sign(Protocol.DEPLOYMENT_TYPE, deployment(u, gen, bp = bp), signer),
            "content" to sign(Protocol.CONTENT_TYPE, u.manifest, k.content),
            "downloads" to downloads,
        ),
    )
    http.check = { 200 to body }
}

private var failures = 0
private fun expect(name: String, ok: Boolean) {
    println("${if (ok) "ok  " else "FAIL"} $name")
    if (!ok) failures++
}

fun main() {
    val k = Keys()
    val base = Files.createTempDirectory("pp-engine").toFile()
    val embeddedJson = JsonOut.write(
        linkedMapOf(
            "schema" to 1L, "deliveryUrl" to "https://updates.test", "organizationId" to ORG, "appId" to APP, "platform" to "android",
            "runtimeId" to RUNTIME, "fingerprint" to "rn1-" + "0".repeat(64), "channel" to "production", "root" to rootDoc(k),
        ),
    )
    val embedded = Embedded.parse(embeddedJson.toByteArray())
    val http = FakeHttp()
    val now = { Codec.time("2026-12-25T00:00:00Z") }
    fun engine(binary: String = "1") = Engine(base, embedded, binary, http, now)

    // 1. Fresh install runs the embedded bundle; a check with nothing to do changes nothing.
    var e = engine()
    expect("fresh install launches the embedded bundle", e.launchBundle() == null)
    expect("no_update is reported", e.check().status == "no_update")
    expect("check request carries the target and generation 0", http.lastBody.contains("\"runtimeId\":\"$RUNTIME\"") && http.lastBody.contains("\"generation\":0"))

    // 2. An offered update is verified, downloaded and staged for the next launch only.
    val u1 = Update("55555555-5555-4555-8555-555555555555", mapOf("index.android.bundle" to "bundle-one".toByteArray(), "drawable-mdpi/logo.png" to byteArrayOf(1, 2, 3)))
    offer(http, k, u1, gen = 1)
    expect("update_available stages u1", e.check() == CheckResult("update_available", u1.id))
    expect("the running process keeps the embedded bundle", e.status()["running"] == "embedded")

    // 3. Next launch runs the candidate; health plus the stability window promotes it.
    e = engine()
    val f1 = e.launchBundle()
    expect("candidate launches from its verified entry file", f1 != null && f1.readText() == "bundle-one" && File(f1.parentFile, "drawable-mdpi/logo.png").isFile)
    e.promote()
    expect("promote makes u1 current", e.status()["currentUpdateId"] == u1.id && e.status()["pendingUpdateId"] == null)

    // 4. Replaying the same deployment (same generation) is refused and changes nothing.
    expect("replayed generation is refused", e.check().error == "generation")

    // 5. A bad download is refused before anything is staged.
    val u2 = Update("66666666-6666-4666-8666-666666666666", mapOf("index.android.bundle" to "bundle-two".toByteArray()))
    offer(http, k, u2, gen = 2)
    http.blobs["https://cdn.test/${u2.id}/index.android.bundle"] = "bundle-twX".toByteArray()
    expect("altered download is refused", e.check().error == "digest")
    expect("nothing staged and temp files cleaned", e.status()["pendingUpdateId"] == null && (File(base, "tmp").listFiles()?.isEmpty() ?: true))

    // 6. A deployment signed by the content key is refused (threshold).
    offer(http, k, u2, gen = 2, signer = k.content)
    expect("deployment signed by the wrong role is refused", e.check().error == "threshold")

    // 7. Download URLs must be https (or loopback http).
    offer(http, k, u2, gen = 2, urlBase = "http://cdn.test")
    expect("plain http download outside loopback is refused", e.check().error == "url")

    // 8. A candidate that never reports health is quarantined after two starts; the last good update runs again.
    offer(http, k, u2, gen = 2)
    expect("u2 staged", e.check().updateId == u2.id)
    expect("start 1 runs u2", engine().launchBundle()?.readText() == "bundle-two")
    expect("start 2 runs u2", engine().launchBundle()?.readText() == "bundle-two")
    e = engine()
    expect("start 3 quarantines u2 and runs u1", e.launchBundle()?.readText() == "bundle-one")
    @Suppress("UNCHECKED_CAST")
    expect("u2 is quarantined and deleted", (e.status()["quarantined"] as List<String>).contains(u2.id) && !File(base, "updates/${u2.id}").exists())
    offer(http, k, u2, gen = 3)
    expect("a quarantined update is not downloaded again", e.check().status == "quarantined")

    // 9. Files changed on disk: the update is quarantined and the embedded bundle runs.
    File(base, "updates/${u1.id}/index.android.bundle").writeText("evil")
    e = engine()
    expect("tampered current update falls back to embedded", e.launchBundle() == null && e.status()["currentUpdateId"] == null)

    // 10. Withdrawal removes the named update.
    val u3 = Update("77777777-7777-4777-8777-777777777777", mapOf("index.android.bundle" to "bundle-three".toByteArray()))
    offer(http, k, u3, gen = 4)
    expect("u3 staged", e.check().updateId == u3.id)
    e = engine(); e.launchBundle(); e.promote()
    val w = JsonOut.write(linkedMapOf("status" to "withdrawn", "deployment" to sign(Protocol.DEPLOYMENT_TYPE, deployment(u3, 5, action = "withdraw"), k.deploy)))
    http.check = { 200 to w }
    expect("withdrawal is accepted", e.check().status == "withdrawn")
    expect("after withdrawal the embedded bundle runs", engine().launchBundle() == null)

    // 11. Outage and network errors keep everything as it is.
    http.check = { 503 to "" }
    expect("503 is temporarily_unavailable", engine().check().status == "temporarily_unavailable")
    http.check = { throw java.io.IOException("offline") }
    expect("offline is an error that changes nothing", engine().check().error == "network")

    // 12. Outside the rollout: the bucket check on the device declines.
    val st = String(File(base, "state.json").readBytes())
    val inst = Regex("\"installationId\":\"([^\"]+)\"").find(st)!!.groupValues[1]
    val b = Protocol.bucket(APP, "production", SEED, inst)
    if (b > 0) {
        offer(http, k, u3, gen = 6, bp = b.toLong())
        expect("installation outside the rollout gets no_update", engine().check().status == "no_update")
    }

    // 13. A new store build drops downloaded updates but keeps the installation ID.
    offer(http, k, u3, gen = 7)
    engine().check()
    e = engine("2")
    expect("store upgrade launches embedded", e.launchBundle() == null)
    expect("store upgrade resets state but keeps the installation", e.status()["installationId"] == inst && e.status()["generation"] == 0L && e.status()["pendingUpdateId"] == null)

    // 14. Telemetry is off unless the build turns it on: nothing above sent an event.
    expect("no events without telemetry in the embedded config", http.eventBodies.isEmpty() && !File(base, "events.json").exists())
    base.deleteRecursively()

    // 15. With telemetry on, lifecycle events are queued and sent after a check (ADR-0017).
    val tBase = Files.createTempDirectory("pp-telemetry").toFile()
    val tEmbedded = Embedded.parse(embeddedJson.replace("\"channel\":\"production\"", "\"channel\":\"production\",\"telemetry\":true").toByteArray())
    val th = FakeHttp()
    fun tEngine() = Engine(tBase, tEmbedded, "1", th, now)
    fun sentTypes() = th.eventBodies.flatMap { Regex("\"type\":\"([a-z_]+)\"").findAll(it).map { m -> m.groupValues[1] }.toList() }
    var te = tEngine()
    te.launchBundle()
    offer(th, k, u1, gen = 1)
    te.check()
    expect("session and download are sent after the check", sentTypes() == listOf("session_start", "update_downloaded"))
    val firstBatch = th.eventBodies.last()
    expect("a batch names the target and installation and nothing else", firstBatch.contains("\"runtimeId\":\"$RUNTIME\"") &&
        firstBatch.contains("\"installationId\":") && !firstBatch.contains("deliveryUrl") && Regex("\"[a-zA-Z]+\":").findAll(firstBatch).map { it.value }.toSet() ==
        setOf("\"protocol\":", "\"organizationId\":", "\"appId\":", "\"platform\":", "\"runtimeId\":", "\"channel\":", "\"installationId\":", "\"events\":", "\"id\":", "\"type\":", "\"time\":", "\"updateId\":"))
    te = tEngine(); te.launchBundle(); te.promote()
    th.events = { 503 }
    th.check = { 200 to """{"status":"no_update"}""" }
    te.check()
    th.events = { 202 }
    th.eventBodies.clear()
    te.check()
    expect("a refused batch (503) is sent again with the start, session and health", sentTypes() == listOf("update_started", "session_start", "update_healthy"))
    th.eventBodies.clear()
    te.check()
    expect("a stored batch is not sent twice", th.eventBodies.isEmpty())
    val u4 = Update("88888888-8888-4888-8888-888888888888", mapOf("index.android.bundle" to "bundle-four".toByteArray()))
    offer(th, k, u4, gen = 2)
    th.blobs["https://cdn.test/${u4.id}/index.android.bundle"] = "bundle-fouX".toByteArray()
    te.check()
    expect("a failed download is reported with its code", th.eventBodies.last().contains("\"type\":\"update_download_failed\"") && th.eventBodies.last().contains("\"error\":\"digest\""))
    th.check = { 200 to """{"status":"no_update"}""" }
    th.events = { 400 }
    tEngine().launchBundle()
    te.check()
    th.events = { 202 }
    th.eventBodies.clear()
    te.check()
    expect("a malformed batch (400) is dropped, not retried", th.eventBodies.isEmpty())
    te.launchBundle()
    te.setTelemetry(false)
    te.check()
    expect("turning telemetry off deletes queued events and stops sending", th.eventBodies.isEmpty() && !File(tBase, "events.json").exists() && te.status()["telemetry"] == false)

    // 16. The native module adds the OS version (major.minor only) and SDK version to each batch (insights slice 6).
    val dBase = Files.createTempDirectory("pp-device").toFile()
    val dh = FakeHttp()
    val de = Engine(dBase, tEmbedded, "1", dh, now, DeviceInfo(osVersion = "14.0.1", sdkVersion = SDK_VERSION))
    de.launchBundle()
    de.check()
    expect("a batch carries the OS major.minor and the SDK version", dh.eventBodies.last().contains("\"osVersion\":\"14.0\"") && dh.eventBodies.last().contains("\"sdkVersion\":\"$SDK_VERSION\""))
    expect("OS versions are cut to major.minor or dropped", DeviceInfo.majorMinor("15") == "15" && DeviceInfo.majorMinor("18.2.1") == "18.2" && DeviceInfo.majorMinor("beta") == null)
    val pkg = File("sdk/react-native/package.json").takeIf { it.exists() }?.readText()
    expect("SDK_VERSION matches package.json", pkg == null || Regex("\"version\": \"([^\"]+)\"").find(pkg)?.groupValues?.get(1) == SDK_VERSION)
    dBase.deleteRecursively()
    tEngine().launchBundle()
    expect("nothing is queued while off", !File(tBase, "events.json").exists())
    te.setTelemetry(true)
    tEngine().launchBundle()
    te.check()
    expect("turning it back on records again", sentTypes() == listOf("session_start"))
    repeat(250) { tEngine().launchBundle() }
    @Suppress("UNCHECKED_CAST")
    val queued = Protocol.list(Json.parse(File(tBase, "events.json").readBytes())).size
    expect("the queue keeps at most 200 events", queued == Events.MAX_QUEUED)
    tBase.deleteRecursively()

    // Store check (ADR-0031): the request, a 503 answer and refused answers.
    http.check = { 200 to """{"status":"update_available","latestVersion":"1.3.0","priority":4}""" }
    val store = StoreCheck.run(http, embedded, "1.2.0")
    expect("store check sends the target and the installed version", http.lastBody ==
        """{"protocol":1,"organizationId":"$ORG","appId":"$APP","platform":"android","installedVersion":"1.2.0"}""")
    expect("store check reads update_available", store.status == "update_available" && store.latestVersion == "1.3.0" && store.priority == 4L)
    http.check = { 503 to """{"status":"unknown"}""" }
    expect("a 503 store answer is unknown", StoreCheck.run(http, embedded, "1.2.0").status == "unknown")
    for ((answer, code) in listOf(429 to "{}" to "http_429", 200 to """{"status":"maybe"}""" to "parse",
        200 to """{"status":"update_available","priority":9}""" to "parse")) {
        http.check = { answer }
        expect("store check refuses ${answer.second}", runCatching { StoreCheck.run(http, embedded, "1.2.0") }.exceptionOrNull().let { it is Fail && it.code == code })
    }

    println("engine: $failures failures")
    if (failures > 0) exitProcess(1)
}
