package dev.patchpilot.data

/** A data schema and its major version; a build takes only data for its own (data protocol v1). */
public data class SchemaRef(val name: String, val major: Long) {
    internal fun valid() = Protocol.CHANNEL.matches(name) && major in 1..Data.MAX_SCHEMA_MAJOR

    internal companion object {
        fun parse(v: Any?): SchemaRef {
            val o = Protocol.fields(v, setOf("name", "major"))
            return SchemaRef(Protocol.str(o["name"]), Protocol.long(o["major"]))
        }
    }
}

internal class Resource(val path: String, val sha256: String, val sizeBytes: Long, val contentType: String)

internal class DataManifest(
    val appId: String,
    val platform: String,
    val revisionId: String,
    val schema: SchemaRef,
    val config: Map<String, ConfigValue>,
    val flags: List<Flag>,
    val resources: List<Resource>,
)

internal class DataDeployment(
    val appId: String,
    val platform: String,
    val schema: SchemaRef,
    val channel: String,
    val generation: Long,
    val withdraw: Boolean,
    val revisionId: String,
    val contentDigest: String,
    val rolloutBasisPoints: Int,
    val rolloutSeed: String,
    val notBefore: Long,
    val expires: Long,
)

/**
 * Data protocol v1 (docs/spec/data-protocol-v1.md): the data manifest and the data deployment step. Mirrors
 * internal/signing data.go, dataflags.go, datavalue.go and datadeploy.go, check for check and in the same order.
 */
internal object Data {
    const val DATA_TYPE = "application/vnd.patchpilot.data.v1+json"
    const val DATADEPLOY_TYPE = "application/vnd.patchpilot.datadeploy.v1+json"
    const val MAX_DATA_BYTES = 1024 * 1024
    const val MAX_DATADEPLOY_BYTES = 16 * 1024
    const val MAX_SCHEMA_MAJOR = 1_000_000L
    const val MAX_RESOURCE_BYTES = 10L * 1024 * 1024
    const val MAX_RESOURCES_TOTAL = 50L * 1024 * 1024
    private const val MAX_CONFIG_KEYS = 500
    private const val MAX_FLAGS = 200
    private const val MAX_RESOURCES = 200
    private const val MAX_VARIANTS = 20
    private const val MAX_RULES = 20
    private const val MAX_CONDITIONS = 10
    private const val MAX_IN_VALUES = 50
    private const val MAX_ATTRIBUTE_VALUE = 256
    private const val CLOCK_SKEW_SECONDS = 300L
    private const val MAX_WINDOW_SECONDS = 366L * 86400

    val KEY = Regex("[a-z][a-zA-Z0-9_.]{0,63}")
    private val VARIANT = Regex("[a-z][a-zA-Z0-9_-]{0,31}")
    private val ATTRIBUTE = Regex("[a-z][a-zA-Z0-9_]{0,31}")
    val APP_VERSION = Regex("(0|[1-9][0-9]{0,8})(\\.(0|[1-9][0-9]{0,8})){0,2}")
    private val CONTENT_TYPES = setOf("application/json", "text/plain", "image/png", "image/jpeg", "image/webp", "image/svg+xml")
    private val EXECUTABLE = setOf(".js", ".mjs", ".so", ".dex", ".dylib", ".wasm", ".jar", ".apk", ".ipa", ".class", ".bin", ".exe", ".sh")

    // ---- data manifest ----

    fun parseManifest(payload: ByteArray): DataManifest {
        val m = Protocol.fields(
            Json.parse(payload),
            setOf("dataVersion", "appId", "platform", "revisionId", "schema", "config", "flags", "resources", "createdAt"),
        )
        if (Protocol.long(m["dataVersion"]) != 1L) throw Fail("parse")
        val appId = Protocol.str(m["appId"])
        val revisionId = Protocol.str(m["revisionId"])
        if (!Codec.isUuid(appId) || !Codec.isUuid(revisionId)) throw Fail("parse")
        val platform = Protocol.str(m["platform"])
        if (platform != "android" && platform != "ios") throw Fail("parse")
        val schema = SchemaRef.parse(m["schema"])
        if (!schema.valid()) throw Fail("parse")
        val config = config(m["config"])
        val rawFlags = Protocol.list(m["flags"])
        val rawResources = Protocol.list(m["resources"])
        if (rawFlags.size > MAX_FLAGS || rawResources.size > MAX_RESOURCES) throw Fail("parse")
        Codec.time(Protocol.str(m["createdAt"]))
        val flags = rawFlags.map { flag(it) }
        for (n in 1 until flags.size) if (Protocol.compareBytes(flags[n - 1].key, flags[n].key) >= 0) throw Fail("parse")
        // Every resource is decoded before any is checked, so a malformed one fails as "parse" before a bad path.
        val resources = rawResources.map {
            val r = Protocol.fields(it, setOf("path", "sha256", "sizeBytes", "contentType"))
            Resource(Protocol.str(r["path"]), Protocol.str(r["sha256"]), Protocol.long(r["sizeBytes"]), Protocol.str(r["contentType"]))
        }
        checkResources(resources)
        return DataManifest(appId, platform, revisionId, schema, config, flags, resources)
    }

    /** A config object: key to typed value, at most 500 keys. Shared by the manifest and the embedded defaults. */
    fun config(v: Any?): Map<String, ConfigValue> {
        val raw = Protocol.obj(v)
        if (raw.size > MAX_CONFIG_KEYS) throw Fail("parse")
        val out = LinkedHashMap<String, ConfigValue>()
        for ((k, x) in raw) {
            if (!KEY.matches(k)) throw Fail("parse")
            out[k] = Values.parse(x)
        }
        return out
    }

    private fun checkResources(rs: List<Resource>) {
        val folded = HashSet<String>()
        var total = 0L
        rs.forEachIndexed { n, r ->
            Protocol.checkPath(r.path)
            if (n > 0 && Protocol.compareBytes(rs[n - 1].path, r.path) >= 0) throw Fail("parse")
            if (!folded.add(r.path.lowercase())) throw Fail("path")
            val last = r.path.substringAfterLast('/')
            val dot = last.lastIndexOf('.')
            if (dot >= 0 && last.substring(dot).lowercase() in EXECUTABLE) throw Fail("path")
            if (r.contentType !in CONTENT_TYPES) throw Fail("parse")
            if (!Codec.isHex64(r.sha256) || r.sizeBytes < 1 || r.sizeBytes > MAX_RESOURCE_BYTES) throw Fail("parse")
            total += r.sizeBytes
            if (total > MAX_RESOURCES_TOTAL) throw Fail("parse")
        }
    }

    // ---- flags ----

    private fun flag(v: Any?): Flag {
        val o = Protocol.fields(v, setOf("key", "variants", "default", "seed", "rules"))
        val key = Protocol.str(o["key"])
        val rawVariants = Protocol.obj(o["variants"])
        val variants = LinkedHashMap<String, ConfigValue>()
        for ((name, x) in rawVariants) variants[name] = Values.parse(x)
        val default = Protocol.str(o["default"])
        val seed = Protocol.str(o["seed"])
        val rules = Protocol.list(o["rules"]).map { rule(it) }
        if (!KEY.matches(key)) throw Fail("parse")
        if (variants.isEmpty() || variants.size > MAX_VARIANTS) throw Fail("parse")
        val type = variants[default]?.type ?: throw Fail("parse")
        if (!Protocol.SEED.matches(seed) || rules.size > MAX_RULES) throw Fail("parse")
        for ((name, x) in variants) if (!VARIANT.matches(name) || x.type != type) throw Fail("parse")
        for (r in rules) {
            if (r.conditions.size > MAX_CONDITIONS) throw Fail("parse")
            r.conditions.forEach { checkCondition(it) }
            if ((r.split == null) == (r.variant == null)) throw Fail("parse")
            if (r.variant != null) {
                if (r.variant !in variants) throw Fail("parse")
                continue
            }
            val split = r.split!!
            if (split.isEmpty() || split.size > MAX_VARIANTS) throw Fail("parse")
            if (split.any { it.variant !in variants || it.basisPoints !in 1..10000 }) throw Fail("parse")
            if (split.map { it.variant }.toSet().size != split.size || split.sumOf { it.basisPoints } != 10000L) throw Fail("parse")
        }
        return Flag(key, variants, default, seed, rules)
    }

    private fun rule(v: Any?): Rule {
        val o = Protocol.fields(v, setOf("conditions", "split", "variant"), setOf("conditions"))
        val conditions = Protocol.list(o["conditions"]).map {
            val c = Protocol.fields(it, setOf("field", "name", "op", "value", "values"), setOf("field", "op"))
            Condition(
                Protocol.str(c["field"]), c["name"]?.let { n -> Protocol.str(n) }, Protocol.str(c["op"]),
                c["value"]?.let { x -> Protocol.str(x) }, c["values"]?.let { x -> Protocol.list(x).map { s -> Protocol.str(s) } },
            )
        }
        val split = o["split"]?.let { s ->
            Protocol.list(s).map {
                val e = Protocol.fields(it, setOf("variant", "basisPoints"))
                Split(Protocol.str(e["variant"]), Protocol.long(e["basisPoints"]))
            }
        }
        return Rule(conditions, o["variant"]?.let { Protocol.str(it) }, split)
    }

    private fun checkCondition(c: Condition) {
        val valid: (String) -> Boolean = when (c.field) {
            "platform" -> { s -> s == "android" || s == "ios" }
            "channel" -> { s -> Protocol.CHANNEL.matches(s) }
            "appVersion" -> { s -> APP_VERSION.matches(s) }
            "attribute" -> { s -> Codec.utf8Length(s) <= MAX_ATTRIBUTE_VALUE }
            else -> throw Fail("parse")
        }
        val ops = if (c.field == "appVersion") setOf("gte", "lt") else setOf("eq", "in")
        if ((c.field == "attribute") != (c.name != null)) throw Fail("parse")
        if (c.name != null && !ATTRIBUTE.matches(c.name)) throw Fail("parse")
        if (c.op !in ops) throw Fail("parse")
        if (c.op == "in") {
            val values = c.values ?: throw Fail("parse")
            if (c.value != null || values.isEmpty() || values.size > MAX_IN_VALUES || values.toSet().size != values.size) throw Fail("parse")
            if (values.any { !valid(it) }) throw Fail("parse")
        } else if (c.value == null || c.values != null || !valid(c.value)) {
            throw Fail("parse")
        }
    }

    /** Against the current root, in the spec's order: type, root expiry, content-key threshold, parse, app. */
    fun verifyData(root: Protocol.Root, env: Protocol.Envelope, now: Long): DataManifest {
        if (env.payloadType != DATA_TYPE) throw Fail("payload_type")
        if (now >= root.expires) throw Fail("expired")
        Protocol.threshold(env, root, root.content)
        val m = parseManifest(env.payload)
        if (m.appId != root.appId) throw Fail("app")
        return m
    }

    fun checkTarget(m: DataManifest, appId: String, platform: String, schema: SchemaRef) {
        if (m.appId != appId || m.platform != platform || m.schema != schema) throw Fail("target")
    }

    fun checkBytes(r: Resource, data: ByteArray) {
        if (data.size.toLong() != r.sizeBytes || Codec.sha256Hex(data) != r.sha256) throw Fail("digest")
    }

    // ---- data deployment step ----

    fun parseDeployment(payload: ByteArray): DataDeployment {
        val d = Protocol.fields(
            Json.parse(payload),
            setOf(
                "deploymentVersion", "deploymentId", "appId", "platform", "schema", "channel", "generation", "action", "revisionId",
                "contentDigest", "rolloutBasisPoints", "rolloutSeed", "notBefore", "expiresAt", "policyVersion", "approvalDigest",
            ),
        )
        val version = Protocol.long(d["deploymentVersion"])
        val ids = listOf("deploymentId", "appId", "revisionId").map { Protocol.str(d[it]) }
        val platform = Protocol.str(d["platform"])
        val schema = SchemaRef.parse(d["schema"])
        val channel = Protocol.str(d["channel"])
        val generation = Protocol.long(d["generation"])
        val action = Protocol.str(d["action"])
        val bp = Protocol.long(d["rolloutBasisPoints"])
        val contentDigest = Protocol.str(d["contentDigest"])
        val approvalDigest = Protocol.str(d["approvalDigest"])
        val seed = Protocol.str(d["rolloutSeed"])
        val policy = Protocol.long(d["policyVersion"])
        val notBefore = Protocol.str(d["notBefore"])
        val expiresAt = Protocol.str(d["expiresAt"])
        if (version != 1L || ids.any { !Codec.isUuid(it) }) throw Fail("parse")
        if (platform != "android" && platform != "ios") throw Fail("parse")
        if (!schema.valid() || !Protocol.CHANNEL.matches(channel)) throw Fail("parse")
        if (generation < 1 || generation == Long.MAX_VALUE) throw Fail("parse")
        if (action != "activate" && action != "withdraw") throw Fail("parse")
        if (action == "activate" && bp !in 1..10000) throw Fail("parse")
        if (action == "withdraw" && bp != 10000L) throw Fail("parse")
        if (!Codec.isHex64(contentDigest) || !Codec.isHex64(approvalDigest)) throw Fail("parse")
        if (!Protocol.SEED.matches(seed) || policy < 1) throw Fail("parse")
        val nb = Codec.time(notBefore)
        val exp = Codec.time(expiresAt)
        if (nb >= exp || exp - nb > MAX_WINDOW_SECONDS) throw Fail("parse")
        return DataDeployment(ids[1], platform, schema, channel, generation, action == "withdraw", ids[2], contentDigest, bp.toInt(), seed, nb, exp)
    }

    /** Against the current root, in the spec's order: type, root expiry, deployment-key threshold, parse, app, scope, window. */
    fun verifyDeployment(root: Protocol.Root, env: Protocol.Envelope, now: Long): DataDeployment {
        if (env.payloadType != DATADEPLOY_TYPE) throw Fail("payload_type")
        if (now >= root.expires) throw Fail("expired")
        Protocol.threshold(env, root, root.deployment)
        val d = parseDeployment(env.payload)
        if (d.appId != root.appId) throw Fail("app")
        if (d.channel !in root.channels) throw Fail("scope")
        if (now + CLOCK_SKEW_SECONDS < d.notBefore) throw Fail("expired")
        if (now >= d.expires) throw Fail("expired")
        return d
    }

    /** What a device checks after verifyDeployment: its own target, a newer generation, and the manifest named. */
    fun checkDevice(d: DataDeployment, appId: String, platform: String, schema: SchemaRef, channel: String, stored: Long, dataPayload: ByteArray?) {
        if (d.appId != appId || d.platform != platform || d.schema != schema || d.channel != channel) throw Fail("target")
        if (d.generation <= stored) throw Fail("generation")
        if (dataPayload != null && Codec.sha256Hex(dataPayload) != d.contentDigest) throw Fail("digest")
    }
}
