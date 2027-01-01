package dev.patchpilot.monitor

/** Whether records may leave the device (monitor-v1, "Consent"). Saved across starts. */
public enum class Consent(internal val wire: String) {
    PENDING("pending"), GRANTED("granted"), REFUSED("refused");

    internal companion object {
        fun of(s: Any?): Consent = entries.firstOrNull { it.wire == s } ?: PENDING
    }
}

public enum class Severity(internal val wire: String) { DEBUG("debug"), INFO("info"), WARNING("warning"), ERROR("error") }

/** One stack frame in protocol form. It needs a function, a file or an address. */
public data class MonitorFrame(
    val function: String? = null,
    val file: String? = null,
    val module: String? = null,
    val line: Long? = null,
    val column: Long? = null,
    val inApp: Boolean? = null,
    val address: String? = null,
)

/** One exception in protocol form; [language] is javascript, dart, jvm or native. Frames start at the failing one. */
public data class MonitorException(
    val type: String,
    val message: String? = null,
    val language: String,
    val frames: List<MonitorFrame> = emptyList(),
)

/** Builds records within monitor-v1's limits, redacted, before anything is written (monitor-v1, "Records"). */
internal object Records {
    const val MAX_RECORD_BYTES = 131_072
    const val MAX_STEPS = 100
    /** The most extra keys an error carries (monitor-v1 "Error", since S6). */
    const val MAX_EXTRA = 20
    private val LANGUAGES = setOf("javascript", "dart", "jvm", "native")
    val MECHANISMS = setOf(
        "captured", "jsGlobal", "jsPromise", "dartFlutter", "dartPlatform", "dartIsolate", "jvmUncaught", "kotlinNative",
        "nsException", "signal", "mach", "osCrash", "osAnr", "osHang", "watchdog", "oom", "message",
    )
    /** Error levels since S6 (ADR-0051 §1). */
    val LEVELS = setOf("debug", "info", "warning", "error", "fatal")
    private val ADDRESS = Regex("0x[0-9A-Fa-f]{1,16}")

    fun common(id: String, kind: String, time: Long): LinkedHashMap<String, Any?> =
        linkedMapOf("id" to id, "kind" to kind, "time" to time, "session" to 0L)

    /** A log record, or null when the body is empty after cleaning. */
    fun log(id: String, time: Long, severity: Severity, body: String, attributes: Map<String, Any?>): Map<String, Any?>? {
        val text = Text.clean(Text.redact(body), 8_192)
        if (text.isEmpty()) return null
        val r = common(id, "log", time)
        r["severity"] = severity.wire
        r["body"] = text
        val attrs = LinkedHashMap<String, Any?>()
        for ((k, v) in attributes) {
            if (attrs.size == 32) break
            val key = Text.clean(k, 64)
            if (key.isEmpty() || attrs.containsKey(key)) continue
            attrs[key] = when {
                v is String -> if (Text.secretKey(key)) Text.REDACTED else Text.clean(Text.redact(v), 1_024)
                v is Boolean -> v
                v is Int || v is Long -> (v as Number).toLong()
                v is Number && v.toDouble().isFinite() -> v.toDouble()
                else -> null
            } ?: continue
        }
        if (attrs.isNotEmpty()) r["attributes"] = attrs
        return r
    }

    private val EMAIL = Regex("[^@\\s]{1,64}@[^@\\s]{1,189}\\.[^@\\s]{1,63}")
    private val UUID7 = Regex("[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")

    /** A `feedback` record (monitor-v1 "Feedback", since S11), or null with no message. An email that isn't one is left out. */
    fun feedback(id: String, time: Long, message: String, name: String?, email: String?, errorId: String?): Map<String, Any?>? {
        val text = Text.clean(Text.redact(message.trim()), 4_000)
        if (text.isEmpty()) return null
        val r = common(id, "feedback", time)
        r["message"] = text
        name?.let { Text.clean(it, 128) }?.takeIf { it.isNotEmpty() }?.let { r["name"] = it }
        email?.trim()?.takeIf { it.length <= 254 && EMAIL.matches(it) }?.let { r["email"] = it }
        errorId?.lowercase()?.takeIf { UUID7.matches(it) }?.let { r["error"] = it }
        return r
    }

    private val METRIC_NAME = Regex("[A-Za-z][A-Za-z0-9._-]{0,127}")
    val METRIC_UNITS = setOf("none", "ms", "s", "byte", "kb", "mb", "percent", "count")

    /** A `metric` record (monitor-v1 "Metric", since S8), or null when the name, value or unit can't be sent. */
    fun metric(id: String, time: Long, type: String, name: String, value: Double, unit: String?, tags: Map<String, String>): Map<String, Any?>? {
        if (!METRIC_NAME.matches(name) || !value.isFinite() || kotlin.math.abs(value) > 1e15 || (unit != null && unit !in METRIC_UNITS) ||
            (type == "counter" && value !in 0.0..1e9)) return null
        val r = common(id, "metric", time)
        r["name"] = name
        r["type"] = type
        r["value"] = value
        if (unit != null) r["unit"] = unit
        val t = LinkedHashMap<String, String>()
        for ((k, v) in tags) {
            if (t.size == 10) break
            val key = Text.clean(k, 64)
            if (key.isEmpty()) continue
            t[key] = if (Text.secretKey(key)) Text.REDACTED else Text.clean(Text.redact(v), 256)
        }
        if (t.isNotEmpty()) r["tags"] = t
        return r
    }

    fun session(id: String, time: Long, status: String, durationMs: Long?): Map<String, Any?> {
        val r = common(id, "session", time)
        r["status"] = status
        if (durationMs != null) r["durationMs"] = durationMs.coerceIn(0, 7 * 86_400_000L)
        return r
    }

    /** A step; a null field is left out, and an empty screen `from` too. */
    fun step(time: Long, type: String, fields: Map<String, String?>): Map<String, Any?> {
        val s = linkedMapOf<String, Any?>("time" to time, "type" to type)
        for ((k, value) in fields) {
            val v = value?.takeIf { it.isNotEmpty() } ?: continue
            s[k] = when {
                type == "screen" -> Text.clean(v, 128)
                type == "log" && k == "body" -> Text.clean(Text.redact(v), 512)
                type == "step" -> Text.clean(Text.redact(v), 256)
                else -> v
            }
        }
        return s
    }

    private fun frame(f: MonitorFrame): Map<String, Any?>? {
        val m = LinkedHashMap<String, Any?>()
        f.function?.let { Text.clean(it, 512) }?.takeIf { it.isNotEmpty() }?.let { m["function"] = it }
        f.file?.let { Text.clean(it, 512) }?.takeIf { it.isNotEmpty() }?.let { m["file"] = it }
        f.module?.let { Text.clean(it, 256) }?.takeIf { it.isNotEmpty() }?.let { m["module"] = it }
        f.line?.let { m["line"] = it.coerceIn(0, Int.MAX_VALUE.toLong()) }
        f.column?.let { m["column"] = it.coerceIn(0, Int.MAX_VALUE.toLong()) }
        f.inApp?.let { m["inApp"] = it }
        f.address?.takeIf { ADDRESS.matches(it) }?.let { m["address"] = it.lowercase() }
        return if ("function" in m || "file" in m || "address" in m) m else null
    }

    /** At most 50 frames: the first 30 and the last 20, as the shrink order keeps them. */
    private fun frames(list: List<MonitorFrame>): List<Map<String, Any?>> {
        val kept = list.mapNotNull { frame(it) }
        return if (kept.size <= 50) kept else kept.take(30) + kept.takeLast(20)
    }

    fun exception(e: MonitorException): Map<String, Any?> {
        val m = LinkedHashMap<String, Any?>()
        m["type"] = Text.clean(e.type, 256).ifEmpty { "Error" }
        e.message?.let { Text.clean(Text.redact(it), 8_192) }?.takeIf { it.isNotEmpty() }?.let { m["message"] = it }
        m["language"] = if (e.language in LANGUAGES) e.language else "native"
        m["frames"] = frames(e.frames)
        return m
    }

    class ErrorInput(
        val exceptions: List<MonitorException>,
        val handled: Boolean,
        val mechanism: String,
        val rawTrace: String? = null,
        val fingerprint: List<String>? = null,
        val level: String? = null,
    )

    fun error(
        id: String, time: Long, input: ErrorInput, steps: List<Map<String, Any?>>, state: Map<String, Any?>,
        user: String?, screen: String?, launchCrash: Boolean, contexts: Map<String, Map<String, Any>> = emptyMap(),
        extra: Map<String, Any> = emptyMap(), viewHierarchy: Map<String, Any?>? = null,
    ): Map<String, Any?> {
        val r = common(id, "error", time)
        screen?.let { r["screen"] = Text.clean(it, 128) }
        r["exceptions"] = input.exceptions.take(8).map { exception(it) }.ifEmpty { listOf(exception(MonitorException("Error", null, "native"))) }
        r["handled"] = input.handled
        r["mechanism"] = if (input.mechanism in MECHANISMS) input.mechanism else "captured"
        input.rawTrace?.let { Text.clean(Text.redactTrace(it), 32_768) }?.takeIf { it.isNotEmpty() }?.let { r["rawTrace"] = it }
        input.fingerprint?.map { Text.clean(it, 128) }?.filter { it.isNotEmpty() }?.take(8)?.takeIf { it.isNotEmpty() }?.let { r["fingerprint"] = it }
        if (steps.isNotEmpty()) r["steps"] = steps.takeLast(MAX_STEPS)
        if (state.isNotEmpty()) r["state"] = state
        user?.let { Text.clean(it, 128) }?.takeIf { it.isNotEmpty() }?.let { r["user"] = mapOf("id" to it) }
        if (launchCrash) r["launchCrash"] = true
        contexts(contexts)?.let { r["contexts"] = it }
        input.level?.takeIf { it in LEVELS }?.let { r["level"] = it }
        extra.entries.take(MAX_EXTRA).associate { (k, v) -> k to if (v is String) Text.clean(Text.redact(v), 1_024) else v }.takeIf { it.isNotEmpty() }?.let { r["extra"] = it }
        viewHierarchy?.let { r["viewHierarchy"] = it }
        return fit(r)
    }

    private fun size(r: Map<String, Any?>) = Text.utf8Length(Json.write(r))

    /** Text members of a context group and their byte limits (monitor-v1, "Contexts"); other members pass as given. */
    private val CONTEXT_TEXT = mapOf("name" to 128, "identifier" to 128, "locale" to 35, "timezone" to 64, "calendar" to 32,
        "version" to 64, "engine" to 32, "engineVersion" to 64)

    /** Non-empty groups with their text cleaned; the server checks every member again. */
    private fun contexts(groups: Map<String, Map<String, Any>>): Map<String, Map<String, Any>>? = groups.mapValues { (group, m) ->
        m.mapValues { (k, v) -> if (v is String && group != "os" && k != "mode") Text.clean(v, CONTEXT_TEXT[k] ?: 64) else v }
            .filterValues { it !is String || it.isNotEmpty() }
    }.filterValues { it.isNotEmpty() }.takeIf { it.isNotEmpty() }

    /**
     * Shrinks an error to MAX_RECORD_BYTES in the spec's order: steps, oldest first; rawTrace, from the end; then the
     * messages. Past that (8 exceptions of 50 long frames), frames and then causes go.
     */
    @Suppress("UNCHECKED_CAST")
    fun fit(record: Map<String, Any?>): Map<String, Any?> {
        if (size(record) <= MAX_RECORD_BYTES) return record
        val r = LinkedHashMap(record)
        r["truncated"] = true
        fun small() = size(r) <= MAX_RECORD_BYTES
        r.remove("viewHierarchy")
        var steps = (r["steps"] as? List<Map<String, Any?>>).orEmpty()
        while (steps.isNotEmpty() && !small()) {
            steps = steps.drop(maxOf(1, steps.size / 4))
            if (steps.isEmpty()) r.remove("steps") else r["steps"] = steps
        }
        var trace = r["rawTrace"] as? String
        while (trace != null && !small()) {
            trace = trace.substring(0, trace.length / 2).ifEmpty { null }
            if (trace == null) r.remove("rawTrace") else r["rawTrace"] = trace
        }
        val exceptions = (r["exceptions"] as List<Map<String, Any?>>).map { LinkedHashMap(it) }.toMutableList()
        fun put() { r["exceptions"] = exceptions.toList() }
        for (limit in listOf(1_024, 0)) {
            if (small()) return r
            for (e in exceptions) (e["message"] as? String)?.let { if (limit == 0) e.remove("message") else e["message"] = Text.clean(it, limit) }
            put()
        }
        for (limit in listOf(20, 5)) {
            if (small()) return r
            for (e in exceptions) e["frames"] = (e["frames"] as List<*>).take(limit)
            put()
        }
        while (exceptions.size > 1 && !small()) {
            exceptions.removeAt(exceptions.size - 1)
            put()
        }
        return r
    }
}
