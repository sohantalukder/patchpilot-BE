package dev.patchpilot.rn.core

/** delivery-api's answer to `POST /v1/store/check` (ADR-0031): `update_available`, `up_to_date` or `unknown`. */
class StoreStatus(val status: String, val latestVersion: String?, val priority: Long?)

object StoreCheck {
    private const val MAX_RESPONSE = 4096

    /** One check for the store build [installedVersion] (versionName). A 503 is an answer (`unknown`); other failures throw. */
    fun run(http: Http, e: Embedded, installedVersion: String): StoreStatus {
        val body = JsonOut.write(
            linkedMapOf(
                "protocol" to 1L, "organizationId" to e.organizationId, "appId" to e.appId,
                "platform" to e.platform, "installedVersion" to installedVersion,
            ),
        ).toByteArray()
        val (status, res) = http.postJson("${e.deliveryUrl}/v1/store/check", body, MAX_RESPONSE)
        if (status != 200 && status != 503) throw Fail("http_$status")
        val o = Protocol.obj(Json.parse(res))
        val s = Protocol.str(o["status"])
        if (s !in setOf("update_available", "up_to_date", "unknown")) throw Fail("parse")
        val priority = o["priority"]?.let { Protocol.long(it) }
        if (priority != null && priority !in 0..5) throw Fail("parse")
        return StoreStatus(s, o["latestVersion"]?.let { Protocol.str(it) }, priority)
    }
}
