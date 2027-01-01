package dev.patchpilot.monitor

/**
 * Samples [target]'s stack while a screen loads (ADR-0058): every [intervalMs] on its own daemon thread, at most
 * [MAX_MS] and [MAX_SAMPLES]. Each distinct frame is kept once and samples name frames by index, innermost first.
 */
internal class Profiler(
    private val target: Thread,
    private val traceId: String,
    private val screen: String,
    private val clock: () -> Long,
    private val frame: (StackTraceElement) -> MonitorFrame,
    private val intervalMs: Long = 10,
) {
    private val index = HashMap<StackTraceElement, Int>()
    private val frames = ArrayList<MonitorFrame>()
    private val samples = ArrayList<Pair<Long, List<Int>>>()
    private val start = clock()
    @Volatile private var running = true
    private var thread: Thread? = null

    fun start() {
        thread = Thread({
            while (running && clock() - start <= MAX_MS && synchronized(this) { samples.size } < MAX_SAMPLES) {
                sample()
                try {
                    Thread.sleep(intervalMs)
                } catch (e: InterruptedException) {
                    return@Thread
                }
            }
        }, "patchpilot-profiler").apply { isDaemon = true; start() }
    }

    /** Reads the target's stack once; the sampler thread and tests call it. */
    @Synchronized
    fun sample() {
        val t = clock() - start
        if (t > MAX_MS || samples.size >= MAX_SAMPLES) return
        val stack = target.stackTrace.take(MAX_DEPTH)
        if (stack.isEmpty()) return
        val ids = ArrayList<Int>(stack.size)
        for (e in stack) {
            val i = index[e] ?: if (frames.size >= MAX_FRAMES) return else frames.size.also { index[e] = it; frames.add(frame(e)) }
            ids.add(i)
        }
        samples.add(t to ids)
    }

    /** Stops sampling and returns the `profile` record, or null with fewer than two samples. */
    fun stop(id: String): Map<String, Any?>? {
        running = false
        thread?.interrupt()
        thread?.join(100)
        synchronized(this) {
            if (samples.size < 2) return null
            val r = Records.common(id, "profile", start)
            r["traceId"] = traceId
            if (screen.isNotEmpty()) r["screen"] = screen
            r["frames"] = frames.map { f ->
                linkedMapOf<String, Any?>("function" to listOfNotNull(f.module, f.function).joinToString(".").ifEmpty { "<unknown>" }).also { m ->
                    f.file?.let { m["file"] = it }
                    f.line?.let { m["line"] = it }
                    if (f.inApp == true) m["inApp"] = true
                }
            }
            r["samples"] = samples.map { (t, s) -> linkedMapOf("t" to t, "stack" to s.map { it.toLong() }) }
            return r
        }
    }

    companion object {
        const val MAX_MS = 10_000L
        const val MAX_SAMPLES = 1_000
        const val MAX_DEPTH = 128
        const val MAX_FRAMES = 4_000
    }
}
