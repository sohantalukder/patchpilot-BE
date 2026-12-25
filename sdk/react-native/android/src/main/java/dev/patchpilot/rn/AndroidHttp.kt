package dev.patchpilot.rn

import dev.patchpilot.rn.core.Fail
import dev.patchpilot.rn.core.Http
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL

/** HttpURLConnection with timeouts, no redirects (a redirect could leave https) and a response size cap. */
internal class AndroidHttp : Http {
    override fun postJson(url: String, body: ByteArray, maxBytes: Int): Pair<Int, ByteArray> {
        val c = open(url)
        try {
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.setRequestProperty("Accept", "application/json")
            c.setFixedLengthStreamingMode(body.size)
            c.outputStream.use { it.write(body) }
            val status = c.responseCode
            val stream = if (status < 400) c.inputStream else c.errorStream
            return status to (stream?.use { readCapped(it, maxBytes) } ?: ByteArray(0))
        } finally {
            c.disconnect()
        }
    }

    override fun get(url: String, read: (InputStream) -> Unit) {
        val c = open(url)
        try {
            if (c.responseCode != 200) throw Fail("http_${c.responseCode}")
            c.inputStream.use(read)
        } finally {
            c.disconnect()
        }
    }

    private fun open(url: String): HttpURLConnection = (URL(url).openConnection() as HttpURLConnection).apply {
        connectTimeout = 10_000
        readTimeout = 20_000
        instanceFollowRedirects = false
        useCaches = false
    }

    private fun readCapped(input: InputStream, max: Int): ByteArray {
        val out = ByteArrayOutputStream()
        val buf = ByteArray(16 * 1024)
        while (true) {
            val n = input.read(buf)
            if (n < 0) break
            if (out.size() + n > max) throw Fail("parse")
            out.write(buf, 0, n)
        }
        return out.toByteArray()
    }
}
