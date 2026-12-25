package dev.patchpilot.rn.core

import java.io.File
import java.io.FileOutputStream
import java.util.UUID

/**
 * Queued device events (ADR-0017 §1, §4) in events.json beside the engine state. Events are recorded only when the
 * embedded config turns telemetry on and the app hasn't turned it off (telemetry.off). Every method runs under the
 * engine's lock; none of them throws, because telemetry must never break an update.
 */
class Events(private val base: File, private val allowed: Boolean) {
    companion object {
        const val MAX_QUEUED = 200
        const val MAX_BATCH = 100
        /** Download failure codes the delivery API accepts; anything else is reported as network. */
        private val DOWNLOAD_ERRORS = setOf("digest", "storage", "url", "parse")
    }

    private val file = File(base, "events.json")
    private val off = File(base, "telemetry.off")

    val enabled: Boolean get() = allowed && !off.exists()

    /** Turns events on or off for this installation. Off also deletes everything queued. */
    fun setEnabled(on: Boolean) = quietly {
        base.mkdirs()
        if (on) off.delete() else { off.createNewFile(); file.delete() }
    }

    /** Queues one event, keeping the newest [MAX_QUEUED]. */
    fun add(type: String, time: Long, updateId: String? = null, error: String? = null) = quietly {
        if (!enabled) return@quietly
        val e = linkedMapOf<String, Any?>("id" to UUID.randomUUID().toString(), "type" to type, "time" to time)
        updateId?.let { e["updateId"] = it }
        error?.let { e["error"] = it }
        save((load() + e).takeLast(MAX_QUEUED))
    }

    /** A failed download's code as the API knows it. */
    fun downloadError(code: String) = if (code in DOWNLOAD_ERRORS) code else "network"

    /** The oldest events to send, at most [MAX_BATCH]. */
    fun peek(): List<Map<String, Any?>> = if (enabled) load().take(MAX_BATCH) else emptyList()

    /** Removes sent events by ID; events queued meanwhile stay. */
    fun remove(ids: Set<Any?>) = quietly { save(load().filter { it["id"] !in ids }) }

    @Suppress("UNCHECKED_CAST")
    private fun load(): List<Map<String, Any?>> = try {
        if (file.isFile) Protocol.list(Json.parse(file.readBytes())).map { it as Map<String, Any?> } else emptyList()
    } catch (e: Exception) {
        emptyList()
    }

    private fun save(events: List<Map<String, Any?>>) {
        base.mkdirs()
        val t = File(base, "events.json.tmp")
        FileOutputStream(t).use { out ->
            out.write(JsonOut.write(events).toByteArray(Charsets.UTF_8))
            out.fd.sync()
        }
        t.renameTo(file)
    }

    private inline fun quietly(block: () -> Unit) {
        try { block() } catch (e: Exception) { }
    }
}
