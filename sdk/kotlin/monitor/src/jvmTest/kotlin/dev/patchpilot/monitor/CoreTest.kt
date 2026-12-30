package dev.patchpilot.monitor

import java.io.File
import java.io.IOException
import java.util.concurrent.Executors
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Engine scenarios against a fake ingest (monitor-v1, "Device SDK"). The Swift core mirrors them. */
@Suppress("UNCHECKED_CAST")
class CoreTest {
    private val dir = File(SCRATCH_DIR, "core-${System.nanoTime()}")
    private var now = 1_798_675_200_000L
    private val sent = ArrayList<Pair<String, Map<String, Any?>>>()
    private var configAnswer: () -> HttpAnswer = { config("on") }
    private var recordsAnswer: (Map<String, Any?>) -> HttpAnswer = { b -> accepted(b) }
    private val http = MonitorHttp { url, body ->
        val path = url.substringAfter("/v1/monitor/")
        val json = Json.parse(String(body)) as Map<String, Any?>
        sent.add(path to json)
        if (path == "config") configAnswer() else recordsAnswer(json)
    }
    private val cores = ArrayList<Core>()

    private fun config(monitoring: String, wait: Long = 0) = HttpAnswer(
        200,
        """{"protocols":[1],"monitoring":"$monitoring","capture":{"screenshot":true,"video":false,"taps":false},"launchCrashWaitMs":$wait,"token":"ppmt_test","expiresAt":${now + 86_400_000}}""".toByteArray(),
        null,
    )

    private fun accepted(b: Map<String, Any?>, monitoring: String = "on") =
        HttpAnswer(202, """{"accepted":${(b["records"] as List<*>).size},"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"$monitoring"}""".toByteArray(), null)

    private val embedded = Embedded.parse(
        """{"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android","channel":"production","capture":{"screenshot":true,"video":false,"taps":false}}""",
    )!!

    private fun core(debug: Boolean = false, options: MonitorOptions = MonitorOptions(appPackage = "dev.patchpilot")): Core {
        val env = MonitorEnvironment(dir, null, "4.2.0", "412", "15", mapOf("model" to "Pixel 8"), debugBuild = debug)
        return Core(env, embedded, options, http, Executors.newSingleThreadExecutor(), { now }).also { cores.add(it) }
    }

    private fun started(debug: Boolean = false): Core = core(debug).also {
        it.start()
        it.onForeground()
        it.drain()
    }

    @AfterTest
    fun cleanup() {
        dir.deleteRecursively()
    }

    private fun batches() = sent.filter { it.first == "records" }.map { it.second }
    private fun records(b: Map<String, Any?>) = b["records"] as List<Map<String, Any?>>

    @Test
    fun embeddedFileIsStrict() {
        val good = """{"format":1,"ingestUrl":"https://i.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"ios","channel":"production","capture":{"screenshot":false,"video":false,"taps":false}}"""
        assertTrue(Embedded.parse(good) != null)
        assertNull(Embedded.parse(good.replace("}}", "},\"extra\":1}")))
        assertNull(Embedded.parse(good.replace("https://i.example.com", "http://i.example.com")))
        assertTrue(Embedded.parse(good.replace("https://i.example.com", "http://127.0.0.1:8084")) != null)
        assertNull(Embedded.parse(good.replace("https://i.example.com", "https://u@i.example.com")))
        assertNull(Embedded.parse(good.replace("\"taps\":false", "\"taps\":false,\"x\":true")))
    }

    @Test
    fun pendingHoldsThenGrantSendsRedacted() {
        val c = started()
        assertEquals("config", sent.first().first)
        c.log(Severity.WARNING, "paid by jane@example.com", mapOf("authToken" to "abc", "cart" to "c-1", "n" to 3))
        c.drain()
        assertTrue(batches().isEmpty(), "pending consent sends nothing")
        c.setConsent(Consent.GRANTED)
        c.drain()
        val b = batches().single()
        assertEquals("ppmt_test", b["token"])
        assertEquals(1L, b["protocol"])
        val kinds = records(b).map { it["kind"] }
        assertEquals(listOf("session", "log"), kinds)
        val log = records(b)[1]
        assertEquals("paid by [email]", log["body"])
        assertEquals(mapOf("authToken" to "[redacted]", "cart" to "c-1", "n" to 3L), log["attributes"])
        val s = (b["sessions"] as List<Map<String, Any?>>).single()
        assertEquals(true, s["foreground"])
        assertEquals(mapOf("appVersion" to "4.2.0", "appBuild" to "412"), s["code"])
        assertEquals(0, c.debugState()["queue"])
    }

    @Test
    fun pausedCollectsNothingAndOffWipes() {
        configAnswer = { config("paused") }
        val c = started()
        c.setConsent(Consent.GRANTED)
        val held = c.debugState()["queue"]
        c.log(Severity.INFO, "x", emptyMap())
        c.flush()
        c.drain()
        assertEquals(held, c.debugState()["queue"], "paused keeps what it holds and collects nothing new")
        assertTrue(batches().isEmpty(), "paused sends nothing")

        dir.deleteRecursively()
        configAnswer = { config("on") }
        recordsAnswer = { HttpAnswer(503, ByteArray(0), null) }
        val d = started()
        d.setConsent(Consent.GRANTED)
        d.log(Severity.INFO, "kept", emptyMap())
        d.drain()
        assertTrue((d.debugState()["queue"] as Int) > 0)
        recordsAnswer = { b -> accepted(b, "off") }
        now += 3_600_000
        configAnswer = { config("off") }
        d.flush()
        d.drain()
        assertEquals(0, d.debugState()["queue"], "off deletes the queue")
        d.log(Severity.INFO, "not collected", emptyMap())
        d.drain()
        assertEquals(0, d.debugState()["queue"])
    }

    @Test
    fun refusedDeletesAndCountsThenGrantResumes() {
        val c = started()
        c.log(Severity.INFO, "a", emptyMap())
        c.log(Severity.INFO, "b", emptyMap())
        c.drain()
        c.setConsent(Consent.REFUSED)
        c.log(Severity.INFO, "c", emptyMap())
        c.drain()
        assertEquals(0, c.debugState()["queue"])
        c.setConsent(Consent.GRANTED)
        c.log(Severity.INFO, "d", emptyMap())
        c.flush()
        c.drain()
        val b = batches().single()
        assertEquals(mapOf("consentRefused" to 3L), b["dropped"], "the started record and two logs")
        assertEquals(listOf("d"), records(b).map { it["body"] })
        assertTrue((c.debugState()["dropped"] as Map<*, *>).isEmpty(), "accepted counts are subtracted")
    }

    @Test
    fun unavailableKeepsAndBacksOffBadRequestDrops() {
        recordsAnswer = { HttpAnswer(503, ByteArray(0), null) }
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.drain()
        assertEquals(1, batches().size)
        assertEquals(1, c.debugState()["queue"])
        c.flush()
        c.drain()
        assertEquals(1, batches().size, "waits 30 s after a failure")
        now += 31_000
        recordsAnswer = { HttpAnswer(429, ByteArray(0), 120) }
        c.flush()
        c.drain()
        assertEquals(2, batches().size)
        assertEquals(batches()[0]["records"], batches()[1]["records"], "the same records again")
        now += 60_000
        c.flush()
        c.drain()
        assertEquals(2, batches().size, "Retry-After is respected")
        now += 61_000
        recordsAnswer = { HttpAnswer(400, ByteArray(0), null) }
        c.flush()
        c.drain()
        assertEquals(3, batches().size)
        assertEquals(0, c.debugState()["queue"], "a 400 drops the batch")
    }

    @Test
    fun batchesStayWithinLimits() {
        val c = started()
        repeat(150) { c.log(Severity.INFO, "line $it", emptyMap()) }
        c.drain()
        c.setConsent(Consent.GRANTED)
        c.drain()
        assertEquals(listOf(100, 51), batches().map { records(it).size })
        for (b in batches()) assertTrue(Json.write(b).toByteArray().size <= 262_144)
    }

    @Test
    fun fullQueueEvictsLogsFirst() {
        val c = started()
        c.captureError(IllegalStateException("kept"))
        repeat(Store.MAX_QUEUE + 5) { c.log(Severity.INFO, "l$it", emptyMap()) }
        c.drain()
        assertEquals(Store.MAX_QUEUE, c.debugState()["queue"])
        assertEquals(mapOf("queueFull" to 7L), c.debugState()["dropped"], "the started record survives; 7 logs go")
        c.setConsent(Consent.GRANTED)
        c.drain()
        val all = batches().flatMap { records(it) }
        assertTrue(all.any { it["kind"] == "error" }, "the error survives")
        assertFalse(all.any { it["body"] == "l0" })
    }

    @Test
    fun expiredRecordsAreDroppedAndCounted() {
        val c = started()
        c.log(Severity.INFO, "old", emptyMap())
        c.drain()
        now += 8 * 86_400_000L
        configAnswer = { config("on") }
        c.setConsent(Consent.GRANTED)
        c.log(Severity.INFO, "new", emptyMap())
        c.flush()
        c.drain()
        val b = batches().single()
        assertEquals(listOf("new"), records(b).map { it["body"] })
        assertEquals(2L, (b["dropped"] as Map<*, *>)["expired"])
    }

    @Test
    fun errorsCarryStepsUserAndCauses() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.addScreen("Cart")
        c.addStep("Tapped Pay for jane@example.com")
        c.setUser("u-4821")
        c.captureError(RuntimeException("outer", IllegalArgumentException("card 4111 1111 1111 1111")))
        c.drain()
        val e = batches().flatMap { records(it) }.single { it["kind"] == "error" }
        assertEquals("captured", e["mechanism"])
        assertEquals(true, e["handled"])
        assertEquals("Cart", e["screen"])
        assertEquals(mapOf("id" to "u-4821"), e["user"])
        assertEquals(true, e["launchCrash"])
        val ex = e["exceptions"] as List<Map<String, Any?>>
        assertEquals(listOf("java.lang.RuntimeException", "java.lang.IllegalArgumentException"), ex.map { it["type"] })
        assertEquals("card [card]", ex[1]["message"])
        val frame = (ex[0]["frames"] as List<Map<String, Any?>>).first()
        assertEquals("dev.patchpilot.monitor.CoreTest", frame["module"])
        assertEquals(true, frame["inApp"])
        val steps = e["steps"] as List<Map<String, Any?>>
        assertEquals(listOf("lifecycle", "screen", "step"), steps.map { it["type"] })
        assertEquals("Tapped Pay for [email]", steps[2]["body"])
    }

    @Test
    fun fatalIsOnDiskAtOnceAndSentAtNextStartWithinTheWait() {
        configAnswer = { config("on", wait = 2_000) }
        val c = started()
        c.captureException(
            Records.ErrorInput(listOf(MonitorException("TypeError", "x is undefined", "javascript")), false, "jsGlobal"),
            fatal = true,
        )
        val files = File(dir, "queue").list()!!.map { it.takeLast(6) }.sorted()
        assertEquals(listOf("e.json", "s.json", "s.json"), files, "error and crashed written before returning")
        assertEquals(true, c.debugState()["pendingCrash"])

        sent.clear()
        val d = core()
        d.setConsent(Consent.GRANTED)
        d.start()
        assertTrue(batches().isNotEmpty(), "start waited for the crash to go out")
        val kinds = batches().flatMap { records(it) }.map { it["kind"] to (it["status"] ?: it["mechanism"]) }
        assertTrue("error" to "jsGlobal" in kinds && "session" to "crashed" in kinds)
        d.drain()
        assertNull(d.debugState()["pendingCrash"])
    }

    @Test
    fun sessionEndsOkAfterThirtySecondsInBackground() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        val first = (c.debugState()["session"] as Map<*, *>)["id"]
        now += 10_000
        c.onBackground()
        now += 20_000
        c.onForeground()
        assertEquals(first, (c.debugState()["session"] as Map<*, *>)["id"], "20 s away keeps the session")
        c.onBackground()
        now += 31_000
        c.onForeground()
        c.drain()
        val second = (c.debugState()["session"] as Map<*, *>)["id"]
        assertTrue(first != second)
        val sessions = batches().flatMap { b -> records(b).filter { it["kind"] == "session" }.map { it["status"] to it["durationMs"] } }
        assertEquals(listOf("started" to null, "ok" to 30_000L, "started" to null), sessions)
    }

    @Test
    fun startupGuardAndDebugBuilds() {
        val c = core()
        c.start()
        assertTrue(c.active)
        val state = Json.parse(File(dir, "state.json").readText()) as MutableMap<String, Any?>
        state["startupCount"] = 3L
        File(dir, "state.json").writeText(Json.write(state))
        val d = core()
        d.start()
        assertFalse(d.active, "three starts that died in start-up turn it off for this version")
        val e = core(debug = true)
        e.start()
        assertFalse(e.active, "a debug build without sendDebug does nothing")
    }

    @Test
    fun malformedConfigChangesNothingAndTimelineSurvivesRestarts() {
        configAnswer = { HttpAnswer(200, "{\"monitoring\":\"off\"}".toByteArray(), null) }
        val c = started()
        c.addStep("one")
        c.flush()
        c.drain()
        assertNull(c.debugState()["config"])
        val lines = File(dir, "timeline").readLines()
        assertTrue(lines.all { Regex("[0-9a-f]{8} \\{.*").matches(it) })
        File(dir, "timeline").appendText("deadbeef {\"bad\":true}\n")
        val d = core()
        d.start()
        d.setConsent(Consent.GRANTED)
        d.captureError(IllegalStateException("after restart"))
        d.drain()
        val steps = batches().flatMap { records(it) }.single { it["kind"] == "error" }["steps"] as List<Map<String, Any?>>
        assertTrue(steps.any { it["body"] == "one" })
        assertFalse(steps.any { it.containsKey("bad") }, "a line with a wrong checksum is skipped")
    }

    @Test
    fun networkFailureKeepsTheBatch() {
        val failing = Core(
            MonitorEnvironment(dir, null, "4.2.0", "412", "15"), embedded, MonitorOptions(),
            { _, _ -> throw IOException("offline") }, Executors.newSingleThreadExecutor(), { now },
        )
        failing.start()
        failing.onForeground()
        failing.setConsent(Consent.GRANTED)
        failing.drain()
        assertEquals(1, failing.debugState()["queue"])
    }

    @Test
    fun testErrorIsRecognisable() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.sendTestError()
        c.drain()
        val e = batches().flatMap { records(it) }.single { it["kind"] == "error" }
        assertEquals(listOf("patchpilot-test-error"), e["fingerprint"])
        assertEquals("PatchPilotTestError", (e["exceptions"] as List<Map<String, Any?>>)[0]["type"])
    }
}
