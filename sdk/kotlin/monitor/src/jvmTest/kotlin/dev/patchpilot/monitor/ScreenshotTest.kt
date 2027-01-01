package dev.patchpilot.monitor

import java.io.File
import java.util.concurrent.Executors
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Screenshots with errors (monitor-v1, "Screenshots"): when one is taken, how it is named and uploaded. */
@Suppress("UNCHECKED_CAST")
class ScreenshotTest {
    private val dir = File(SCRATCH_DIR, "shot-${System.nanoTime()}")
    private var now = 1_798_675_200_000L
    private val records = ArrayList<Map<String, Any?>>()
    private val uploads = ArrayList<Triple<String, ByteArray, String>>()
    private var allowed = true
    private var uploadStatus = 202
    private var captures = 0
    private var video = true
    private val types = ArrayList<String>()
    private var frame = 0
    private var replays = 0.0

    private val http = object : MonitorHttp {
        override fun post(url: String, body: ByteArray): HttpAnswer {
            val json = Json.parse(String(body)) as Map<String, Any?>
            return when (url.substringAfter("/v1/monitor/")) {
                "config" -> HttpAnswer(
                    200,
                    """{"protocols":[1],"monitoring":"on","capture":{"screenshot":$allowed,"video":$video,"taps":false,"replays":$replays},"launchCrashWaitMs":0,"token":"ppmt_test","expiresAt":${now + 86_400_000}}""".toByteArray(),
                    null,
                )
                else -> {
                    records.addAll(json["records"] as List<Map<String, Any?>>)
                    HttpAnswer(202, """{"accepted":1,"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"on"}""".toByteArray(), null)
                }
            }
        }

        override fun upload(url: String, body: ByteArray, token: String, contentType: String): HttpAnswer {
            uploads.add(Triple(url.substringAfter("/v1/monitor/attachments/"), body, token))
            types.add(contentType)
            return HttpAnswer(uploadStatus, ByteArray(0), if (uploadStatus == 429) 60 else null)
        }
    }

    private val jpeg = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 1, 2, 3)
    private val screen = ScreenCapture { maxSide ->
        if (maxSide == FrameRing.MAX_SIDE) {
            MonitorScreenshot(byteArrayOf(0xFF.toByte(), 0xD8.toByte(), (frame / 2).toByte()), 216, 480, emptyList())
        } else {
            captures++
            MonitorScreenshot(jpeg, 590, 1280, listOf(MonitorMask(24, 310, 542, 40, "text"), MonitorMask(500, 1270, 200, 40, "image")))
        }
    }

    private val embedded = Embedded.parse(
        """{"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android","channel":"production","capture":{"screenshot":true,"video":true,"taps":false}}""",
    )!!

    private fun started(capture: Boolean = true, consent: Consent = Consent.GRANTED): Core {
        val env = MonitorEnvironment(dir, null, "4.2.0", "412", "15", screenCapture = screen)
        return Core(env, embedded, MonitorOptions(), http, Executors.newSingleThreadExecutor(), { now }).also {
            it.start()
            it.onForeground()
            it.setConsent(consent)
            it.setCapturing(capture)
            it.drain()
        }
    }

    private fun boom(c: Core) {
        c.captureError(IllegalStateException("boom"))
        c.drain()
    }

    private fun waiting() = File(dir, "attachments").listFiles()?.size ?: 0

    @AfterTest
    fun cleanup() {
        dir.deleteRecursively()
    }

    @Test
    fun aSampledSessionSendsReplaySegmentsAndAnUnsampledOneNone() {
        replays = 1.0
        val c = started()
        assertTrue(c.replayActive())
        repeat(31) {
            frame += 2
            now += 1_000
            c.tickFrame()
        }
        c.drain()
        c.onBackground()
        c.drain()
        val segments = records.filter { it["kind"] == "replay" }
        assertEquals(listOf(0L, 1L), segments.map { it["segment"] }, "a full segment at 30 frames, the rest at background")
        val first = segments[0]["frames"] as Map<String, Any?>
        assertEquals(30, (first["items"] as List<*>).size)
        assertEquals(setOf("application/vnd.patchpilot.replay"), types.toSet())
        assertEquals(setOf(first["id"], (segments[1]["frames"] as Map<*, *>)["id"]), uploads.map { it.first }.toSet())

        records.clear()
        replays = 0.0
        val dir2 = File(SCRATCH_DIR, "shot-${System.nanoTime()}")
        val env = MonitorEnvironment(dir2, null, "4.2.0", "412", "15", screenCapture = screen)
        val off = Core(env, embedded, MonitorOptions(), http, Executors.newSingleThreadExecutor(), { now }).also {
            it.start(); it.onForeground(); it.setConsent(Consent.GRANTED); it.setCapturing(true); it.drain()
        }
        repeat(3) { frame += 2; now += 1_000; off.tickFrame() }
        off.onBackground()
        off.drain()
        assertTrue(!off.replayActive() && records.none { it["kind"] == "replay" }, "the rate at 0 records nothing")
        dir2.deleteRecursively()
    }

    @Test
    fun anErrorCarriesItsScreenshotAndTheImageFollowsTheRecord() {
        val c = started()
        boom(c)
        val shot = records.single { it["kind"] == "error" }["screenshot"] as Map<String, Any?>
        assertEquals(590L, shot["width"])
        val masks = shot["masks"] as List<Map<String, Any?>>
        assertEquals(listOf(24L, 310L, 542L, 40L, "text"), listOf(masks[0]["x"], masks[0]["y"], masks[0]["w"], masks[0]["h"], masks[0]["kind"]))
        assertEquals(listOf(500L, 1270L, 90L, 10L), listOf(masks[1]["x"], masks[1]["y"], masks[1]["w"], masks[1]["h"]), "masks are clipped to the image")
        val (id, bytes, token) = uploads.single()
        assertEquals(shot["id"], id)
        assertTrue(bytes.contentEquals(jpeg))
        assertEquals("ppmt_test", token)
        assertEquals(0, waiting(), "a 202 deletes the file")
    }

    @Test
    fun nothingIsCapturedWithoutStartCaptureConsentOrTheConsoleSetting() {
        boom(started(capture = false))
        cleanup()
        boom(started(consent = Consent.PENDING))
        cleanup()
        allowed = false
        boom(started())
        assertEquals(0, captures)
        assertTrue(records.none { it.containsKey("screenshot") })
        assertTrue(uploads.isEmpty())
    }

    @Test
    fun stopCaptureStopsIt() {
        val c = started()
        c.setCapturing(false)
        boom(c)
        assertEquals(0, captures)
    }

    @Test
    fun aFinalAnswerDeletesTheFileAndARetryableOneKeepsIt() {
        uploadStatus = 429
        val c = started()
        boom(c)
        assertEquals(1, waiting(), "a 429 keeps the file")
        uploadStatus = 404
        now += 61_000
        c.flush()
        c.drain()
        assertEquals(2, uploads.size)
        assertEquals(0, waiting(), "a 404 deletes the file")
    }

    @Test
    fun theDeviceKeepsAtMostFiveAndRefusedConsentDeletesThem() {
        uploadStatus = 503
        val c = started()
        repeat(7) {
            now += 1
            boom(c)
        }
        assertEquals(Store.MAX_ATTACHMENTS, waiting())
        c.setConsent(Consent.REFUSED)
        c.drain()
        assertEquals(0, waiting())
    }

    /** Ticks a second apart; the frame's bytes change every second tick, so a repeat is skipped. */
    private fun tick(c: Core, n: Int = 10) = repeat(n) {
        now += 1_000
        frame++
        c.tickFrame()
    }

    @Test
    fun anErrorCarriesTheFramesOfTheLast30SecondsAsABundle() {
        val c = started()
        tick(c)
        boom(c)
        val f = records.single { it["kind"] == "error" }["frames"] as Map<String, Any?>
        val items = f["items"] as List<Map<String, Any?>>
        assertEquals(listOf(9_000L, 8_000L, 6_000L, 4_000L, 2_000L, 0L), items.map { it["t"] }, "identical frames are skipped, oldest first")
        val bundle = uploads.single { it.first == f["id"] }.second
        assertEquals(6 * (4 + 3), bundle.size)
        assertEquals(listOf(0, 0, 0, 3), bundle.take(4).map { it.toInt() and 0xff })
        assertEquals(setOf("image/jpeg", FRAMES_TYPE), types.toSet(), "both uploads, in either order")
    }

    @Test
    fun theRingForgetsFramesOlderThan30SecondsAndEmptiesAtEachError() {
        val c = started()
        tick(c, 50)
        boom(c)
        val first = (records.single { it["kind"] == "error" }["frames"] as Map<String, Any?>)["items"] as List<Map<String, Any?>>
        assertTrue(first.all { (it["t"] as Long) <= 30_000 })
        boom(c)
        assertNull(records.filter { it["kind"] == "error" }[1]["frames"], "the ring was emptied by the first error")
    }

    @Test
    fun noFramesWithoutTheVideoOptionOrInTheBackground() {
        video = false
        val c = started()
        tick(c)
        boom(c)
        cleanup()
        records.clear()
        video = true
        val d = started()
        d.onBackground()
        tick(d)
        d.onForeground()
        boom(d)
        assertTrue(records.none { it.containsKey("frames") })
    }

    @Test
    fun aWrappersFramesAreUsedAndBadOnesLeftOut() {
        val img = MonitorScreenshot(jpeg, 100, 200, emptyList())
        val (member, bundle) = FrameRing.member("id", listOf(
            CapturedFrame(31_000, img), CapturedFrame(4_000, img), CapturedFrame(4_000, img), CapturedFrame(1_000, MonitorScreenshot(jpeg, 481, 10, emptyList())), CapturedFrame(0, img),
        ))!!
        assertEquals(listOf(4_000L, 0L), (member["items"] as List<Map<String, Any?>>).map { it["t"] })
        assertEquals(2 * (4 + jpeg.size), bundle.size)
        assertNull(FrameRing.member("id", emptyList()))
    }

    @Test
    fun aScreenshotOverTheLimitsIsLeftOut() {
        assertNull(Screenshots.member("id", MonitorScreenshot(jpeg, 1281, 10, emptyList())))
        assertNull(Screenshots.member("id", MonitorScreenshot(ByteArray(Screenshots.MAX_BYTES + 1), 10, 10, emptyList())))
        assertEquals(emptyList<Any?>(), Screenshots.member("id", MonitorScreenshot(jpeg, 10, 10, listOf(MonitorMask(20, 20, 5, 5, "text"))))!!["masks"])
    }
}
