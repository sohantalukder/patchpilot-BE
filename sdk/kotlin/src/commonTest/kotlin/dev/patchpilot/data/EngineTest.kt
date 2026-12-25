package dev.patchpilot.data

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Engine scenarios against a fake delivery API, using the signed documents of the shared vectors (rootA, data
 * revision ...0401 for main@2 on android, its activate and withdraw steps at generation 5, valid 2027-05-01 to 2027-08-01).
 */
class EngineTest {
    private val vectors = Protocol.list(
        Protocol.obj(Json.parse(Fs.read("$VECTORS_DIR/data-protocol-v1.json")!!))["vectors"],
    ).associate { val v = Protocol.obj(it); v["name"] as String to v }

    private val dataValid = vectors.getValue("data valid")
    private val root = dataValid["trustedRoot"]
    private val dataDoc = dataValid["document"]
    private val activateDoc = vectors.getValue("datadeploy valid")["document"]
    private val withdrawDoc = vectors.getValue("datadeploy withdraw valid")["document"]
    private val files = Protocol.obj(dataValid["resources"]).mapValues { Codec.base64(it.value as String) }
    private val payload = Protocol.envelope(dataDoc).payload
    private val manifest = Data.parseManifest(payload)
    private val appId = "0190a000-0000-7000-8000-00000000000a"
    private val revision = "0190a000-0000-7000-8000-000000000401"
    private val seed = "seed-0190a000-0501"
    private val juneFirst = Codec.time("2027-06-01T00:00:00Z")

    private fun embedded(major: Long = 2, title: String = "Embedded") = JsonOut.write(
        linkedMapOf(
            "format" to 1L,
            "deliveryUrl" to "https://delivery.test/",
            "organizationId" to "0190a000-0000-7000-8000-0000000000f0",
            "appId" to appId,
            "platform" to "android",
            "channel" to "production",
            "schema" to linkedMapOf("name" to "main", "major" to major),
            "defaults" to Json.parse("""{"home.title":{"type":"string","value":"$title"},"maxItems":{"type":"int","value":5}}"""),
            "root" to root,
        ),
    ).encodeToByteArray()

    private fun target(major: Long = 2) = "$appId/android/production/main@$major"

    /** An installation ID inside (or outside) the step's 25% rollout. */
    private fun installation(eligible: Boolean) = (0..1000).map { "install-test-$it" }
        .first { (Protocol.bucket(appId, "production", seed, it) < 2500) == eligible }

    private fun resourceList() = manifest.resources.map {
        linkedMapOf("path" to it.path, "url" to "https://cdn.test/${it.path}", "sha256" to it.sha256, "sizeBytes" to it.sizeBytes)
    }

    private fun available() = JsonOut.write(
        linkedMapOf("status" to "data_available", "deployment" to activateDoc, "data" to dataDoc, "resources" to resourceList()),
    ).encodeToByteArray()

    private fun withdrawn() = JsonOut.write(linkedMapOf("status" to "withdrawn", "deployment" to withdrawDoc)).encodeToByteArray()

    private class FakeHttp(var status: Int, var body: ByteArray, val files: MutableMap<String, ByteArray>) : DataHttp {
        var failOn: String? = null
        val posts = mutableListOf<String>()

        override fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult {
            posts += body.decodeToString()
            return HttpResult(status, this.body)
        }

        override fun get(url: String, maxBytes: Long): ByteArray {
            if (url == failOn) throw IllegalStateException("connection reset")
            val b = files[url] ?: throw Fail("http_404")
            if (b.size > maxBytes) throw Fail("too_large")
            return b
        }
    }

    private fun http(body: ByteArray = available()) =
        FakeHttp(200, body, files.mapKeys { "https://cdn.test/${it.key}" }.toMutableMap())

    private fun newDir(): String = "$SCRATCH_DIR/${Codec.hex(randomBytes(6))}".also { Fs.mkdirs(it) }

    /** Seeds the state an installation would have: an ID, the data target's generation and optionally an active revision. */
    private fun seed(
        dir: String,
        installationId: String,
        generation: Long,
        active: Boolean = false,
        major: Long = 2,
        others: Map<String, Long> = emptyMap(),
    ) {
        val st = State(
            installationId, emptyList(), others + (target(major) to generation),
            if (active) Active(target(), generation, Codec.sha256Hex(payload), payload) else null, null, null,
        )
        Fs.write("$dir/state.json", st.toJson())
        if (active) for ((path, bytes) in files) {
            val f = "$dir/revisions/$revision/$path"
            Fs.mkdirs(f.substringBeforeLast('/'))
            Fs.write(f, bytes)
        }
    }

    private fun sdk(dir: String, http: DataHttp, now: Long = juneFirst, major: Long = 2, title: String = "Embedded") =
        PatchPilotData(embedded(major, title), dir, "2.5.0", http, { now })

    private fun generations(dir: String) = State.parse(Fs.read("$dir/state.json")!!).generations

    private fun assertEmbedded(p: PatchPilotData) {
        assertNull(p.changes.value.revisionId)
        assertEquals("Embedded", p.string("home.title", "x"))
        assertEquals(5L, p.int("maxItems", 0))
        assertNull(p.resource("img/logo.png"))
    }

    private fun assertNoDownloads(dir: String) {
        assertEquals(emptyList(), Fs.list("$dir/revisions"))
        assertEquals(emptyList(), Fs.list("$dir/tmp"))
    }

    @Test
    fun happyPathSwitchesAndPersists() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4)
        val http = http()
        val p = sdk(dir, http)
        assertEmbedded(p)

        assertEquals(RefreshResult("data_available", revision), p.refresh())
        assertEquals(revision, p.changes.value.revisionId)
        assertEquals("Welcome", p.string("home.title", "x"))
        assertEquals(Long.MIN_VALUE, p.int("maxItems", 0))
        assertEquals(0.25, p.double("ratio", 0.0))
        assertEquals(true, p.bool("enabled", false))
        assertEquals("""{"accent":"#0a84ff","sizes":[12,14]}""", p.json("theme"))
        assertEquals("Welcome", p.config<String>("home.title"))
        assertNull(p.config<Long>("home.title"))
        assertEquals(7L, p.int("missing", 7))
        assertContentEquals(files.getValue("img/logo.png"), Fs.read(p.resource("img/logo.png")!!))
        assertEquals(FlagResult("new", StringValue("new")), p.flag("checkout.v2", mapOf("tier" to "gold")))
        assertNull(p.flag("no.such.flag"))
        assertTrue(http.posts.single().contains("\"schema\":{\"name\":\"main\",\"major\":2}"))
        assertTrue(http.posts.single().contains("\"generation\":4"))

        // A new process starts from the last good revision, and the generation was stored.
        val again = sdk(dir, FakeHttp(503, ByteArray(0), mutableMapOf()))
        assertEquals(revision, again.changes.value.revisionId)
        assertEquals("Welcome", again.string("home.title", "x"))
        assertEquals(5L, generations(dir)[target()])
    }

    @Test
    fun outsideRolloutKeepsDefaults() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = false), 4)
        val p = sdk(dir, http())
        assertEquals("no_update", p.refresh().status)
        assertEmbedded(p)
        assertNoDownloads(dir)
    }

    @Test
    fun tamperedResourceIsRefused() = runTest {
        for (bad in listOf(files.getValue("img/logo.png").copyOf().also { it[3] = (it[3] + 1).toByte() }, files.getValue("img/logo.png") + 0)) {
            val dir = newDir()
            seed(dir, installation(eligible = true), 4)
            val http = http()
            http.files["https://cdn.test/img/logo.png"] = bad
            val p = sdk(dir, http)
            assertEquals(RefreshResult("error", error = "digest"), p.refresh())
            assertEmbedded(p)
            assertNoDownloads(dir)
        }
    }

    @Test
    fun expiredStepIsRefused() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4)
        val p = sdk(dir, http(), now = Codec.time("2027-09-01T00:00:00Z"))
        assertEquals(RefreshResult("error", error = "expired"), p.refresh())
        assertEmbedded(p)
    }

    @Test
    fun lowerOrEqualGenerationIsRefused() = runTest {
        for (stored in listOf(5L, 9L)) {
            val dir = newDir()
            seed(dir, installation(eligible = true), stored)
            val p = sdk(dir, http())
            assertEquals(RefreshResult("error", error = "generation"), p.refresh())
            assertEmbedded(p)
        }
    }

    @Test
    fun schemaMajorMismatchIsRefused() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 0, major = 3)
        val p = sdk(dir, http(), major = 3)
        assertEquals(RefreshResult("error", error = "target"), p.refresh())
        assertEmbedded(p)
    }

    @Test
    fun interruptedDownloadIsNeverActivated() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4)
        val http = http()
        http.failOn = "https://cdn.test/strings/en.json"
        val p = sdk(dir, http)
        assertEquals(RefreshResult("error", error = "network"), p.refresh())
        assertEmbedded(p)
        assertNoDownloads(dir)
        assertEquals(4L, generations(dir)[target()])

        http.failOn = null
        assertEquals("data_available", p.refresh().status)
        assertEquals("Welcome", p.string("home.title", "x"))
    }

    @Test
    fun withdrawReturnsToEmbeddedDefaults() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4, active = true)
        val p = sdk(dir, http(withdrawn()))
        assertEquals("Welcome", p.string("home.title", "x"))

        assertEquals(RefreshResult("withdrawn", revision), p.refresh())
        assertEmbedded(p)
        assertNoDownloads(dir)
        assertEquals(5L, generations(dir)[target()])
    }

    @Test
    fun failuresKeepLastGood() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4)
        val http = http()
        val p = sdk(dir, http)
        assertEquals("data_available", p.refresh().status)

        // The same step again is a replay.
        assertEquals(RefreshResult("error", error = "generation"), p.refresh())
        // A forged step, a server error, garbage and an outage change nothing.
        val forged = Protocol.obj(activateDoc).toMutableMap()
        forged["payload"] = Codec.base64Encode(Protocol.envelope(activateDoc).payload.copyOf().also { it[10] = 'X'.code.toByte() })
        http.body = JsonOut.write(linkedMapOf("status" to "withdrawn", "deployment" to forged)).encodeToByteArray()
        assertEquals(RefreshResult("error", error = "signature"), p.refresh())
        http.status = 500
        assertEquals(RefreshResult("error", error = "http_500"), p.refresh())
        // A redirect is never followed; the SDK's HTTP clients hand it back as a status.
        http.status = 302
        assertEquals(RefreshResult("error", error = "http_302"), p.refresh())
        http.status = 200
        http.body = "{\"status\":\"data_available\"".encodeToByteArray()
        assertEquals(RefreshResult("error", error = "parse"), p.refresh())
        http.status = 503
        assertEquals("temporarily_unavailable", p.refresh().status)

        assertEquals(revision, p.changes.value.revisionId)
        assertEquals("Welcome", p.string("home.title", "x"))
        assertTrue(p.resource("img/logo.png") != null)
    }

    @Test
    fun changedFilesOnDiskFallBackToDefaults() = runTest {
        val dir = newDir()
        seed(dir, installation(eligible = true), 4, active = true)
        Fs.write("$dir/revisions/$revision/img/logo.png", "swapped".encodeToByteArray())
        assertEmbedded(sdk(dir, http()))
    }

    @Test
    fun newEmbeddedFileKeepsGenerationsAndRefusesReplay() = runTest {
        val dir = newDir()
        val id = installation(eligible = true)
        seed(dir, id, 4)
        assertEquals("data_available", sdk(dir, http()).refresh().status)

        // A store update ships a different embedded file for the same data target.
        val p = sdk(dir, http(), title = "Embedded v2")
        assertEquals(id, p.installationId)
        assertEquals(5L, generations(dir)[target()])
        assertEquals(revision, p.changes.value.revisionId)
        assertEquals(RefreshResult("error", error = "generation"), p.refresh())
        assertEquals("Welcome", p.string("home.title", "x"))
    }

    @Test
    fun schemaMajorChangeDropsActiveRevision() = runTest {
        val dir = newDir()
        val id = installation(eligible = true)
        seed(dir, id, 4, active = true)
        val p = sdk(dir, http(), major = 3)
        assertEmbedded(p)
        assertNoDownloads(dir)
        assertEquals(id, p.installationId)
        assertEquals(4L, generations(dir)[target(2)])
    }

    @Test
    fun stepForTheNewSchemaMajorStillWorks() = runTest {
        // The previous build used main@1 and took generation 9 there; main@2 has its own counter.
        val dir = newDir()
        seed(dir, installation(eligible = true), 0, others = mapOf(target(1) to 9L))
        val p = sdk(dir, http())
        assertEquals(RefreshResult("data_available", revision), p.refresh())
        assertEquals(mapOf(target(1) to 9L, target(2) to 5L), generations(dir))
    }

    @Test
    fun deliveryUrlsAreHttpsOrLoopback() {
        Urls.check("https://delivery.example.com")
        Urls.check("http://127.0.0.1:8080")
        Urls.check("http://localhost:8080/x")
        Urls.check("http://[::1]:8080")
        for (bad in listOf("http://example.com", "ftp://x", "https://user@example.com", "https://", "http://localhost.evil.com")) {
            assertFailsWith<Fail>(bad) { Urls.check(bad) }
        }
    }
}
