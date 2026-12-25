package dev.patchpilot.data

import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

/** The real HTTP client against a local server whose every path redirects to one that would answer 200. */
class RedirectTest {
    private val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0).apply {
        createContext("/") { ex ->
            if (ex.requestURI.path == "/ok") {
                ex.sendResponseHeaders(200, 2)
                ex.responseBody.use { it.write("ok".encodeToByteArray()) }
            } else {
                ex.responseHeaders.add("Location", "/ok")
                ex.sendResponseHeaders(302, -1)
                ex.close()
            }
        }
        start()
    }
    private val base = "http://127.0.0.1:${server.address.port}"

    @AfterTest
    fun stop() = server.stop(0)

    @Test
    fun redirectsAreNotFollowed() {
        val http = UrlConnectionHttp()
        assertEquals("ok", http.get("$base/ok", 10).decodeToString())
        assertEquals("http_302", assertFailsWith<Fail> { http.get("$base/file", 10) }.code)
        assertEquals(302, http.post("$base/v1/data/check", "{}".encodeToByteArray(), 10).status)
    }
}
