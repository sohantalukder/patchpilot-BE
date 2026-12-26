package dev.patchpilot.data

/**
 * delivery-api's answer to `POST /v1/store/check` (ADR-0031): whether the store has a newer build than this one.
 * [status] is `update_available`, `up_to_date` or `unknown`; [priority] is Play's in-app update priority (0-5).
 * patchpilot-store turns this into an update prompt; most apps use that instead.
 */
public class StoreStatus(public val status: String, public val latestVersion: String?, public val priority: Int?)

internal object StoreCheck {
    private const val MAX_RESPONSE = 4096

    /** One check. A 503 is an answer (`unknown`, don't prompt); any other non-200 status or bad body throws [Fail]. */
    fun run(http: DataHttp, e: Embedded, installedVersion: String): StoreStatus {
        val body = JsonOut.write(
            linkedMapOf(
                "protocol" to 1L, "organizationId" to e.organizationId, "appId" to e.appId,
                "platform" to e.platform, "installedVersion" to installedVersion,
            ),
        ).encodeToByteArray()
        val res = http.post("${e.deliveryUrl}/v1/store/check", body, MAX_RESPONSE)
        if (res.status != 200 && res.status != 503) throw Fail("http_${res.status}")
        val o = Protocol.obj(Json.parse(res.body))
        val status = Protocol.str(o["status"])
        if (status !in setOf("update_available", "up_to_date", "unknown")) throw Fail("parse")
        val priority = o["priority"]?.let { Protocol.long(it) }
        if (priority != null && priority !in 0..5) throw Fail("parse")
        return StoreStatus(status, o["latestVersion"]?.let { Protocol.str(it) }, priority?.toInt())
    }
}
