package dev.patchpilot.data

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The session report (ADR-0039) against a stubbed delivery API. */
class SessionTest {
    private val root = Protocol.list(Protocol.obj(Json.parse(Fs.read("$VECTORS_DIR/data-protocol-v1.json")!!))["vectors"])
        .map { Protocol.obj(it) }.first { it["name"] == "data valid" }["trustedRoot"]

    private val embedded = JsonOut.write(
        linkedMapOf(
            "format" to 1L,
            "deliveryUrl" to "https://delivery.test",
            "organizationId" to "0190a000-0000-7000-8000-0000000000f0",
            "appId" to "0190a000-0000-7000-8000-00000000000a",
            "platform" to "android",
            "channel" to "production",
            "schema" to linkedMapOf("name" to "main", "major" to 2L),
            "defaults" to linkedMapOf<String, Any?>(),
            "root" to root,
        ),
    ).encodeToByteArray()

    private class Stub(val status: Int?) : DataHttp {
        var url = ""
        var sent = ""

        override fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult {
            this.url = url
            sent = body.decodeToString()
            return HttpResult(status ?: throw Fail("network"), "{}".encodeToByteArray())
        }

        override fun get(url: String, maxBytes: Long): ByteArray = throw Fail("http_404")
    }

    private fun sdk(http: DataHttp, appVersion: String = "2.1.0"): PatchPilotData {
        val dir = "$SCRATCH_DIR/session-${Codec.hex(randomBytes(6))}".also { Fs.mkdirs(it) }
        return PatchPilotData(embedded, dir, appVersion, http)
    }

    @Test
    fun reportsOneSessionWithoutARuntime() = runTest {
        val http = Stub(202)
        val data = sdk(http)
        assertTrue(data.reportSession())
        assertEquals("https://delivery.test/v1/events", http.url)
        val b = Protocol.obj(Json.parse(http.sent.encodeToByteArray()))
        assertNull(b["runtimeId"])
        assertEquals(listOf("1", "android", "production", data.installationId, SDK_VERSION, "2.1.0"),
            listOf(b["protocol"].toString(), b["platform"], b["channel"], b["installationId"], b["sdkVersion"], b["appVersion"]))
        val e = Protocol.obj(Protocol.list(b["events"]).single())
        assertEquals("session_start", e["type"])
        assertTrue(Regex("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$").matches(e["id"] as String))
    }

    @Test
    fun failuresAreFalseAndAnInvalidAppVersionIsLeftOut() = runTest {
        assertFalse(sdk(Stub(400)).reportSession())
        assertFalse(sdk(Stub(null)).reportSession())
        val http = Stub(202)
        sdk(http, appVersion = "2 1").reportSession()
        assertNull(Protocol.obj(Json.parse(http.sent.encodeToByteArray()))["appVersion"])
    }

    @Test
    fun majorMinor() {
        assertEquals(listOf("15", "15.1", "18.2", null), listOf("15", "15.1.2", "Version 18.2 (Build 22C)", "beta").map { Session.majorMinor(it) })
    }
}
