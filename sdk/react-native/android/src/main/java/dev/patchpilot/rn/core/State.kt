package dev.patchpilot.rn.core

/** An update on disk: its signed identity and the files its manifest lists. */
class Installed(
    val updateId: String,
    val generation: Long,
    val contentDigest: String,
    val entry: String,
    val artifacts: List<Protocol.Artifact>,
    /** Starts of this update that haven't been confirmed healthy yet. Only meaningful for the candidate. */
    val attempts: Int = 0,
) {
    fun withAttempts(n: Int) = Installed(updateId, generation, contentDigest, entry, artifacts, n)

    fun toJson(): Map<String, Any?> = linkedMapOf(
        "updateId" to updateId,
        "generation" to generation,
        "contentDigest" to contentDigest,
        "entry" to entry,
        "artifacts" to artifacts.map { linkedMapOf("path" to it.path, "sha256" to it.sha256, "sizeBytes" to it.sizeBytes) },
        "attempts" to attempts.toLong(),
    )

    companion object {
        fun fromJson(v: Any?): Installed {
            val o = Protocol.fields(v, setOf("updateId", "generation", "contentDigest", "entry", "artifacts", "attempts"))
            val artifacts = Protocol.list(o["artifacts"]).map {
                val a = Protocol.fields(it, setOf("path", "sha256", "sizeBytes"))
                val path = Protocol.str(a["path"])
                Protocol.checkPath(path)
                Protocol.Artifact(path, Protocol.str(a["sha256"]), Protocol.long(a["sizeBytes"]))
            }
            val entry = Protocol.str(o["entry"])
            if (artifacts.none { it.path == entry }) throw Fail("parse")
            // The update ID names a directory, so a tampered state file must not be able to point elsewhere.
            if (!Codec.isUuid(Protocol.str(o["updateId"]))) throw Fail("parse")
            return Installed(
                Protocol.str(o["updateId"]), Protocol.long(o["generation"]), Protocol.str(o["contentDigest"]), entry, artifacts,
                Protocol.long(o["attempts"]).toInt(),
            )
        }
    }
}

/**
 * Everything the SDK remembers for one installation (ADR-0016 §5). Immutable; the engine writes a new copy atomically.
 * `binary` ties the state to one store build: when it differs, downloaded updates are dropped.
 */
class State(
    val binary: String,
    val installationId: String,
    val generation: Long,
    /** Roots newer than the embedded one, oldest first; re-verified from the embedded root on every load. */
    val roots: List<Protocol.Envelope>,
    val current: Installed?,
    val candidate: Installed?,
    val quarantined: List<String>,
    val lastError: String?,
    val lastCheck: Long?,
) {
    fun copy(
        generation: Long = this.generation,
        roots: List<Protocol.Envelope> = this.roots,
        current: Installed? = this.current,
        candidate: Installed? = this.candidate,
        quarantined: List<String> = this.quarantined,
        lastError: String? = this.lastError,
        lastCheck: Long? = this.lastCheck,
    ) = State(binary, installationId, generation, roots, current, candidate, quarantined, lastError, lastCheck)

    /** Adds updateId to the quarantine, keeping the newest 50. */
    fun quarantine(updateId: String, error: String) =
        copy(quarantined = (quarantined - updateId + updateId).takeLast(50), lastError = error)

    fun toJson(): String = JsonOut.write(
        linkedMapOf(
            "schema" to 1L,
            "binary" to binary,
            "installationId" to installationId,
            "generation" to generation,
            "roots" to roots.map { it.toJson() },
            "current" to current?.toJson(),
            "candidate" to candidate?.toJson(),
            "quarantined" to quarantined,
            "lastError" to lastError,
            "lastCheck" to lastCheck,
        ),
    )

    companion object {
        private val INSTALLATION = Regex("^[A-Za-z0-9_-]{8,128}$")

        fun fresh(binary: String, installationId: String) = State(binary, installationId, 0, emptyList(), null, null, emptyList(), null, null)

        fun parse(bytes: ByteArray): State {
            val o = Protocol.fields(
                Json.parse(bytes),
                setOf("schema", "binary", "installationId", "generation", "roots", "current", "candidate", "quarantined", "lastError", "lastCheck"),
                setOf("schema", "binary", "installationId", "generation", "roots", "quarantined"),
            )
            if (Protocol.long(o["schema"]) != 1L) throw Fail("parse")
            val installationId = Protocol.str(o["installationId"])
            if (!INSTALLATION.matches(installationId)) throw Fail("parse")
            return State(
                Protocol.str(o["binary"]),
                installationId,
                Protocol.long(o["generation"]),
                Protocol.list(o["roots"]).map { Protocol.envelope(it) },
                o["current"]?.let { Installed.fromJson(it) },
                o["candidate"]?.let { Installed.fromJson(it) },
                Protocol.list(o["quarantined"]).map { Protocol.str(it) },
                o["lastError"]?.let { Protocol.str(it) },
                o["lastCheck"]?.let { Protocol.long(it) },
            )
        }
    }
}
