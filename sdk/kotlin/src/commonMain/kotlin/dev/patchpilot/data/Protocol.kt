package dev.patchpilot.data

/**
 * The envelope, root and rollout bucket of update protocol v1 (docs/spec/update-protocol-v1.md), shared by the data
 * protocol. Started as a copy of the React Native SDK's Protocol; crypto goes through the platform layer.
 *
 * Checks run in the spec's order and fail with the spec's failure classes, so the shared vectors compare this
 * code with the Go verifier.
 */
internal object Protocol {
    const val ROOT_TYPE = "application/vnd.patchpilot.root.v1+json"
    const val MAX_ROOT_BYTES = 64 * 1024
    private const val MAX_KEYS = 32
    private const val MAX_PATH_BYTES = 512
    val CHANNEL = Regex("[a-z0-9][a-z0-9-]{0,38}")
    val SEED = Regex("[A-Za-z0-9_-]{16,128}")

    /** DER prefix of a P-256 SubjectPublicKeyInfo with an uncompressed point: the only key form Go's verifier accepts. */
    private val P256_SPKI_PREFIX = byteArrayOf(
        0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86.toByte(), 0x48, 0xce.toByte(), 0x3d, 0x02, 0x01,
        0x06, 0x08, 0x2a, 0x86.toByte(), 0x48, 0xce.toByte(), 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00, 0x04,
    )

    // ---- envelopes ----

    class Envelope(val payloadType: String, val payload: ByteArray, val signatures: List<Pair<String, String>>) {
        fun toJson(): Map<String, Any?> = linkedMapOf(
            "payloadType" to payloadType,
            "payload" to Codec.base64Encode(payload),
            "signatures" to signatures.map { (k, s) -> linkedMapOf("keyid" to k, "sig" to s) },
        )
    }

    fun parseEnvelope(bytes: ByteArray, maxBytes: Int): Envelope {
        if (bytes.size > maxBytes) throw Fail("parse")
        return envelope(Json.parse(bytes))
    }

    /** An envelope already parsed as part of a larger JSON document (the check response, the state file). */
    fun envelope(v: Any?): Envelope {
        val o = fields(v, setOf("payloadType", "payload", "signatures"))
        val sigs = list(o["signatures"])
        if (sigs.isEmpty() || sigs.size > 4) throw Fail("parse")
        val pairs = sigs.map {
            val s = fields(it, setOf("keyid", "sig"))
            val id = str(s["keyid"])
            val sig = str(s["sig"])
            if (!Codec.isHex64(id) || sig.isEmpty() || sig.length > 128) throw Fail("parse")
            id to sig
        }
        return Envelope(str(o["payloadType"]), Codec.base64(str(o["payload"])), pairs)
    }

    fun pae(type: String, body: ByteArray): ByteArray {
        val t = type.encodeToByteArray()
        return "DSSEv1 ${t.size} $type ${body.size} ".encodeToByteArray() + body
    }

    /** A threshold of role's keys signed env; every signature by a listed key must verify. */
    fun threshold(env: Envelope, root: Root, role: Role) {
        val msg = pae(env.payloadType, env.payload)
        val ok = HashSet<String>()
        for ((id, sig) in env.signatures) {
            if (id !in role.keyIds) continue
            val good = try {
                p256Verify(root.keys.getValue(id), msg, Codec.base64(sig))
            } catch (e: Exception) {
                false
            }
            if (!good) throw Fail("signature")
            ok.add(id)
        }
        if (ok.size < role.threshold) throw Fail("threshold")
    }

    // ---- roots ----

    class Role(val keyIds: List<String>, val threshold: Int)

    class Root(
        val version: Long,
        val appId: String,
        val expires: Long,
        /** Key ID to SubjectPublicKeyInfo DER. */
        val keys: Map<String, ByteArray>,
        val root: Role,
        val content: Role,
        val deployment: Role,
        val channels: List<String>,
    )

    fun parseRoot(payload: ByteArray): Root {
        val r = fields(Json.parse(payload), setOf("schema", "version", "appId", "expiresAt", "keys", "roles"))
        if (long(r["schema"]) != 1L) throw Fail("parse")
        val version = long(r["version"])
        if (version < 1) throw Fail("parse")
        val appId = str(r["appId"])
        if (!Codec.isUuid(appId)) throw Fail("parse")
        val expires = Codec.time(str(r["expiresAt"]))
        val rawKeys = obj(r["keys"])
        if (rawKeys.isEmpty() || rawKeys.size > MAX_KEYS) throw Fail("parse")
        val keys = LinkedHashMap<String, ByteArray>()
        for ((id, k) in rawKeys) {
            val o = fields(k, setOf("alg", "publicKey"))
            if (str(o["alg"]) != "ecdsa-p256-sha256") throw Fail("parse")
            val der = Codec.base64(str(o["publicKey"]))
            if (!Codec.isHex64(id) || Codec.sha256Hex(der) != id) throw Fail("parse")
            if (der.size != 91 || !der.copyOfRange(0, P256_SPKI_PREFIX.size).contentEquals(P256_SPKI_PREFIX)) throw Fail("parse")
            if (!p256KeyValid(der)) throw Fail("parse")
            keys[id] = der
        }
        val roles = fields(r["roles"], setOf("root", "content", "deployment"))
        fun role(name: String, extra: Set<String> = emptySet()): Pair<Role, Map<String, Any?>> {
            val o = fields(roles[name], setOf("keyids", "threshold") + extra)
            val ids = list(o["keyids"]).map { str(it) }
            if (ids.isEmpty() || ids.toSet().size != ids.size || ids.any { it !in keys }) throw Fail("parse")
            val t = long(o["threshold"])
            if (t < 1 || t > ids.size) throw Fail("parse")
            return Role(ids, t.toInt()) to o
        }
        val rootRole = role("root").first
        val contentRole = role("content").first
        val (deploymentRole, d) = role("deployment", setOf("channels"))
        if (rootRole.keyIds.any { it in contentRole.keyIds || it in deploymentRole.keyIds }) throw Fail("parse")
        val channels = list(d["channels"]).map { str(it) }
        if (channels.isEmpty() || channels.size > 32 || channels.toSet().size != channels.size) throw Fail("parse")
        if (channels.any { !CHANNEL.matches(it) }) throw Fail("parse")
        return Root(version, appId, expires, keys, rootRole, contentRole, deploymentRole, channels)
    }

    /** Root N+1 against trusted root N, or a first root (trusted == null) against its own keys. */
    fun verifyRoot(trusted: Root?, env: Envelope, now: Long): Root {
        if (env.payloadType != ROOT_TYPE) throw Fail("payload_type")
        if (trusted != null) threshold(env, trusted, trusted.root)
        val next = parseRoot(env.payload)
        if (trusted == null && next.version != 1L) throw Fail("version")
        if (trusted != null && next.appId != trusted.appId) throw Fail("app")
        if (trusted != null && next.version != trusted.version + 1) throw Fail("version")
        threshold(env, next, next.root)
        if (now >= next.expires) throw Fail("expired")
        return next
    }

    /**
     * The root embedded in the store binary: the binary's signature vouches for it, so its version may be above 1.
     * It must still be signed by a threshold of its own root keys and name the embedded app. Expiry is checked
     * when it is used, like any root.
     */
    fun embeddedRoot(env: Envelope, appId: String): Root {
        if (env.payloadType != ROOT_TYPE) throw Fail("payload_type")
        val root = parseRoot(env.payload)
        if (root.appId != appId) throw Fail("app")
        threshold(env, root, root.root)
        return root
    }

    // ---- paths ----

    /** Relative, '/'-separated, NFC, at most 512 bytes, no empty/./.. segment, backslash or control character. */
    fun checkPath(p: String) {
        if (p.isEmpty() || Codec.utf8Length(p) > MAX_PATH_BYTES || !isNfc(p) || '\\' in p) throw Fail("path")
        if (p.any { it < ' ' || it == '\u007f' }) throw Fail("path")
        if (p.split('/').any { it.isEmpty() || it == "." || it == ".." }) throw Fail("path")
    }

    fun compareBytes(a: String, b: String): Int {
        val x = a.encodeToByteArray()
        val y = b.encodeToByteArray()
        for (k in 0 until minOf(x.size, y.size)) {
            val d = (x[k].toInt() and 0xff) - (y[k].toInt() and 0xff)
            if (d != 0) return d
        }
        return x.size - y.size
    }

    // ---- rollout bucket ----

    /** uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000. */
    fun bucket(appId: String, channel: String, seed: String, installationId: String): Int {
        var buf = ByteArray(0)
        for (p in listOf(appId, channel, seed, installationId)) {
            val b = p.encodeToByteArray()
            buf += byteArrayOf((b.size ushr 24).toByte(), (b.size ushr 16).toByte(), (b.size ushr 8).toByte(), b.size.toByte()) + b
        }
        val d = sha256(buf)
        var first = 0UL
        for (k in 0 until 8) first = (first shl 8) or (d[k].toULong() and 0xffUL)
        return (first % 10000UL).toInt()
    }

    // ---- typed access to parsed JSON; a wrong type is a parse failure, and null counts as absent ----

    /** An object with only allowed keys and every `required` one present and not null (default: every allowed key). */
    fun fields(v: Any?, allowed: Set<String>, required: Set<String> = allowed): Map<String, Any?> {
        val o = obj(v)
        if (o.keys.any { it !in allowed } || required.any { o[it] == null }) throw Fail("parse")
        return o
    }

    @Suppress("UNCHECKED_CAST")
    fun obj(v: Any?): Map<String, Any?> = v as? Map<String, Any?> ?: throw Fail("parse")

    @Suppress("UNCHECKED_CAST")
    fun list(v: Any?): List<Any?> = v as? List<Any?> ?: throw Fail("parse")

    fun str(v: Any?): String = v as? String ?: throw Fail("parse")

    /** A JSON integer literal (no fraction or exponent) in the int64 range. */
    fun long(v: Any?): Long {
        val raw = (v as? JsonNumber)?.raw ?: throw Fail("parse")
        if ('.' in raw || 'e' in raw || 'E' in raw) throw Fail("parse")
        return raw.toLongOrNull() ?: throw Fail("parse")
    }

    fun bool(v: Any?): Boolean = v as? Boolean ?: throw Fail("parse")
}
