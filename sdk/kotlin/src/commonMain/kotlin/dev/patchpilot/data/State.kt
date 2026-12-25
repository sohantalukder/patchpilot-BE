package dev.patchpilot.data

/** The active signed revision: its manifest payload and where its resources are. */
internal class Active(
    val target: String,
    val generation: Long,
    val contentDigest: String,
    /** The data manifest payload exactly as signed, re-parsed on load. */
    val payload: ByteArray,
) {
    val manifest: DataManifest = Data.parseManifest(payload)

    fun toJson(): Map<String, Any?> = linkedMapOf(
        "target" to target,
        "generation" to generation,
        "contentDigest" to contentDigest,
        "payload" to Codec.base64Encode(payload),
    )

    companion object {
        fun fromJson(v: Any?): Active {
            val o = Protocol.fields(v, setOf("target", "generation", "contentDigest", "payload"))
            val payload = Codec.base64(Protocol.str(o["payload"]))
            val digest = Protocol.str(o["contentDigest"])
            if (Codec.sha256Hex(payload) != digest) throw Fail("parse")
            return Active(Protocol.str(o["target"]), Protocol.long(o["generation"]), digest, payload)
        }
    }
}

/**
 * Everything the SDK remembers for one installation. Immutable; the engine writes each new copy atomically.
 * Generations are kept per data target. A new embedded file (a new store build) starts a fresh state that keeps
 * only the installation ID, as the Swift SDK does.
 */
internal class State(
    /** SHA-256 of the embedded file this state belongs to. */
    val embedded: String,
    val installationId: String,
    /** Roots newer than the embedded one, oldest first; re-verified from the embedded root on every load. */
    val roots: List<Protocol.Envelope>,
    val generations: Map<String, Long>,
    val active: Active?,
    val lastError: String?,
    val lastCheck: Long?,
) {
    fun copy(
        roots: List<Protocol.Envelope> = this.roots,
        generations: Map<String, Long> = this.generations,
        active: Active? = this.active,
        lastError: String? = this.lastError,
        lastCheck: Long? = this.lastCheck,
    ) = State(embedded, installationId, roots, generations, active, lastError, lastCheck)

    fun toJson(): ByteArray = JsonOut.write(
        linkedMapOf(
            "schema" to 1L,
            "embedded" to embedded,
            "installationId" to installationId,
            "roots" to roots.map { it.toJson() },
            "generations" to generations,
            "active" to active?.toJson(),
            "lastError" to lastError,
            "lastCheck" to lastCheck,
        ),
    ).encodeToByteArray()

    companion object {
        val INSTALLATION = Regex("[A-Za-z0-9_-]{8,128}")

        fun fresh(embedded: String, installationId: String) = State(embedded, installationId, emptyList(), emptyMap(), null, null, null)

        fun parse(bytes: ByteArray): State {
            val o = Protocol.fields(
                Json.parse(bytes),
                setOf("schema", "embedded", "installationId", "roots", "generations", "active", "lastError", "lastCheck"),
                setOf("schema", "embedded", "installationId", "roots", "generations"),
            )
            if (Protocol.long(o["schema"]) != 1L) throw Fail("parse")
            val installationId = Protocol.str(o["installationId"])
            if (!INSTALLATION.matches(installationId)) throw Fail("parse")
            return State(
                Protocol.str(o["embedded"]),
                installationId,
                Protocol.list(o["roots"]).map { Protocol.envelope(it) },
                Protocol.obj(o["generations"]).mapValues { Protocol.long(it.value) },
                // A damaged active revision is dropped on its own, keeping the generations that stop replays.
                o["active"]?.let { runCatching { Active.fromJson(it) }.getOrNull() },
                o["lastError"]?.let { Protocol.str(it) },
                o["lastCheck"]?.let { Protocol.long(it) },
            )
        }
    }
}
