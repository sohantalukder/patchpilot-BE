package dev.patchpilot.data

public class HttpResult(public val status: Int, public val body: ByteArray)

/** The network, behind an interface so the engine runs (and is tested) without one. Calls block; the SDK makes them off the main thread. */
public interface DataHttp {
    /** POSTs a JSON body and returns the status and body; throws when the body is over maxBytes. */
    public fun post(url: String, body: ByteArray, maxBytes: Int): HttpResult

    /** GETs url; throws unless the status is 200, or when the body is over maxBytes. */
    public fun get(url: String, maxBytes: Long): ByteArray
}

internal expect fun defaultHttp(): DataHttp
