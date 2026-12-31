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

    private val http = object : MonitorHttp {
        override fun post(url: String, body: ByteArray): HttpAnswer {
            val json = Json.parse(String(body)) as Map<String, Any?>
            return when (url.substringAfter("/v1/monitor/")) {
                "config" -> HttpAnswer(
                    200,
                    """{"protocols":[1],"monitoring":"on","capture":{"screenshot":$allowed,"video":false,"taps":false},"launchCrashWaitMs":0,"token":"ppmt_test","expiresAt":${now + 86_400_000}}""".toByteArray(),
                    null,
                )
                else -> {
                    records.addAll(json["records"] as List<Map<String, Any?>>)
                    HttpAnswer(202, """{"accepted":1,"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"on"}""".toByteArray(), null)
                }
            }
        }

        override fun upload(url: String, jpeg: ByteArray, token: String): HttpAnswer {
            uploads.add(Triple(url.substringAfter("/v1/monitor/attachments/"), jpeg, token))
            return HttpAnswer(uploadStatus, ByteArray(0), if (uploadStatus == 429) 60 else null)
        }
    }

    private val jpeg = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 1, 2, 3)
    private val screen = ScreenCapture {
        captures++
        MonitorScreenshot(jpeg, 590, 1280, listOf(MonitorMask(24, 310, 542, 40, "text"), MonitorMask(500, 1270, 200, 40, "image")))
    }

    private val embedded = Embedded.parse(
        """{"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android","channel":"production","capture":{"screenshot":true,"video":false,"taps":false}}""",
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

    @Test
    fun aScreenshotOverTheLimitsIsLeftOut() {
        assertNull(Screenshots.member("id", MonitorScreenshot(jpeg, 1281, 10, emptyList())))
        assertNull(Screenshots.member("id", MonitorScreenshot(ByteArray(Screenshots.MAX_BYTES + 1), 10, 10, emptyList())))
        assertEquals(emptyList<Any?>(), Screenshots.member("id", MonitorScreenshot(jpeg, 10, 10, listOf(MonitorMask(20, 20, 5, 5, "text"))))!!["masks"])
    }
}
