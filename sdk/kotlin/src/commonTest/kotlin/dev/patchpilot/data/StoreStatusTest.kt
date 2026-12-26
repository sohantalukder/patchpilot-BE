package dev.patchpilot.data

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

/** `POST /v1/store/check` against a stubbed delivery API, and the embedded file's optional appStoreId. */
class StoreStatusTest {
    private val root = Protocol.list(Protocol.obj(Json.parse(Fs.read("$VECTORS_DIR/data-protocol-v1.json")!!))["vectors"])
        .map { Protocol.obj(it) }.first { it["name"] == "data valid" }["trustedRoot"]

    private fun embedded(appStoreId: String? = null) = JsonOut.write(
        linkedMapOf(
            "format" to 1L,
            "deliveryUrl" to "https://delivery.test/",
            "organizationId" to "0190a000-0000-7000-8000-0000000000f0",
            "appId" to "0190a000-0000-7000-8000-00000000000a",
            "platform" to "ios",
            "channel" to "production",
            "schema" to linkedMapOf("name" to "main", "major" to 2L),
            "defaults" to linkedMapOf<String, Any?>(),
            "root" to root,
        ).apply { if (appStoreId != null) put("appStoreId", appStoreId) },
    ).encodeToByteArray()

    private class Stub(val status: Int, val body: String) : DataHttp {
        var url = ""
        var sent = ""

        override fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult {
            this.url = url
            sent = body.decodeToString()
            return HttpResult(status, this.body.encodeToByteArray())
        }

        override fun get(url: String, maxBytes: Long): ByteArray = throw Fail("http_404")
    }

    private fun sdk(http: DataHttp, appStoreId: String? = "1234567890"): PatchPilotData {
        val dir = "$SCRATCH_DIR/store-${Codec.hex(randomBytes(6))}".also { Fs.mkdirs(it) }
        return PatchPilotData(embedded(appStoreId), dir, "1.2.0", http)
    }

    @Test
    fun updateAvailable() = runTest {
        val http = Stub(200, """{"status":"update_available","latestVersion":"1.3.0","priority":4}""")
        val s = sdk(http).storeStatus()
        assertEquals("https://delivery.test/v1/store/check", http.url)
        assertEquals(
            """{"protocol":1,"organizationId":"0190a000-0000-7000-8000-0000000000f0","appId":"0190a000-0000-7000-8000-00000000000a","platform":"ios","installedVersion":"1.2.0"}""",
            http.sent,
        )
        assertEquals(listOf("update_available", "1.3.0", 4), listOf(s.status, s.latestVersion, s.priority))
    }

    @Test
    fun unavailableIsAnAnswerAndOtherErrorsThrow() = runTest {
        assertEquals("unknown", sdk(Stub(503, """{"status":"unknown"}""")).storeStatus().status)
        assertEquals("http_429", assertFailsWith<Fail> { sdk(Stub(429, "{}")).storeStatus() }.code)
        assertEquals("parse", assertFailsWith<Fail> { sdk(Stub(200, """{"status":"maybe"}""")).storeStatus() }.code)
        assertEquals("parse", assertFailsWith<Fail> { sdk(Stub(200, """{"status":"update_available","priority":9}""")).storeStatus() }.code)
    }

    @Test
    fun appStoreIdIsOptionalAndNumeric() {
        assertEquals("1234567890", sdk(Stub(200, "{}")).appStoreId)
        assertNull(sdk(Stub(200, "{}"), appStoreId = null).appStoreId)
        assertEquals("parse", assertFailsWith<Fail> { Embedded.parse(embedded("id123")) }.code)
    }
}
