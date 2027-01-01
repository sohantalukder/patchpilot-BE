package dev.patchpilot.monitor

import java.io.File
import java.util.concurrent.Executors
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Exit records from the OS's process deaths (monitor-v1, "Exit records"). */
@Suppress("UNCHECKED_CAST")
class ExitsTest {
    private val dir = File(SCRATCH_DIR, "exits-${System.nanoTime()}")
    private var now = 1_798_675_200_000L
    private val batches = ArrayList<Map<String, Any?>>()
    private val uploads = ArrayList<Pair<String, String>>()
    private val summaries = ArrayList<String>()

    private val http = object : MonitorHttp {
        override fun post(url: String, body: ByteArray): HttpAnswer {
            val json = Json.parse(String(body)) as Map<String, Any?>
            return when (url.substringAfter("/v1/monitor/")) {
                "config" -> HttpAnswer(
                    200,
                    """{"protocols":[1],"monitoring":"on","capture":{"screenshot":false,"video":false,"taps":false},"launchCrashWaitMs":0,"token":"ppmt_test","expiresAt":${now + 86_400_000}}""".toByteArray(),
                    null,
                )
                else -> {
                    batches.add(json)
                    HttpAnswer(202, """{"accepted":1,"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"on"}""".toByteArray(), null)
                }
            }
        }

        override fun upload(url: String, body: ByteArray, token: String, contentType: String): HttpAnswer {
            uploads.add(contentType to String(body))
            return HttpAnswer(202, ByteArray(0), null)
        }
    }

    private val embedded = Embedded.parse(
        """{"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android","channel":"production","capture":{"screenshot":false,"video":false,"taps":false}}""",
    )!!

    private fun started(exits: List<ProcessExit> = emptyList()): Core {
        val env = MonitorEnvironment(dir, null, "4.2.0", "412", "15", exits = exits, processSummary = { summaries.add(it) })
        return Core(env, embedded, MonitorOptions(), http, Executors.newSingleThreadExecutor(), { now }).also {
            it.start()
            it.onForeground()
            it.setConsent(Consent.GRANTED)
            it.addStep("tapped pay")
            it.drain()
            it.flush()
            it.drain()
        }
    }

    private fun records() = batches.flatMap { b -> (b["records"] as List<Map<String, Any?>>).map { r -> r to (b["sessions"] as List<Map<String, Any?>>)[(r["session"] as Long).toInt()] } }

    @AfterTest
    fun cleanup() {
        dir.deleteRecursively()
    }

    @Test
    fun appFilesGoWithTheNextErrorOnly() {
        val c = started()
        assertTrue(c.addAttachment("sync.log", "failed at 3".toByteArray(), "text/plain"))
        assertTrue(!c.addAttachment("a.zip", byteArrayOf(1), "application/zip"), "a type files can't have")
        assertTrue(!c.addAttachment("big.txt", ByteArray(256 * 1024 + 1), "text/plain"), "over 256 KiB")
        assertTrue(!c.addAttachment("", byteArrayOf(1), "text/plain"), "no name")
        c.captureError(IllegalStateException("first"))
        c.drain()
        c.captureError(IllegalStateException("second"))
        c.drain()
        val errors = records().map { it.first }.filter { it["kind"] == "error" }
        val files = errors[0]["attachments"] as List<Map<String, Any?>>
        assertEquals(listOf("sync.log" to "text/plain"), files.map { it["name"] to it["contentType"] })
        assertEquals(11L, files[0]["size"])
        assertEquals(null, errors[1]["attachments"], "a file goes with one error")
        assertEquals("application/vnd.patchpilot.file" to "failed at 3", uploads.single())
    }

    @Test
    fun anrOfThePreviousSessionIsRecordedWithItsTraceAndSessionOnce() {
        started()
        val first = summaries.single()
        now += 60_000
        val anr = ProcessExit(now - 30_000, ProcessExit.Kind.ANR, "Input dispatching timed out", first) { "\"main\" prio=5 tid=1 Sleeping".toByteArray() }
        val other = ProcessExit(now - 20_000, ProcessExit.Kind.ANR, "another process", "not-a-session") { ByteArray(10) }
        batches.clear()
        started(listOf(other, anr))
        val (error, session) = records().single { it.first["kind"] == "error" }
        assertEquals("osAnr", error["mechanism"])
        assertEquals(now - 30_000, error["time"])
        assertEquals(first, session["id"])
        val x = (error["exceptions"] as List<Map<String, Any?>>).single()
        assertEquals("ApplicationNotResponding", x["type"])
        assertEquals("Input dispatching timed out", x["message"])
        assertTrue((error["steps"] as List<Map<String, Any?>>).any { it["body"] == "tapped pay" })
        val report = error["report"] as Map<String, Any?>
        assertEquals("anr", report["kind"])
        assertEquals("abnormal", records().single { it.first["kind"] == "session" && it.second["id"] == first && it.first["status"] != "started" }.first["status"])
        assertEquals("application/vnd.patchpilot.anr" to "\"main\" prio=5 tid=1 Sleeping", uploads.single())
        assertEquals(2, summaries.size)

        batches.clear()
        started(listOf(other, anr))
        assertTrue(records().none { it.first["kind"] == "error" }, "an exit is recorded once")
    }

    @Test
    fun javaCrashTheHandlerSawIsLeftOutAndALongTombstoneIsDropped() {
        val original = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { _, _ -> }
        try {
            val c = started()
            Thread.getDefaultUncaughtExceptionHandler().uncaughtException(Thread.currentThread(), IllegalStateException("seen"))
            c.drain()
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(original)
        }
        val first = summaries.single()
        now += 60_000
        batches.clear()
        started(
            listOf(
                ProcessExit(now - 1_000, ProcessExit.Kind.JAVA_CRASH, "crash", first) { null },
                ProcessExit(now - 2_000, ProcessExit.Kind.NATIVE_CRASH, "signal 11", first) { ByteArray(Exits.MAX_REPORT + 1) },
            ),
        )
        val errors = records().filter { it.first["kind"] == "error" && it.second["id"] == first && it.first["mechanism"] != "jvmUncaught" }
        val native = errors.single().first
        assertEquals("osCrash", native["mechanism"])
        assertEquals("NativeCrash", (native["exceptions"] as List<Map<String, Any?>>).single()["type"])
        assertNull(native["report"], "a tombstone over 2 MiB is dropped")
        assertTrue(uploads.isEmpty())
    }

    @Test
    fun longAnrTraceIsCut() {
        val cut = Exits.report(ProcessExit(1, ProcessExit.Kind.ANR, null, "s") { ByteArray(Exits.MAX_REPORT + 5) })
        assertEquals(Exits.MAX_REPORT, cut?.size)
        assertNull(Exits.report(ProcessExit(1, ProcessExit.Kind.JAVA_CRASH, null, "s") { ByteArray(5) }))
        assertNull(Exits.report(ProcessExit(1, ProcessExit.Kind.ANR, null, "s") { error("unreadable") }))
        assertEquals(Exits.MAX_REPORT + 1, Exits.readCapped(ByteArray(Exits.MAX_REPORT * 2).inputStream()).size)
        assertEquals(7, Exits.readCapped(ByteArray(7).inputStream()).size)
    }
}
