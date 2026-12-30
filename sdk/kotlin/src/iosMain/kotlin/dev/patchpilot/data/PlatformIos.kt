@file:OptIn(ExperimentalForeignApi::class, BetaInteropApi::class)

package dev.patchpilot.data

import kotlinx.cinterop.BetaInteropApi
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.convert
import kotlinx.cinterop.ptr
import kotlinx.cinterop.reinterpret
import kotlinx.cinterop.useContents
import kotlinx.cinterop.usePinned
import platform.CoreCrypto.CC_SHA256
import platform.CoreCrypto.CC_SHA256_DIGEST_LENGTH
import platform.CoreFoundation.CFDataCreate
import platform.CoreFoundation.CFDataRef
import platform.CoreFoundation.CFDictionaryAddValue
import platform.CoreFoundation.CFDictionaryCreateMutable
import platform.CoreFoundation.CFRelease
import platform.CoreFoundation.kCFTypeDictionaryKeyCallBacks
import platform.CoreFoundation.kCFTypeDictionaryValueCallBacks
import platform.Foundation.NSData
import platform.Foundation.NSDate
import platform.Foundation.NSFileManager
import platform.Foundation.NSProcessInfo
import platform.Foundation.NSHTTPURLResponse
import platform.Foundation.NSMutableURLRequest
import platform.Foundation.NSString
import platform.Foundation.NSURL
import platform.Foundation.NSURLRequest
import platform.Foundation.NSURLSession
import platform.Foundation.NSURLSessionConfiguration
import platform.Foundation.NSURLSessionTask
import platform.Foundation.NSURLSessionTaskDelegateProtocol
import platform.darwin.NSObject
import platform.Foundation.create
import platform.Foundation.dataTaskWithRequest
import platform.Foundation.dataWithContentsOfFile
import platform.Foundation.precomposedStringWithCanonicalMapping
import platform.Foundation.setHTTPBody
import platform.Foundation.setHTTPMethod
import platform.Foundation.setValue
import platform.Foundation.timeIntervalSince1970
import platform.Security.SecKeyCreateWithData
import platform.Security.SecKeyVerifySignature
import platform.Security.SecRandomCopyBytes
import platform.Security.kSecAttrKeyClass
import platform.Security.kSecAttrKeyClassPublic
import platform.Security.kSecAttrKeyType
import platform.Security.kSecAttrKeyTypeECSECPrimeRandom
import platform.Security.kSecKeyAlgorithmECDSASignatureMessageX962SHA256
import platform.Security.kSecRandomDefault
import platform.darwin.DISPATCH_TIME_FOREVER
import platform.darwin.dispatch_semaphore_create
import platform.darwin.dispatch_semaphore_signal
import platform.darwin.dispatch_semaphore_wait
import platform.posix.fclose
import platform.posix.fflush
import platform.posix.fileno
import platform.posix.fopen
import platform.posix.fsync
import platform.posix.fwrite
import platform.posix.memcpy

// iOS: Security.framework, CommonCrypto, Foundation and POSIX files. Nothing here is our own cryptography.

internal actual fun sha256(b: ByteArray): ByteArray {
    val out = UByteArray(CC_SHA256_DIGEST_LENGTH)
    out.usePinned { o ->
        if (b.isEmpty()) {
            CC_SHA256(null, 0u, o.addressOf(0))
        } else {
            b.usePinned { CC_SHA256(it.addressOf(0), b.size.convert(), o.addressOf(0)) }
        }
    }
    return out.toByteArray()
}

private fun cfData(b: ByteArray): CFDataRef? =
    if (b.isEmpty()) CFDataCreate(null, null, 0) else b.usePinned { CFDataCreate(null, it.addressOf(0).reinterpret(), b.size.convert()) }

/** Security wants the X9.63 point (04 || X || Y), the last 65 bytes of a P-256 SubjectPublicKeyInfo. */
private fun <T> withKey(spki: ByteArray, use: (platform.Security.SecKeyRef) -> T): T? {
    val point = cfData(spki.copyOfRange(spki.size - 65, spki.size)) ?: return null
    val attrs = CFDictionaryCreateMutable(null, 2, kCFTypeDictionaryKeyCallBacks.ptr, kCFTypeDictionaryValueCallBacks.ptr)
    try {
        CFDictionaryAddValue(attrs, kSecAttrKeyType, kSecAttrKeyTypeECSECPrimeRandom)
        CFDictionaryAddValue(attrs, kSecAttrKeyClass, kSecAttrKeyClassPublic)
        val key = SecKeyCreateWithData(point, attrs, null) ?: return null
        try {
            return use(key)
        } finally {
            CFRelease(key)
        }
    } finally {
        CFRelease(attrs)
        CFRelease(point)
    }
}

internal actual fun p256KeyValid(spki: ByteArray): Boolean = withKey(spki) { true } ?: false

internal actual fun p256Verify(spki: ByteArray, message: ByteArray, signature: ByteArray): Boolean {
    val msg = cfData(message) ?: return false
    val sig = cfData(signature) ?: run { CFRelease(msg); return false }
    try {
        return withKey(spki) { SecKeyVerifySignature(it, kSecKeyAlgorithmECDSASignatureMessageX962SHA256, msg, sig, null) } ?: false
    } finally {
        CFRelease(msg)
        CFRelease(sig)
    }
}

@Suppress("CAST_NEVER_SUCCEEDS")
internal actual fun isNfc(s: String): Boolean = (s as NSString).precomposedStringWithCanonicalMapping == s

internal actual fun randomBytes(n: Int): ByteArray {
    val out = ByteArray(n)
    val rc = out.usePinned { SecRandomCopyBytes(kSecRandomDefault, n.convert(), it.addressOf(0)) }
    check(rc == 0) { "SecRandomCopyBytes failed" }
    return out
}

internal actual fun nowSeconds(): Long = NSDate().timeIntervalSince1970.toLong()

@OptIn(ExperimentalForeignApi::class)
internal actual fun osVersion(): String? =
    NSProcessInfo.processInfo.operatingSystemVersion.useContents { "$majorVersion.$minorVersion" }

internal fun NSData.bytesCopy(): ByteArray {
    val n = length.toInt()
    if (n == 0) return ByteArray(0)
    return ByteArray(n).also { out -> out.usePinned { memcpy(it.addressOf(0), bytes, length) } }
}

internal fun ByteArray.toNSData(): NSData =
    if (isEmpty()) NSData() else usePinned { NSData.create(bytes = it.addressOf(0), length = size.convert()) }

internal actual object Fs {
    private val fm get() = NSFileManager.defaultManager

    actual fun read(path: String): ByteArray? = NSData.dataWithContentsOfFile(path)?.bytesCopy()

    actual fun write(path: String, data: ByteArray) {
        val f = fopen(path, "wb") ?: throw Fail("storage")
        try {
            val n = if (data.isEmpty()) 0uL else data.usePinned { fwrite(it.addressOf(0), 1u, data.size.convert(), f) }
            if (n.toLong() != data.size.toLong() || fflush(f) != 0 || fsync(fileno(f)) != 0) throw Fail("storage")
        } finally {
            fclose(f)
        }
    }

    actual fun mkdirs(path: String) {
        fm.createDirectoryAtPath(path, withIntermediateDirectories = true, attributes = null, error = null)
    }

    actual fun delete(path: String) {
        fm.removeItemAtPath(path, error = null)
    }

    actual fun list(dir: String): List<String> =
        fm.contentsOfDirectoryAtPath(dir, error = null)?.map { it as String } ?: emptyList()

    actual fun rename(from: String, to: String): Boolean = platform.posix.rename(from, to) == 0
}

/** Refuses every redirect, so the task finishes with the 3xx response and the engine treats it as an error. */
private class NoRedirects : NSObject(), NSURLSessionTaskDelegateProtocol {
    override fun URLSession(
        session: NSURLSession,
        task: NSURLSessionTask,
        willPerformHTTPRedirection: NSHTTPURLResponse,
        newRequest: NSURLRequest,
        completionHandler: (NSURLRequest?) -> Unit,
    ) = completionHandler(null)
}

/**
 * An ephemeral NSURLSession (no cache, no cookies) with 30 second timeouts and no redirects, like the Swift SDK.
 * Certificate validation is the system's; nothing here relaxes it.
 */
public class UrlSessionHttp : DataHttp {
    private val session = NSURLSession.sessionWithConfiguration(
        NSURLSessionConfiguration.ephemeralSessionConfiguration, NoRedirects(), delegateQueue = null,
    )

    override fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult {
        val req = request(url)
        req.setHTTPMethod("POST")
        req.setValue("application/json", forHTTPHeaderField = "Content-Type")
        req.setHTTPBody(body.toNSData())
        val (status, data) = send(req)
        // shortcut: NSURLSession buffers the whole body before the size check; use a delegate to stop early if that matters.
        if (data.size > maxBytes) throw Fail("too_large")
        return HttpResult(status, data)
    }

    override fun get(url: String, maxBytes: Long): ByteArray {
        val (status, data) = send(request(url))
        if (status != 200) throw Fail("http_$status")
        if (data.size > maxBytes) throw Fail("too_large")
        return data
    }

    private fun request(url: String): NSMutableURLRequest {
        val u = NSURL.URLWithString(url) ?: throw Fail("url")
        return NSMutableURLRequest(uRL = u).apply { setTimeoutInterval(30.0) }
    }

    private fun send(req: NSMutableURLRequest): Pair<Int, ByteArray> {
        val done = dispatch_semaphore_create(0)
        var result: Pair<Int, ByteArray>? = null
        session.dataTaskWithRequest(req) { data, response, error ->
            if (error == null) result = ((response as? NSHTTPURLResponse)?.statusCode?.toInt() ?: 0) to (data?.bytesCopy() ?: ByteArray(0))
            dispatch_semaphore_signal(done)
        }.resume()
        dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER)
        return result ?: throw Fail("network")
    }
}

internal actual fun defaultHttp(): DataHttp = UrlSessionHttp()
