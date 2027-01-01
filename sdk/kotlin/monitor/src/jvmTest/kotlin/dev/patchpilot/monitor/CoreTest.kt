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
    private var traces = 0.0
    private var profiles = 0.0
    private var now = 1_798_675_200_000L
    private val sent = ArrayList<Pair<String, Map<String, Any?>>>()
    private var configAnswer: () -> HttpAnswer = { config("on") }
    private var recordsAnswer: (Map<String, Any?>) -> HttpAnswer = { b -> accepted(b) }
    private var deleteAnswer: (Map<String, Any?>) -> HttpAnswer = { HttpAnswer(202, ByteArray(0), null) }
    private val http = MonitorHttp { url, body ->
        val path = url.substringAfter("/v1/monitor/")
        val json = Json.parse(String(body)) as Map<String, Any?>
        sent.add(path to json)
        when (path) {
            "config" -> configAnswer()
            "delete" -> deleteAnswer(json)
            else -> recordsAnswer(json)
        }
    }
    private val cores = ArrayList<Core>()

    private fun config(monitoring: String, wait: Long = 0, token: String = "ppmt_test") = HttpAnswer(
        200,
        """{"protocols":[1],"monitoring":"$monitoring","capture":{"screenshot":true,"video":false,"taps":false,"traces":$traces,"profiles":$profiles},"launchCrashWaitMs":$wait,"token":"$token","expiresAt":${now + 86_400_000}}""".toByteArray(),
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
    fun reactNativeRethrowOfAWrapperFatalIsLeftOut() {
        val original = Thread.getDefaultUncaughtExceptionHandler()
        val passedOn = ArrayList<Throwable>()
        Thread.setDefaultUncaughtExceptionHandler { _, e -> passedOn.add(e) }
        try {
            val c = started()
            c.setConsent(Consent.GRANTED)
            c.captureException(Records.ErrorInput(listOf(MonitorException("RangeError", "boom", "javascript")), false, "jsGlobal"), fatal = true)
            val handler = Thread.getDefaultUncaughtExceptionHandler()
            val rethrow = com.facebook.react.common.JavascriptException("RangeError: boom")
            handler.uncaughtException(Thread.currentThread(), rethrow)
            handler.uncaughtException(Thread.currentThread(), IllegalStateException("a real JVM crash"))
            c.drain()
            c.flush()
            c.drain()
            val errors = batches().flatMap { records(it) }.filter { it["kind"] == "error" }
            assertEquals(listOf("jsGlobal", "jvmUncaught"), errors.map { it["mechanism"] })
            assertEquals(listOf<Throwable>(rethrow, passedOn[1]), passedOn, "both still reach the previous handler")
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(original)
        }
    }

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
    fun errorsCarryContextsStateLevelsAndIntegrations() {
        val contexts = mapOf(
            "culture" to mapOf<String, Any>("locale" to "en-BD", "is24Hour" to true),
            "accessibility" to mapOf<String, Any>("screenReader" to true),
            "runtime" to mapOf<String, Any>("name" to "android", "engine" to "art"),
        )
        val env = MonitorEnvironment(dir, null, "4.2.0", "412", "15", mapOf("model" to "Pixel 8", "processorCount" to 8, "simulator" to true),
            contexts = { contexts }, state = { mapOf("battery" to 40, "charging" to false) }, integrations = listOf("exitReasons", "not valid!"))
        fun run(options: MonitorOptions): Pair<Map<String, Any?>, Map<String, Any?>> {
            sent.clear()
            val c = Core(env, embedded, options, http, Executors.newSingleThreadExecutor(), { now }).also { cores.add(it) }
            c.start(); c.onForeground(); c.drain()
            c.setConsent(Consent.GRANTED)
            c.addScreen("Cart")
            c.addScreen("Checkout")
            c.log(Severity.WARNING, "slow", emptyMap())
            c.addEvent("device", "event", "batteryLow", "warning")
            c.captureError(RuntimeException("x"))
            c.drain()
            val b = batches().last { b -> records(b).any { it["kind"] == "error" } }
            return b to records(b).single { it["kind"] == "error" }
        }
        val (b, e) = run(MonitorOptions(appPackage = "dev.patchpilot"))
        assertEquals(listOf("uncaughtExceptions", "sessions", "timeline", "exitReasons"), (b["sdk"] as Map<*, *>)["integrations"])
        assertEquals(8L, (b["device"] as Map<*, *>)["processorCount"])
        assertEquals(true, (b["device"] as Map<*, *>)["simulator"])
        val c = e["contexts"] as Map<String, Map<String, Any?>>
        assertEquals(setOf("culture", "runtime"), c.keys, "accessibility only when the app allows it")
        assertEquals(true, c["culture"]!!["is24Hour"])
        assertEquals(40L, (e["state"] as Map<*, *>)["battery"])
        val steps = (e["steps"] as List<Map<String, Any?>>).filter { it["type"] != "lifecycle" }
        assertEquals(listOf(null, "Cart"), steps.filter { it["type"] == "screen" }.map { it["from"] })
        assertEquals("warning", steps.single { it["type"] == "log" }["level"])
        assertEquals(mapOf("time" to now, "type" to "device", "event" to "batteryLow", "level" to "warning"), steps.single { it["type"] == "device" })

        dir.deleteRecursively()
        val (_, e2) = run(MonitorOptions(appPackage = "dev.patchpilot", accessibilityContext = true, runtime = mapOf("name" to "flutter", "version" to "3.44.2")))
        val c2 = e2["contexts"] as Map<String, Map<String, Any?>>
        assertEquals(true, c2["accessibility"]!!["screenReader"])
        assertEquals(mapOf("name" to "flutter", "version" to "3.44.2"), c2["runtime"], "a wrapper's runtime replaces the platform's")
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
        c.setCode(null, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", null)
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
        assertEquals("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ((c.debugState()["session"] as Map<*, *>)["code"] as Map<*, *>)["bundleDigest"], "a later session keeps the bundle digest")
        val sessions = batches().flatMap { b -> records(b).filter { it["kind"] == "session" }.map { it["status"] to it["durationMs"] } }
        assertEquals(listOf("started" to null, "ok" to 30_000L, "started" to null), sessions)
    }

    @Test
    fun startupGuardAndDebugBuilds() {
        val c = core()
        c.start()
        c.drain()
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

    @Test
    fun aProfiledScreenSendsTheMainThreadSamplesWithItsTrace() {
        traces = 1.0
        profiles = 1.0
        val busy = Thread {
            try {
                while (true) Thread.sleep(1)
            } catch (e: InterruptedException) {
                return@Thread
            }
        }.apply { isDaemon = true; start() }
        val env = MonitorEnvironment(dir, null, "4.2.0", "412", "15", mapOf("model" to "Pixel 8"), mainThread = busy)
        val c = Core(env, embedded, MonitorOptions(appPackage = "dev.patchpilot"), http, Executors.newSingleThreadExecutor(), { now }).also { cores.add(it) }
        c.start()
        c.onForeground()
        c.drain()
        c.setConsent(Consent.GRANTED)
        c.addScreen("Checkout")
        val p = c.profilerForTests()!!
        now += 10
        p.sample()
        now += 10
        p.sample()
        c.addScreen("Cart")
        c.onBackground()
        c.drain()
        busy.interrupt()
        val profile = batches().flatMap { records(it) }.first { it["kind"] == "profile" }
        assertEquals("Checkout", profile["screen"])
        assertEquals(32, (profile["traceId"] as String).length)
        val samples = profile["samples"] as List<Map<String, Any?>>
        assertTrue(samples.size >= 2)
        val frames = profile["frames"] as List<Map<String, Any?>>
        assertTrue(frames.any { (it["function"] as String).startsWith("java.lang.Thread.sleep") }, "the sampled thread's frames: $frames")
    }

    @Test
    fun feedbackNamesTheLastErrorAndLeavesOutABadEmail() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        assertEquals(null, c.lastErrorId())
        c.captureError(IllegalStateException("boom"))
        c.drain()
        val errorId = c.lastErrorId()!!
        c.captureFeedback("The pay button did nothing", "Dana", "dana@example.com", errorId)
        c.captureFeedback("Slow search", null, "not an email", null)
        c.captureFeedback("   ", null, null, null)
        c.drain()
        val fb = batches().flatMap { records(it) }.filter { it["kind"] == "feedback" }
        assertEquals(2, fb.size, "an empty message isn't sent")
        assertEquals(listOf("The pay button did nothing", "Dana", "dana@example.com", errorId), listOf(fb[0]["message"], fb[0]["name"], fb[0]["email"], fb[0]["error"]))
        assertEquals(null, fb[1]["email"], "an email that isn't one is left out")
    }

    @Test
    fun metricsAreCheckedAndCappedPerMinute() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.metric("distribution", "checkout.total_ms", 1840.5, "ms", mapOf("plan" to "pro", "password" to "x"))
        c.metric("counter", "cart.items", -1.0, null, emptyMap())
        c.metric("gauge", "bad name", 1.0, null, emptyMap())
        c.metric("gauge", "cache.size", 12.0, "hours", emptyMap())
        repeat(MAX_METRICS_PER_MINUTE + 5) { c.metric("counter", "taps", 1.0, null, emptyMap()) }
        now += 60_000
        c.metric("counter", "taps", 1.0, null, emptyMap())
        c.drain()
        c.flush()
        c.drain()
        val metrics = batches().flatMap { records(it) }.filter { it["kind"] == "metric" }
        val first = metrics.first { it["name"] == "checkout.total_ms" }
        assertEquals("distribution", first["type"])
        assertEquals(1840.5, first["value"])
        assertEquals(mapOf("plan" to "pro", "password" to "[redacted]"), first["tags"])
        assertEquals(MAX_METRICS_PER_MINUTE, metrics.size - 1, "the cap holds within a minute, over every metric")
        assertEquals(0, metrics.count { it["name"] in setOf("cart.items", "bad name", "cache.size") }, "a negative counter, a bad name and a bad unit aren't sent")
        assertEquals(6L, batches().map { (it["dropped"] as? Map<*, *>)?.get("rateLimited") as? Long ?: 0L }.sum(), "the dropped ones are counted")
    }

    @Test
    fun messagesCarryTheirLevelAndExtraData() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.setExtra("cart", "4 items")
        c.setExtra("total", 12.5)
        c.setExtra("bad", listOf(1))
        c.setExtra("", "x")
        c.captureMessage("Cache cleared", "warning")
        c.setExtra("cart", null)
        c.captureMessage("Forged level", "verbose")
        c.drain()
        val errors = batches().flatMap { records(it) }.filter { it["kind"] == "error" }
        val first = errors.first { (it["exceptions"] as List<Map<String, Any?>>)[0]["message"] == "Cache cleared" }
        assertEquals("message", first["mechanism"])
        assertEquals("warning", first["level"])
        assertEquals(true, first["handled"])
        assertEquals("Message", (first["exceptions"] as List<Map<String, Any?>>)[0]["type"])
        assertEquals(mapOf("cart" to "4 items", "total" to 12.5), first["extra"], "only text, numbers and booleans, under a key of 1 to 64 bytes")
        val second = errors.first { (it["exceptions"] as List<Map<String, Any?>>)[0]["message"] == "Forged level" }
        assertEquals("info", second["level"], "an unknown level is info")
        assertEquals(mapOf("total" to 12.5), second["extra"], "null removes a key")
    }

    private fun installationId(c: Core) = c.debugState()["installationId"]

    @Test
    fun deleteDataClearsFilesAtOnceAndSendsDeleteBeforeRecords() {
        val c = started()
        c.log(Severity.INFO, "before", emptyMap())
        c.addStep("old step")
        c.flush()
        c.drain()
        val old = installationId(c)
        val oldFiles = File(dir, "queue").list()!!.toSet()
        assertTrue(oldFiles.isNotEmpty())
        val oldSession = (c.debugState()["session"] as Map<*, *>)["id"]
        sent.clear()
        configAnswer = { config("on", token = "ppmt_new") }
        c.deleteData()
        assertTrue(File(dir, "queue").list()!!.none { it in oldFiles }, "the queue is deleted at once")
        assertFalse(File(dir, "timeline").exists(), "the timeline is deleted at once")
        assertTrue(oldSession != (c.debugState()["session"] as Map<*, *>)["id"], "a new session")
        c.setConsent(Consent.GRANTED)
        c.log(Severity.INFO, "after", emptyMap())
        c.flush()
        c.drain()
        assertEquals(listOf("delete", "config", "records"), sent.map { it.first }.distinct())
        val delete = sent.first().second
        assertEquals("delete", sent.first().first)
        assertEquals(
            setOf("protocol", "organizationId", "appId", "platform", "installationId", "sdk", "token"), delete.keys,
        )
        assertEquals(old, delete["installationId"])
        assertEquals("ppmt_test", delete["token"])
        val config = sent.first { it.first == "config" }.second
        assertNull(config["token"], "the new installation's config carries no old token")
        assertTrue(config["installationId"] != old)
        assertEquals(installationId(c), config["installationId"])
        val bodies = batches().flatMap { records(it) }.mapNotNull { it["body"] }
        assertEquals(listOf("after"), bodies)
        assertTrue(batches().all { it["installationId"] == installationId(c) && it["token"] == "ppmt_new" })
        assertEquals("granted", c.debugState()["consent"])
        assertNull(c.debugState()["deletePending"])
    }

    @Test
    fun deleteRejectedTokenCallsConfigAndRetriesOnce() {
        val c = started()
        val old = installationId(c)
        sent.clear()
        deleteAnswer = { b -> HttpAnswer(if (b["token"] == "ppmt_fresh") 202 else 401, ByteArray(0), null) }
        configAnswer = { config("on", token = "ppmt_fresh") }
        c.deleteData()
        c.drain()
        val calls = sent.map { it.first to (it.second["installationId"] == old) to it.second["token"] }
        assertEquals(
            listOf(
                ("delete" to true) to "ppmt_test",
                ("config" to true) to null,
                ("delete" to true) to "ppmt_fresh",
                ("config" to false) to null,
            ),
            calls,
        )
    }

    @Test
    fun failedDeleteStaysPendingAcrossRestartAndBlocksEverythingElse() {
        val c = started()
        c.setConsent(Consent.GRANTED)
        c.drain()
        val old = installationId(c)
        sent.clear()
        deleteAnswer = { HttpAnswer(503, ByteArray(0), null) }
        c.deleteData()
        c.log(Severity.INFO, "waits", emptyMap())
        c.flush()
        c.drain()
        assertEquals(listOf("delete"), sent.map { it.first })
        now += 10_000
        c.flush()
        c.drain()
        assertEquals(1, sent.size, "backs off 30 s")

        val d = core()
        d.start()
        d.drain()
        assertEquals(1, sent.size, "the backoff survives a restart")
        assertEquals(old, (d.debugState()["deletePending"] as Map<*, *>)["installationId"])

        now += 31_000
        deleteAnswer = { HttpAnswer(202, ByteArray(0), null) }
        val e = core()
        e.start()
        e.drain()
        assertEquals(listOf("delete", "delete", "config", "records"), sent.map { it.first })
        assertTrue(installationId(e) != old)
        assertTrue("waits" in batches().flatMap { records(it) }.map { it["body"] }, "records collected meanwhile go to the new installation")
    }

    @Test
    fun deleteWorksWhenPausedOrRefused() {
        configAnswer = { config("paused") }
        val c = started()
        c.setConsent(Consent.REFUSED)
        sent.clear()
        c.deleteData()
        c.drain()
        assertEquals("delete", sent.first().first)
        assertEquals("refused", c.debugState()["consent"])
        assertNull(c.debugState()["deletePending"])
    }
}
