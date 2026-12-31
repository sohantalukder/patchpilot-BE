package dev.patchpilot.monitor

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** `PatchPilotMonitor.embedded.json` (monitor-v1, "Device SDK"). Every member is required; unknown ones are refused. */
internal class Embedded(
    val ingestUrl: String,
    val organizationId: String,
    val appId: String,
    val platform: String,
    val channel: String,
    val capture: Map<String, Boolean>,
) {
    companion object {
        private val UUID = Regex("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
        private val CHANNEL = Regex("[a-z0-9][a-z0-9-]{0,38}")
        private val CAPTURE = setOf("screenshot", "video", "taps")

        /** The parsed file, or null when it is malformed in any way. */
        fun parse(text: String): Embedded? = try {
            @Suppress("UNCHECKED_CAST")
            val o = Json.parse(text) as Map<String, Any?>
            val c = o["capture"] as Map<String, Any?>
            val ok = o.keys == setOf("format", "ingestUrl", "organizationId", "appId", "platform", "channel", "capture") &&
                o["format"] == 1L && c.keys == CAPTURE && c.values.all { it is Boolean } &&
                UUID.matches(o["organizationId"] as String) && UUID.matches(o["appId"] as String) &&
                (o["platform"] == "android" || o["platform"] == "ios") && CHANNEL.matches(o["channel"] as String) &&
                urlAllowed(o["ingestUrl"] as String)
            if (!ok) null else Embedded(
                (o["ingestUrl"] as String).trimEnd('/'), o["organizationId"] as String, o["appId"] as String,
                o["platform"] as String, o["channel"] as String, c.mapValues { it.value as Boolean },
            )
        } catch (e: Exception) {
            null
        }

        private val LOOPBACK = setOf("127.0.0.1", "localhost", "[::1]")
        private val URL_SHAPE = Regex("(https?)://([^/?#]*)([/?#].*)?")

        /** https, or plain http only to this device's loopback; no user info. */
        fun urlAllowed(url: String): Boolean {
            val m = URL_SHAPE.matchEntire(url) ?: return false
            val authority = m.groupValues[2]
            if (authority.isEmpty() || '@' in authority || url.any { it <= ' ' }) return false
            val host = if (authority.startsWith("[")) authority.substringBefore(']') + "]" else authority.substringBefore(':')
            return host.isNotEmpty() && (m.groupValues[1] == "https" || host.lowercase() in LOOPBACK)
        }
    }
}

/** An HTTP answer: the status, at most 64 KiB of body, and Retry-After in seconds when it was a number. */
public class HttpAnswer(public val status: Int, public val body: ByteArray, public val retryAfterSeconds: Long?)

/** How the core reaches ingest. Throws IOException when there is no answer. Tests pass a fake. */
public fun interface MonitorHttp {
    @Throws(IOException::class)
    public fun post(url: String, body: ByteArray): HttpAnswer

    /** Uploads a screenshot's JPEG or a frames bundle with the installation token (monitor-v1, "attachments"). */
    @Throws(IOException::class)
    public fun upload(url: String, body: ByteArray, token: String, contentType: String): HttpAnswer = post(url, body)
}

/**
 * HttpURLConnection with 30 second timeouts and no redirects (a redirect target never passed the URL check).
 * Certificate validation is the platform's; nothing here relaxes it.
 */
internal object UrlConnectionHttp : MonitorHttp {
    override fun post(url: String, body: ByteArray): HttpAnswer = send(url, body, "application/json", null)

    override fun upload(url: String, body: ByteArray, token: String, contentType: String): HttpAnswer = send(url, body, contentType, token)

    private fun send(url: String, body: ByteArray, contentType: String, token: String?): HttpAnswer {
        val c = URL(url).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 30_000
            c.readTimeout = 30_000
            c.instanceFollowRedirects = false
            c.useCaches = false
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", contentType)
            token?.let { c.setRequestProperty("Authorization", "Bearer $it") }
            c.outputStream.use { it.write(body) }
            val status = c.responseCode
            val stream = if (status >= 400) c.errorStream else c.inputStream
            val out = ByteArrayOutputStream()
            stream?.use { s ->
                val buf = ByteArray(8_192)
                while (out.size() < 65_536) {
                    val k = s.read(buf)
                    if (k < 0) break
                    out.write(buf, 0, k)
                }
            }
            return HttpAnswer(status, out.toByteArray(), c.getHeaderField("Retry-After")?.trim()?.toLongOrNull())
        } finally {
            c.disconnect()
        }
    }
}
