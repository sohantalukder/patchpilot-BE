package dev.patchpilot.data

/**
 * The build-time file the app ships (`PatchPilotData.embedded.json`, the same shape as the Swift SDK's), like
 * PatchPilot.embedded.json in ADR-0016:
 *
 * ```json
 * {
 *   "format": 1,
 *   "deliveryUrl": "https://delivery.example.com",
 *   "organizationId": "<uuid>", "appId": "<uuid>", "platform": "android", "channel": "production",
 *   "schema": { "name": "main", "major": 2 },
 *   "defaults": { "home.title": { "type": "string", "value": "Welcome" } },
 *   "root": { "payloadType": "application/vnd.patchpilot.root.v1+json", "payload": "...", "signatures": [...] },
 *   "appStoreId": "1234567890"
 * }
 * ```
 *
 * `defaults` follows the data manifest's `config` rules and holds the values the app uses until (and whenever) no
 * signed revision is active. `root` is the app's root envelope; the store build vouches for it. The optional
 * `appStoreId` is the app's numeric App Store ID, which patchpilot-store opens on iOS.
 */
internal class Embedded(
    val deliveryUrl: String,
    val organizationId: String,
    val appId: String,
    val platform: String,
    val channel: String,
    val schema: SchemaRef,
    val config: Map<String, ConfigValue>,
    val root: Protocol.Envelope,
    val appStoreId: String?,
) {
    /** The data target's key for the generation counter: (app, platform, channel, schema name, schema major). */
    val target = "$appId/$platform/$channel/${schema.name}@${schema.major}"

    companion object {
        private val APP_STORE_ID = Regex("[1-9][0-9]{0,19}")

        fun parse(bytes: ByteArray): Embedded {
            val required = setOf("format", "deliveryUrl", "organizationId", "appId", "platform", "channel", "schema", "defaults", "root")
            val o = Protocol.fields(Json.parse(bytes), required + "appStoreId", required)
            if (Protocol.long(o["format"]) != 1L) throw Fail("parse")
            val org = Protocol.str(o["organizationId"])
            val app = Protocol.str(o["appId"])
            if (!Codec.isUuid(org) || !Codec.isUuid(app)) throw Fail("parse")
            val platform = Protocol.str(o["platform"])
            if (platform != "android" && platform != "ios") throw Fail("parse")
            val channel = Protocol.str(o["channel"])
            if (!Protocol.CHANNEL.matches(channel)) throw Fail("parse")
            val schema = SchemaRef.parse(o["schema"])
            if (!schema.valid()) throw Fail("parse")
            val url = Protocol.str(o["deliveryUrl"]).trimEnd('/')
            Urls.check(url)
            val appStoreId = o["appStoreId"]?.let { Protocol.str(it) }
            if (appStoreId != null && !APP_STORE_ID.matches(appStoreId)) throw Fail("parse")
            return Embedded(
                url, org, app, platform, channel, schema,
                Data.config(o["defaults"]), Protocol.envelope(o["root"]), appStoreId,
            )
        }
    }
}

internal object Urls {
    private val LOOPBACK = setOf("127.0.0.1", "localhost", "[::1]")
    private val URL = Regex("(https?)://([^/?#]*)([/?#].*)?")

    /** https, or plain http only to this device's loopback (local testing through adb reverse or a simulator). */
    fun check(url: String) {
        val m = URL.matchEntire(url) ?: throw Fail("url")
        val scheme = m.groupValues[1]
        val authority = m.groupValues[2]
        if (authority.isEmpty() || '@' in authority || url.any { it <= ' ' }) throw Fail("url")
        val host = if (authority.startsWith("[")) authority.substringBefore(']') + "]" else authority.substringBefore(':')
        if (host.isEmpty() || (scheme == "http" && host.lowercase() !in LOOPBACK)) throw Fail("url")
    }
}
