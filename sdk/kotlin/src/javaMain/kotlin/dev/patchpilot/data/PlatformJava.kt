package dev.patchpilot.data

import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.text.Normalizer

// Android and the JVM share this file: java.security, java.io and HttpURLConnection.

internal actual fun sha256(b: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(b)

private fun publicKey(spki: ByteArray) = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(spki))

internal actual fun p256KeyValid(spki: ByteArray): Boolean = try {
    publicKey(spki)
    true
} catch (e: Exception) {
    false
}

internal actual fun p256Verify(spki: ByteArray, message: ByteArray, signature: ByteArray): Boolean {
    val v = Signature.getInstance("SHA256withECDSA")
    v.initVerify(publicKey(spki))
    v.update(message)
    return v.verify(signature)
}

internal actual fun isNfc(s: String): Boolean = Normalizer.isNormalized(s, Normalizer.Form.NFC)

internal actual fun randomBytes(n: Int): ByteArray = ByteArray(n).also { SecureRandom().nextBytes(it) }

internal actual fun nowSeconds(): Long = System.currentTimeMillis() / 1000

/** Android's release (read reflectively, since this source set also builds the plain JVM target); null on the JVM. */
internal actual fun osVersion(): String? = try {
    Session.majorMinor(Class.forName("android.os.Build\$VERSION").getField("RELEASE").get(null) as? String)
} catch (e: Exception) {
    null
}

internal actual object Fs {
    actual fun read(path: String): ByteArray? = File(path).takeIf { it.isFile }?.readBytes()

    actual fun write(path: String, data: ByteArray) {
        FileOutputStream(path).use { out ->
            out.write(data)
            out.fd.sync()
        }
    }

    actual fun mkdirs(path: String) {
        File(path).mkdirs()
    }

    actual fun delete(path: String) {
        File(path).deleteRecursively()
    }

    actual fun list(dir: String): List<String> = File(dir).list()?.toList() ?: emptyList()

    actual fun rename(from: String, to: String): Boolean = File(from).renameTo(File(to))
}

/**
 * HttpURLConnection with 30 second timeouts and no redirects (a redirect target never passed the URL check; the
 * engine treats the 3xx status as an error). Certificate validation is the platform's; nothing here relaxes it.
 */
public class UrlConnectionHttp : DataHttp {
    override fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult {
        val c = URL(url).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 30_000
            c.readTimeout = 30_000
            c.instanceFollowRedirects = false
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.outputStream.use { it.write(body) }
            val status = c.responseCode
            val stream = if (status >= 400) c.errorStream else c.inputStream
            return HttpResult(status, stream?.use { readCapped(it, maxBytes.toLong()) } ?: ByteArray(0))
        } finally {
            c.disconnect()
        }
    }

    override fun get(url: String, maxBytes: Long): ByteArray {
        val c = URL(url).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 30_000
            c.readTimeout = 30_000
            c.instanceFollowRedirects = false
            if (c.responseCode != 200) throw Fail("http_${c.responseCode}")
            return c.inputStream.use { readCapped(it, maxBytes) }
        } finally {
            c.disconnect()
        }
    }

    private fun readCapped(input: java.io.InputStream, max: Long): ByteArray {
        val out = java.io.ByteArrayOutputStream()
        val buf = ByteArray(64 * 1024)
        while (true) {
            val k = input.read(buf)
            if (k < 0) return out.toByteArray()
            if (out.size() + k > max) throw Fail("too_large")
            out.write(buf, 0, k)
        }
    }
}

internal actual fun defaultHttp(): DataHttp = UrlConnectionHttp()
