package dev.patchpilot.monitor

import java.io.File
import java.util.concurrent.Executors
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The core against a real ingest-api, only when PP_LIVE_INGEST is set: `<ingest URL> <organization ID> <app ID>`
 * for an Android app with monitoring on. The decoder there is the Go one, so this proves the two sides agree.
 */
@Suppress("UNCHECKED_CAST")
class LiveIngestTest {
    @Test
    fun recordsReachIngest() {
        val live = System.getenv("PP_LIVE_INGEST")?.split(' ') ?: return
        val (url, org, app) = live
        val dir = File(SCRATCH_DIR, "live-${System.nanoTime()}")
        val answers = ArrayList<Pair<Int, String>>()
        val http = MonitorHttp { u, body -> UrlConnectionHttp.post(u, body).also { answers.add(it.status to String(it.body)) } }
        val embedded = """{"format":1,"ingestUrl":"$url","organizationId":"$org","appId":"$app","platform":"android","channel":"production","capture":{"screenshot":false,"video":false,"taps":false}}"""
        val core = Core(
            MonitorEnvironment(dir, embedded, "4.2.0", "412", "15", mapOf("model" to "JVM")), Embedded.parse(embedded)!!,
            MonitorOptions(appPackage = "dev.patchpilot"), http, Executors.newSingleThreadExecutor(),
        )
        core.start()
        core.onForeground()
        core.setConsent(Consent.GRANTED)
        core.log(Severity.WARNING, "paid by jane@example.com with 4111 1111 1111 1111", mapOf("password" to "x", "cart" to "c-1"))
        core.addStep("Tapped Pay")
        core.captureError(IllegalStateException("live check", IllegalArgumentException("cause")))
        core.sendTestError()
        core.drain()
        dir.deleteRecursively()
        val config = answers.first()
        assertEquals(200, config.first, config.second)
        val records = answers.drop(1)
        val accepted = records.sumOf { (Json.parse(it.second) as Map<String, Any?>)["accepted"] as Long }
        val invalid = records.sumOf { (Json.parse(it.second) as Map<String, Any?>)["invalid"] as Long }
        println("live ingest: ${records.map { it.first }} accepted=$accepted invalid=$invalid")
        assertEquals(0L, invalid, records.toString())
        assertEquals(4L, accepted, "started, log, two errors")
    }
}
