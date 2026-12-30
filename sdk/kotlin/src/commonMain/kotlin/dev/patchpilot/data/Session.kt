package dev.patchpilot.data

/** This SDK's version, sent with session reports. Keep it equal to the Gradle `version`. */
internal const val SDK_VERSION = "0.1.0"

/** The OS's major.minor version (such as 15 or 18.2), or null when unknown. */
internal expect fun osVersion(): String?

/** The session report (ADR-0039): one session_start event in a delivery-api event batch without a runtime. */
internal object Session {
    private const val MAX_RESPONSE = 4096
    private val osPattern = Regex("^[0-9]{1,3}(\\.[0-9]{1,3})?$")
    private val versionPattern = Regex("^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$")

    fun body(e: Embedded, installationId: String, appVersion: String, os: String?, now: Long): ByteArray =
        JsonOut.write(
            linkedMapOf(
                "protocol" to 1L,
                "organizationId" to e.organizationId,
                "appId" to e.appId,
                "platform" to e.platform,
                "channel" to e.channel,
                "installationId" to installationId,
                "osVersion" to os?.takeIf { osPattern.matches(it) },
                "sdkVersion" to SDK_VERSION,
                "appVersion" to appVersion.takeIf { versionPattern.matches(it) },
                "events" to listOf(linkedMapOf("id" to uuid4(), "type" to "session_start", "time" to now)),
            ),
        ).encodeToByteArray()

    /** Sends one report; true when delivery-api took it (202). Never throws. */
    fun report(http: DataHttp, e: Embedded, installationId: String, appVersion: String, now: Long): Boolean = try {
        http.post("${e.deliveryUrl}/v1/events", body(e, installationId, appVersion, osVersion(), now), MAX_RESPONSE).status == 202
    } catch (x: Exception) {
        false
    }

    /** A random (version 4) UUID. */
    fun uuid4(): String {
        val b = randomBytes(16)
        b[6] = ((b[6].toInt() and 0x0f) or 0x40).toByte()
        b[8] = ((b[8].toInt() and 0x3f) or 0x80).toByte()
        val h = Codec.hex(b)
        return "${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-${h.substring(16, 20)}-${h.substring(20)}"
    }

    /** "15", "15.1.2" or "Version 18.2 (Build x)" to major.minor. */
    fun majorMinor(raw: String?): String? =
        raw?.let { Regex("[0-9]{1,3}(\\.[0-9]{1,3})?").find(it)?.value }
}
