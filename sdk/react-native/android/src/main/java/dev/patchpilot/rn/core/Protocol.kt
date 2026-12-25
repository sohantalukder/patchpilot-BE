package dev.patchpilot.rn.core

import java.nio.ByteBuffer
import java.security.KeyFactory
import java.security.PublicKey
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.text.Normalizer

/**
 * Update protocol v1 (docs/spec/update-protocol-v1.md) on java.security.
 *
 * Every check runs in the spec's order, and failures carry the spec's failure classes, so the
 * shared test vectors can compare this implementation with the Go one.
 */
object Protocol {
    const val ROOT_TYPE = "application/vnd.patchpilot.root.v1+json"
    const val CONTENT_TYPE = "application/vnd.patchpilot.content.v1+json"
    const val DEPLOYMENT_TYPE = "application/vnd.patchpilot.deployment.v1+json"
    const val FORMAT = "rn-hermes-bundle-v1"
    const val MAX_ROOT_BYTES = 64 * 1024
    const val MAX_CONTENT_BYTES = 1024 * 1024
    const val MAX_DEPLOYMENT_BYTES = 16 * 1024
    const val MAX_ARTIFACT_BYTES = 64L * 1024 * 1024
    private const val MAX_ARTIFACTS = 2000
    private const val MAX_KEYS = 32
    private const val MAX_PATH_BYTES = 512
    private const val CLOCK_SKEW_SECONDS = 300L
    private const val MAX_DEPLOYMENT_WINDOW_SECONDS = 366L * 86400
    private val CHANNEL = Regex("^[a-z0-9][a-z0-9-]{0,38}$")
    private val SEED = Regex("^[A-Za-z0-9_-]{16,128}$")

    // ---- envelopes ----

    class Envelope(val payloadType: String, val payload: ByteArray, val signatures: List<Pair<String, String>>) {
        /** The envelope as the server sent it, for persisting trusted roots exactly. */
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
        val o = fields(v, setOf("payloadType", "payload", "signatures"), setOf("payloadType", "payload", "signatures"))
        val sigs = list(o["signatures"])
        if (sigs.isEmpty() || sigs.size > 4) throw Fail("parse")
        val pairs = sigs.map {
            val s = fields(it, setOf("keyid", "sig"), setOf("keyid", "sig"))
            val id = str(s["keyid"])
            val sig = str(s["sig"])
            if (!Codec.isHex64(id) || sig.isEmpty() || sig.length > 128) throw Fail("parse")
            id to sig
        }
        val type = str(o["payloadType"])
        if (type.length > 100) throw Fail("parse")
        return Envelope(type, Codec.base64(str(o["payload"])), pairs)
    }

    fun pae(type: String, body: ByteArray): ByteArray {
        val t = type.toByteArray(Charsets.UTF_8)
        return "DSSEv1 ${t.size} $type ${body.size} ".toByteArray(Charsets.UTF_8) + body
    }

    /** A threshold of role's keys signed env; every signature by a listed key must verify. */
    private fun threshold(env: Envelope, root: Root, role: Role) {
        val msg = pae(env.payloadType, env.payload)
        val ok = HashSet<String>()
        for ((id, sig) in env.signatures) {
            if (id !in role.keyIds) continue
            val good = try {
                val v = Signature.getInstance("SHA256withECDSA")
                v.initVerify(root.keys.getValue(id))
                v.update(msg)
                v.verify(Codec.base64(sig))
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
        val keys: Map<String, PublicKey>,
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
        val keys = LinkedHashMap<String, PublicKey>()
        for ((id, k) in rawKeys) {
            val o = fields(k, setOf("alg", "publicKey"))
            if (str(o["alg"]) != "ecdsa-p256-sha256") throw Fail("parse")
            val der = Codec.base64(str(o["publicKey"]))
            if (!Codec.isHex64(id) || Codec.hex(Codec.sha256(der)) != id) throw Fail("parse")
            keys[id] = p256(der)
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

    private fun p256(der: ByteArray): PublicKey {
        val key = try { KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(der)) } catch (e: Exception) { throw Fail("parse") }
        val params = (key as? java.security.interfaces.ECPublicKey)?.params ?: throw Fail("parse")
        if (params.curve.field.fieldSize != 256 || params.order.bitLength() != 256) throw Fail("parse")
        return key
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

    // ---- content ----

    class Artifact(val path: String, val sha256: String, val sizeBytes: Long)

    class Manifest(
        val appId: String,
        val platform: String,
        val runtimeId: String,
        val updateId: String,
        val entry: String,
        val dataFrom: Long,
        val dataTo: Long,
        val artifacts: List<Artifact>,
    )

    fun parseManifest(payload: ByteArray): Manifest {
        val m = fields(
            Json.parse(payload),
            setOf("manifestVersion", "appId", "platform", "runtimeId", "updateId", "format", "entry", "dataSchema", "artifacts", "createdAt"),
        )
        if (long(m["manifestVersion"]) != 1L) throw Fail("parse")
        val appId = str(m["appId"]); val runtimeId = str(m["runtimeId"]); val updateId = str(m["updateId"])
        if (!Codec.isUuid(appId) || !Codec.isUuid(runtimeId) || !Codec.isUuid(updateId)) throw Fail("parse")
        val platform = str(m["platform"])
        if (platform != "android" && platform != "ios") throw Fail("parse")
        if (str(m["format"]) != FORMAT) throw Fail("parse")
        val ds = fields(m["dataSchema"], setOf("from", "to"))
        val from = long(ds["from"]); val to = long(ds["to"])
        if (from < 0 || from > to || to > 1_000_000) throw Fail("parse")
        val raw = list(m["artifacts"])
        if (raw.isEmpty() || raw.size > MAX_ARTIFACTS) throw Fail("parse")
        Codec.time(str(m["createdAt"]))
        val entry = str(m["entry"])
        val folded = HashSet<String>()
        var prev = ByteArray(0)
        val artifacts = raw.mapIndexed { n, it ->
            val a = fields(it, setOf("path", "sha256", "sizeBytes"))
            val path = str(a["path"])
            checkPath(path)
            val bytes = path.toByteArray(Charsets.UTF_8)
            if (n > 0 && compareBytes(prev, bytes) >= 0) throw Fail("parse")
            prev = bytes
            if (!folded.add(path.lowercase(java.util.Locale.ROOT))) throw Fail("path")
            val sha = str(a["sha256"]); val size = long(a["sizeBytes"])
            if (!Codec.isHex64(sha) || size < 1 || size > MAX_ARTIFACT_BYTES) throw Fail("parse")
            Artifact(path, sha, size)
        }
        if (artifacts.none { it.path == entry }) throw Fail("parse")
        return Manifest(appId, platform, runtimeId, updateId, entry, from, to, artifacts)
    }

    /** Relative, '/'-separated, NFC, at most 512 bytes, no empty/./.. segment, backslash or control character. */
    fun checkPath(p: String) {
        val bytes = p.toByteArray(Charsets.UTF_8)
        if (p.isEmpty() || bytes.size > MAX_PATH_BYTES || !Normalizer.isNormalized(p, Normalizer.Form.NFC) || '\\' in p) throw Fail("path")
        if (p.any { it < ' ' || it == '\u007f' }) throw Fail("path")
        if (p.split('/').any { it.isEmpty() || it == "." || it == ".." }) throw Fail("path")
    }

    private fun compareBytes(a: ByteArray, b: ByteArray): Int {
        for (k in 0 until minOf(a.size, b.size)) {
            val d = (a[k].toInt() and 0xff) - (b[k].toInt() and 0xff)
            if (d != 0) return d
        }
        return a.size - b.size
    }

    fun verifyContent(root: Root, env: Envelope, now: Long): Manifest {
        if (env.payloadType != CONTENT_TYPE) throw Fail("payload_type")
        if (now >= root.expires) throw Fail("expired")
        threshold(env, root, root.content)
        val m = parseManifest(env.payload)
        if (m.appId != root.appId) throw Fail("app")
        return m
    }

    fun checkTarget(m: Manifest, appId: String, platform: String, runtimeId: String) {
        if (m.appId != appId || m.platform != platform || m.runtimeId != runtimeId) throw Fail("target")
    }

    fun checkBytes(a: Artifact, data: ByteArray) {
        if (data.size.toLong() != a.sizeBytes || Codec.hex(Codec.sha256(data)) != a.sha256) throw Fail("digest")
    }

    // ---- deployments ----

    class Deployment(
        val deploymentId: String,
        val appId: String,
        val platform: String,
        val runtimeId: String,
        val channel: String,
        val generation: Long,
        val withdraw: Boolean,
        val updateId: String,
        val contentDigest: String,
        val rolloutBasisPoints: Int,
        val rolloutSeed: String,
        val notBefore: Long,
        val expires: Long,
    )

    fun parseDeployment(payload: ByteArray): Deployment {
        val d = fields(
            Json.parse(payload),
            setOf(
                "deploymentVersion", "deploymentId", "appId", "platform", "runtimeId", "channel", "generation", "action", "updateId",
                "contentDigest", "rolloutBasisPoints", "rolloutSeed", "notBefore", "expiresAt", "policyVersion", "approvalDigest",
            ),
        )
        if (long(d["deploymentVersion"]) != 1L) throw Fail("parse")
        val ids = listOf("deploymentId", "appId", "runtimeId", "updateId").map { str(d[it]) }
        if (ids.any { !Codec.isUuid(it) }) throw Fail("parse")
        val platform = str(d["platform"])
        if (platform != "android" && platform != "ios") throw Fail("parse")
        val channel = str(d["channel"])
        if (!CHANNEL.matches(channel)) throw Fail("parse")
        val generation = long(d["generation"])
        if (generation < 1 || generation >= Long.MAX_VALUE) throw Fail("parse")
        val action = str(d["action"])
        if (action != "activate" && action != "withdraw") throw Fail("parse")
        val bp = long(d["rolloutBasisPoints"])
        if (action == "activate" && (bp < 1 || bp > 10000)) throw Fail("parse")
        if (action == "withdraw" && bp != 10000L) throw Fail("parse")
        val contentDigest = str(d["contentDigest"])
        if (!Codec.isHex64(contentDigest) || !Codec.isHex64(str(d["approvalDigest"]))) throw Fail("parse")
        val seed = str(d["rolloutSeed"])
        if (!SEED.matches(seed)) throw Fail("parse")
        if (long(d["policyVersion"]) < 1) throw Fail("parse")
        val nb = Codec.time(str(d["notBefore"])); val exp = Codec.time(str(d["expiresAt"]))
        if (nb >= exp || exp - nb > MAX_DEPLOYMENT_WINDOW_SECONDS) throw Fail("parse")
        return Deployment(ids[0], ids[1], platform, ids[2], channel, generation, action == "withdraw", ids[3], contentDigest, bp.toInt(), seed, nb, exp)
    }

    fun verifyDeployment(root: Root, env: Envelope, now: Long): Deployment {
        if (env.payloadType != DEPLOYMENT_TYPE) throw Fail("payload_type")
        if (now >= root.expires) throw Fail("expired")
        threshold(env, root, root.deployment)
        val d = parseDeployment(env.payload)
        if (d.appId != root.appId) throw Fail("app")
        if (d.channel !in root.channels) throw Fail("scope")
        if (now + CLOCK_SKEW_SECONDS < d.notBefore) throw Fail("expired")
        if (now >= d.expires) throw Fail("expired")
        return d
    }

    /** What a device checks after verifyDeployment: its own target, a newer generation, and the content named. */
    fun checkDevice(d: Deployment, appId: String, platform: String, runtimeId: String, channel: String, stored: Long, contentPayload: ByteArray?) {
        if (d.appId != appId || d.platform != platform || d.runtimeId != runtimeId || d.channel != channel) throw Fail("target")
        if (d.generation <= stored) throw Fail("generation")
        if (contentPayload != null && Codec.hex(Codec.sha256(contentPayload)) != d.contentDigest) throw Fail("digest")
    }

    /** uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000. */
    fun bucket(appId: String, channel: String, seed: String, installationId: String): Int {
        val md = java.security.MessageDigest.getInstance("SHA-256")
        for (p in listOf(appId, channel, seed, installationId)) {
            val b = p.toByteArray(Charsets.UTF_8)
            md.update(ByteBuffer.allocate(4).putInt(b.size).array())
            md.update(b)
        }
        val first = ByteBuffer.wrap(md.digest(), 0, 8).long
        return (first.toULong() % 10000u).toInt()
    }

    // ---- typed access to parsed JSON; a wrong type is a parse failure ----

    /** An object with exactly the allowed keys, all of `required` present (default: every allowed key). */
    fun fields(v: Any?, allowed: Set<String>, required: Set<String> = allowed): Map<String, Any?> {
        val o = obj(v)
        if (o.keys.any { it !in allowed } || required.any { it !in o }) throw Fail("parse")
        return o
    }

    @Suppress("UNCHECKED_CAST")
    fun obj(v: Any?): Map<String, Any?> = v as? Map<String, Any?> ?: throw Fail("parse")

    @Suppress("UNCHECKED_CAST")
    fun list(v: Any?): List<Any?> = v as? List<Any?> ?: throw Fail("parse")

    fun str(v: Any?): String = v as? String ?: throw Fail("parse")

    fun long(v: Any?): Long = v as? Long ?: throw Fail("parse")
}
