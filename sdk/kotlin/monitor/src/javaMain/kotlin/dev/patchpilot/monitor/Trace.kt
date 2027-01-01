package dev.patchpilot.monitor

/**
 * Traces (monitor-v1 "Span", ADR-0045): one trace per screen, from the screen showing until the next screen or the
 * app going to the background. The screen is the `ui.load` root; a tap opens a `ui.action` child; HTTP calls are
 * children of the open action, else of the root. The root and an action last until the last HTTP call that started
 * within [WINDOW_MS] of them ends. Not thread-safe: the core calls it under its lock.
 */
internal class Tracer(private val sampleRate: () -> Double, private val random: () -> Double, private val newId: (Int) -> String) {
    private class Open(val spanId: String, val start: Long, val description: String, var end: Long)

    private var traceId: String? = null
    private var sampled = false
    private var root: Open? = null
    private var action: Open? = null
    private val frames = LongArray(3)
    private var pendingStart: Triple<String, Long, Long>? = null

    /** The span logs and errors written now belong to, or null outside a trace. */
    fun current(now: Long): Map<String, String>? {
        val id = traceId ?: return null
        val span = action?.takeIf { now - it.start <= WINDOW_MS } ?: root ?: return null
        return mapOf("traceId" to id, "spanId" to span.spanId)
    }

    /** Starts a trace for a screen and returns the spans of the one it ends. */
    fun screen(name: String, now: Long): List<Map<String, Any?>> {
        val done = end()
        traceId = newId(16)
        sampled = random() < sampleRate().coerceIn(0.0, 1.0)
        root = Open(newId(8), now, Text.clean(name, 200).ifEmpty { "screen" }, now)
        val start = pendingStart?.let { (op, at, ms) -> startSpan(op, at, ms) }
        pendingStart = null
        return if (start == null) done else done + start
    }

    /** Adds frames the platform drew while the current screen showed (ADR-0050 §2); sent on its `ui.load`. */
    fun frames(total: Long, slow: Long, frozen: Long) {
        if (root == null || total < 0 || slow !in 0..total || frozen !in 0..total) return
        frames[0] += total
        frames[1] += slow
        frames[2] += frozen
    }

    /**
     * An app start ([op] `app.start.cold` or `app.start.warm`) from [start] lasting [durationMs], as a child of the
     * current screen's `ui.load`, or of the next screen's when none shows yet. Over a minute isn't a start.
     */
    fun appStart(op: String, start: Long, durationMs: Long): List<Map<String, Any?>> {
        if (op != "app.start.cold" && op != "app.start.warm" || durationMs !in 0..MAX_START_MS) return emptyList()
        if (root == null) {
            pendingStart = Triple(op, start, durationMs)
            return emptyList()
        }
        return listOfNotNull(startSpan(op, start, durationMs))
    }

    private fun startSpan(op: String, start: Long, durationMs: Long): Map<String, Any?>? {
        val id = traceId ?: return null
        val parent = root ?: return null
        if (!sampled) return null
        return span(id, newId(8), parent.spanId, op, if (op == "app.start.cold") "Cold start" else "Warm start", start, durationMs, "ok", emptyMap())
    }

    /** Opens a `ui.action` span for a tap; returns the previous action if it ended. */
    fun tap(label: String?, now: Long): List<Map<String, Any?>> {
        root ?: return emptyList()
        val done = listOfNotNull(action?.let { closed(it, "ui.action", root?.spanId) })
        action = Open(newId(8), now, label?.let { Text.clean("tap $it", 200) } ?: "tap", now)
        return done
    }

    /** An `http.client` span for a finished call, or null when no sampled trace is open. */
    fun http(method: String, host: String?, path: String, status: Int?, failure: String?, start: Long, durationMs: Long): Map<String, Any?>? {
        val id = traceId ?: return null
        val parent = action?.takeIf { start - it.start in 0..WINDOW_MS } ?: root ?: return null
        val end = start + durationMs.coerceIn(0, MAX_MS)
        root?.let { if (start - it.start in 0..WINDOW_MS) it.end = maxOf(it.end, end) }
        if (parent !== root) parent.end = maxOf(parent.end, end)
        if (!sampled) return null
        val verb = method.uppercase().takeIf { it in METHODS }
        val data = linkedMapOf<String, Any?>()
        verb?.let { data["http.method"] = it }
        status?.takeIf { it in 100..599 }?.let { data["http.status_code"] = it }
        host?.lowercase()?.takeIf { it.isNotEmpty() && it.length <= 255 }?.let { data["http.host"] = it }
        val spanStatus = when {
            failure == "cancelled" -> "cancelled"
            failure == "timeout" -> "deadline_exceeded"
            failure != null || (status ?: 0) >= 400 -> "error"
            else -> "ok"
        }
        val cleanPath = path.substringBefore('?').substringBefore('#').ifEmpty { "/" }
        return span(id, newId(8), parent.spanId, "http.client", "${verb ?: method.take(8)} $cleanPath", start, durationMs, spanStatus, data)
    }

    /** Ends the trace (the app went to the background) and returns its open spans. */
    fun end(): List<Map<String, Any?>> {
        val out = mutableListOf<Map<String, Any?>>()
        val r = root
        action?.let { a -> closed(a, "ui.action", r?.spanId)?.let(out::add) }
        r?.let { closed(it, "ui.load", null)?.let(out::add) }
        traceId = null
        root = null
        action = null
        frames.fill(0)
        return out
    }

    private fun closed(o: Open, op: String, parent: String?): Map<String, Any?>? {
        val id = traceId ?: return null
        if (!sampled) return null
        val data = if (op == "ui.load" && frames[0] > 0) mapOf("frames.total" to frames[0], "frames.slow" to frames[1], "frames.frozen" to frames[2]) else emptyMap()
        return span(id, o.spanId, parent, op, o.description, o.start, o.end - o.start, "ok", data)
    }

    private fun span(trace: String, id: String, parent: String?, op: String, description: String, start: Long, durationMs: Long, status: String, data: Map<String, Any?>): Map<String, Any?> {
        val r = Records.common(Store.uuid7(start), "span", start)
        r["traceId"] = trace
        r["spanId"] = id
        parent?.let { r["parentSpanId"] = it }
        r["op"] = op
        r["description"] = Text.clean(Text.redact(description), 200)
        r["durationMs"] = durationMs.coerceIn(0, MAX_MS)
        r["status"] = status
        if (data.isNotEmpty()) r["data"] = data
        return r
    }

    companion object {
        /** How long after a screen or a tap an HTTP call still counts as part of it. */
        const val WINDOW_MS = 1_000L
        const val MAX_MS = 3_600_000L
        /** The longest app start; a longer one is a process that sat in the background. */
        const val MAX_START_MS = 60_000L
        private val METHODS = setOf("GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS")

        /** [n] random bytes as lowercase hexadecimal, never all zero. */
        fun hexId(n: Int): String {
            while (true) {
                val h = Store.randomBytes(n).joinToString("") { "%02x".format(it) }
                if (h.any { it != '0' }) return h
            }
        }
    }
}
