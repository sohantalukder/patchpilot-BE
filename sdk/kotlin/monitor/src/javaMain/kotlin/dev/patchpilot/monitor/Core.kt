package dev.patchpilot.monitor

import java.io.File
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/** What the platform glue knows about the app and device. */
public class MonitorEnvironment(
    public val dir: File,
    public val embeddedJson: String?,
    public val appVersion: String,
    public val appBuild: String,
    public val osVersion: String,
    /** Batch-level device members (monitor-v1, "records"): text, numbers and booleans. */
    public val device: Map<String, Any> = emptyMap(),
    public val debugBuild: Boolean = false,
    public val foregroundAtStart: Boolean = false,
    /** Captures and masks the screen for an error's screenshot and frames; null where the platform has none. */
    public val screenCapture: ScreenCapture? = null,
    /** How often the frame ring captures; 0 runs no timer (tests and wrappers that keep their own ring). */
    public val frameIntervalMs: Long = 0,
    /** The process deaths the OS kept, newest first (Android 11 and later); see monitor-v1, "Exit records". */
    public val exits: List<ProcessExit> = emptyList(),
    /** Writes the session ID where the next start's [exits] can read it back; null where the OS keeps no summary. */
    public val processSummary: ((String) -> Unit)? = null,
    /**
     * The context groups of an error, read when one is captured (monitor-v1, "Contexts"); the argument says whether
     * the app allowed accessibility settings. Runs outside the core's lock.
     */
    public val contexts: (accessibility: Boolean) -> Map<String, Map<String, Any>> = { emptyMap() },
    /** More of an error's state, read when one is captured: free memory and storage, battery, network, orientation. */
    public val state: () -> Map<String, Any> = { emptyMap() },
    /** What the platform glue turned on, for the batch's sdk.integrations. */
    public val integrations: List<String> = emptyList(),
    /** The thread whose stack a screen-load profile samples (ADR-0058): Android's main thread; null profiles nothing. */
    public val mainThread: Thread? = null,
)

/** What the app chooses at start (monitor-v1, "API"). Wrappers set [sdkName] and [sdkVersion]. */
public class MonitorOptions(
    public val sendDebug: Boolean = false,
    public val appPackage: String? = null,
    public val sdkName: String = "android",
    public val sdkVersion: String = PatchPilotMonitor.VERSION,
    /** Native screen capture for screenshots. The Flutter wrapper turns it off and captures in Dart. */
    public val nativeScreenshots: Boolean = true,
    /** Native frame counting for traces (ADR-0050 §2). The Flutter wrapper turns it off and counts in Dart. */
    public val nativeFrames: Boolean = true,
    /** Send accessibility settings with errors (monitor-v1, "Contexts"). Off unless the app turns it on. */
    public val accessibilityContext: Boolean = false,
    /** What the wrapper turned on, added to the core's own in sdk.integrations. */
    public val integrations: List<String> = emptyList(),
    /** The wrapper's runtime context (Flutter, React Native), sent in place of the platform's. */
    public val runtime: Map<String, String> = emptyMap(),
)

/**
 * The monitor core (monitor-v1, "Device SDK"). Every method is safe from any thread; state changes hold [lock], and
 * file writes and network calls run on [io], one at a time. Only a fatal error writes on the caller's thread, so it
 * is on disk before the process dies.
 */
internal class Core(
    private val env: MonitorEnvironment,
    private val embedded: Embedded,
    private val options: MonitorOptions,
    private val http: MonitorHttp,
    private val io: ExecutorService,
    private val clock: () -> Long = System::currentTimeMillis,
) {
    private val lock = Any()
    private val store = Store(env.dir.also { it.mkdirs() })
    private var state: MutableMap<String, Any?> = store.readJson("state.json") ?: linkedMapOf()
    private val startedAt = clock()
    private var disabled = false
    private var handlerInstalled = false
    private var session: MutableMap<String, Any?> = linkedMapOf()
    private var sessionStarted = false
    private var backgroundAt: Long? = null
    private val steps = ArrayDeque<String>()
    private val pendingTimeline = ArrayList<String>()
    private var timelineLines = 0
    private var user: String? = null
    private val extra = LinkedHashMap<String, Any>()
    private val files = ArrayList<AppFile>()
    private var screen: String? = null
    private var failures = 0
    private var sinceSend = 0
    /** Bumped by [deleteData]; a write queued on [io] before it is skipped. */
    private var epoch = 0
    /** The host app allowed screenshots for this process (monitor-v1, "Screenshots"). */
    @Volatile private var capturing = false
    private val ring = FrameRing(clock)
    /** Session replay (ADR-0056): whether this session was drawn for it, its next segment and the frames since the last. */
    private var replayDecided = false
    private var replaying = false
    private var replaySegment = 0
    private val replayFrames = ArrayList<Pair<Long, MonitorScreenshot>>()
    private val tracer = Tracer(
        sampleRate = { (answer()?.get("capture") as? Map<*, *>)?.get("traces") as? Double ?: 0.0 },
        random = { Math.random() },
        newId = Tracer::hexId,
    )

    val active: Boolean get() = synchronized(lock) { !disabled }

    // ---- start ----

    fun start() {
        if (env.frameIntervalMs > 0 && env.screenCapture != null) {
            Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "patchpilot-monitor-frames").apply { isDaemon = true } }
                .scheduleWithFixedDelay({ runCatching { tickFrame() } }, env.frameIntervalMs, env.frameIntervalMs, TimeUnit.MILLISECONDS)
        }
        synchronized(lock) {
            if (state["installationId"] !is String) state["installationId"] = Store.installationId()
            val version = "${env.appVersion} (${env.appBuild})"
            val count = if (state["startupVersion"] == version) (state["startupCount"] as? Long ?: 0L) else 0L
            if (count >= 3 || (env.debugBuild && !options.sendDebug)) {
                disabled = true
                io.execute { sendDelete() }
                return
            }
            state["startupVersion"] = version
            state["startupCount"] = count + 1
            saveState()
            if (monitoring() == "off") wipe()
            store.readTimeline().takeLast(Records.MAX_STEPS).forEach { steps.addLast(it) }
            recordExits()
            newSession()
            timelineLines = steps.size
            store.rewriteTimeline(steps.toList())
            if (monitoring() == "on") installHandler()
        }
        if (env.foregroundAtStart) onForeground()
        synchronized(lock) {
            state["startupCount"] = 0L
            saveState()
        }
        val wait = synchronized(lock) { if (state["pendingCrash"] == true) answer()?.let { it["launchCrashWaitMs"] as? Long } ?: 0L else 0L }
        val job = io.submit {
            if (sendDelete()) {
                refreshConfig(false)
                send()
            }
        }
        if (wait > 0) runCatching { job.get(wait, TimeUnit.MILLISECONDS) }
    }

    private fun newSession() {
        val code = linkedMapOf<String, Any?>("appVersion" to Text.clean(env.appVersion, 64), "appBuild" to Text.clean(env.appBuild, 64))
        if (env.debugBuild) code["debug"] = true
        // The code can't change within a process, so a later session names what the first one did.
        (session["code"] as? Map<*, *>)?.let { prev -> for (k in listOf("updateId", "bundleDigest", "dartBuildId")) prev[k]?.let { code[k] = it } }
        session = linkedMapOf("id" to Store.uuid7(clock()), "startedAt" to clock(), "foreground" to false, "channel" to embedded.channel, "code" to code)
        sessionStarted = false
        store.writeJson("session.json", session)
        runCatching { env.processSummary?.invoke(session["id"] as String) }
    }

    /**
     * Records the OS exits of the previous process's session (monitor-v1, "Exit records"): an error with the exit's
     * time, that session and its steps, its report kept to send, and the session's final status. Holds [lock].
     */
    @Suppress("UNCHECKED_CAST")
    private fun recordExits() {
        if (env.exits.isEmpty()) return
        val seen = state["exitSeen"] as? Long ?: 0L
        val previous = store.readJson("session.json")
        state["exitSeen"] = maxOf(seen, env.exits.maxOf { it.time })
        saveState()
        if (!collecting() || previous == null) return
        val steps = this.steps.map { Json.parse(it) as Map<String, Any?> }
        for (x in Exits.take(env.exits, seen, previous["id"] as? String, state["fatalSession"] as? String)) {
            val k = x.kind
            val id = Store.uuid7(x.time)
            var r = Records.error(
                id, x.time, Records.ErrorInput(listOf(MonitorException(k.type, x.description, k.language)), handled = false, mechanism = k.mechanism),
                steps, emptyMap(), null, null, false,
            )
            val report = Exits.report(x)
            val reportId = Store.uuid7(x.time)
            if (report != null) r = LinkedHashMap(r).also { it["report"] = mapOf("id" to reportId, "kind" to k.reportKind) }
            write(r, mapOf("session" to previous, "record" to r))
            if (report != null) store.addAttachment(x.time, reportId, id, report, k.reportKind!!)
            val started = previous["startedAt"] as? Long ?: x.time
            val status = if (k == ProcessExit.Kind.ANR) "abnormal" else "crashed"
            val end = Records.session(Store.uuid7(x.time), x.time, status, maxOf(0L, x.time - started))
            write(end, mapOf("session" to previous, "record" to end))
        }
    }

    private fun installHandler() {
        if (handlerInstalled) return
        handlerInstalled = true
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { t, e ->
            try {
                if (!(wrapperFatal && e.javaClass.name == REACT_JS_EXCEPTION)) {
                    capture(Records.ErrorInput(exceptions(e), handled = false, mechanism = "jvmUncaught"), fatal = true)
                }
            } catch (_: Throwable) {
            }
            if (previous != null) previous.uncaughtException(t, e) else e.printStackTrace()
        }
    }

    // ---- state ----

    private fun saveState() = store.writeJson("state.json", state)

    @Suppress("UNCHECKED_CAST")
    private fun answer(): Map<String, Any?>? =
        (state["config"] as? Map<String, Any?>)?.takeIf { (it["expiresAt"] as? Long ?: 0L) > clock() }

    /** The saved answer's state while it is valid; with none, on (monitor-v1, "config"). */
    private fun monitoring(): String = answer()?.get("monitoring") as? String ?: "on"

    private fun consent() = Consent.of(state["consent"])

    private fun collecting() = !disabled && monitoring() == "on" && consent() != Consent.REFUSED

    private fun wipe() {
        store.clearQueue()
        store.clearAttachments()
        files.clear()
        ring.clear()
        store.clearTimeline()
        steps.clear()
        pendingTimeline.clear()
        state.remove("pendingCrash")
        saveState()
    }

    @Suppress("UNCHECKED_CAST")
    private fun drop(reason: String, n: Int) {
        if (n <= 0) return
        val d = LinkedHashMap(state["dropped"] as? Map<String, Any?> ?: emptyMap())
        d[reason] = (d[reason] as? Long ?: 0L) + n
        state["dropped"] = d
        saveState()
    }

    // ---- public calls ----

    fun setConsent(c: Consent) {
        synchronized(lock) {
            if (disabled) return
            state["consent"] = c.wire
            if (c == Consent.REFUSED) {
                drop("consentRefused", store.clearQueue())
                store.clearAttachments()
                files.clear()
                ring.clear()
                state.remove("pendingCrash")
            }
            saveState()
        }
        if (c == Consent.GRANTED) io.execute { send() }
    }

    fun log(severity: Severity, body: String, attributes: Map<String, Any?>) {
        val now = clock()
        var r = Records.log(Store.uuid7(now), now, severity, body, attributes) ?: return
        synchronized(lock) { tracer.current(now) }?.let { t -> r = LinkedHashMap(r).also { it["trace"] = t } }
        addStep(Records.step(now, "log", mapOf("severity" to severity.wire, "body" to body, "level" to severity.wire)))
        enqueue(r)
    }

    private var metricMinute = 0L
    private var metricsThisMinute = 0
    private var metricsDropped = 0

    /**
     * A custom metric (ADR-0053): `counter`, `distribution` or `gauge`. At most [MAX_METRICS_PER_MINUTE] a minute; the rest
     * are counted as `dropped.rateLimited` when the next minute starts.
     */
    fun metric(type: String, name: String, value: Double, unit: String?, tags: Map<String, String>) {
        val now = clock()
        val r = Records.metric(Store.uuid7(now), now, type, name, value, unit, tags) ?: return
        val allowed = synchronized(lock) {
            if (!collecting()) return
            if (now / 60_000 != metricMinute) {
                drop("rateLimited", metricsDropped)
                metricMinute = now / 60_000
                metricsThisMinute = 0
                metricsDropped = 0
            }
            (++metricsThisMinute <= MAX_METRICS_PER_MINUTE).also { if (!it) metricsDropped++ }
        }
        if (allowed) enqueue(r)
    }

    @Volatile private var lastError: String? = null

    /** The last error's ID in this process, else the fatal one saved before the last crash; for a feedback dialog (ADR-0057). */
    fun lastErrorId(): String? = lastError ?: synchronized(lock) { state["lastErrorId"] as? String }

    /** A `feedback` record: what the user wrote, the name and email they chose to give, and the error it is about. */
    fun captureFeedback(message: String, name: String?, email: String?, errorId: String?) {
        val now = clock()
        val r = Records.feedback(Store.uuid7(now), now, message, name, email, errorId) ?: return
        enqueue(r)
        flush()
    }

    fun addStep(body: String) = addStep(Records.step(clock(), "step", mapOf("body" to body)))

    fun addScreen(name: String) {
        val now = clock()
        val (from, done) = synchronized(lock) { screen.also { screen = Text.clean(name, 128) } to tracer.screen(name, now) }
        addStep(Records.step(now, "screen", mapOf("name" to name, "from" to from)))
        done.forEach(::enqueue)
        stopProfile()
        startProfile(Text.clean(name, 128))
    }

    @Volatile private var profiler: Profiler? = null

    /** Profiles the new screen's trace when it is sampled and drawn under the console's profile rate (ADR-0058 §2). */
    private fun startProfile(screen: String) {
        val target = env.mainThread ?: return
        val traceId = synchronized(lock) {
            if (!collecting()) return
            val rate = (answer()?.get("capture") as? Map<*, *>)?.get("profiles") as? Double ?: 0.0
            tracer.current(clock())?.get("traceId").takeIf { rate > 0 && Math.random() < rate }
        } ?: return
        profiler = Profiler(target, traceId, screen, clock, ::frame).also { it.start() }
    }

    /** Ends the running profile and sends it. */
    private fun stopProfile() {
        val p = profiler ?: return
        profiler = null
        p.stop(Store.uuid7(clock()))?.let(::enqueue)
    }

    /** For tests: the running profiler, to take samples without its thread. */
    internal fun profilerForTests(): Profiler? = profiler

    /** A tap on [target]: a `tap` step when the taps option allows it, and a `ui.action` span in the current trace. */
    fun addTap(target: String?) {
        val now = clock()
        val (taps, done) = synchronized(lock) {
            val allowed = (answer()?.get("capture") as? Map<*, *>)?.get("taps") == true
            allowed to tracer.tap(target?.takeIf { allowed }, now)
        }
        if (taps && target != null) addStep(Records.step(now, "tap", mapOf("target" to target)))
        done.forEach(::enqueue)
    }

    /**
     * A finished HTTP call, as an `http.client` span in the current trace when it is sampled. [path] loses its query
     * and fragment; [failure] is "cancelled", "timeout" or any other text for a call that got no response.
     */
    fun recordHttp(method: String, host: String?, path: String, status: Int?, failure: String?, startMs: Long, durationMs: Long) {
        val span = synchronized(lock) { tracer.http(method, host, path, status, failure, startMs, durationMs) } ?: return
        enqueue(span)
    }

    /** Frames drawn while the current screen showed, as the platform or a wrapper counted them (ADR-0050 §2). */
    fun recordFrames(total: Long, slow: Long, frozen: Long) = synchronized(lock) { tracer.frames(total, slow, frozen) }

    /** An app start from [startMs] lasting [durationMs]: cold for a new process, else warm (ADR-0050 §1). */
    fun recordAppStart(cold: Boolean, startMs: Long, durationMs: Long) {
        synchronized(lock) { tracer.appStart(if (cold) "app.start.cold" else "app.start.warm", startMs, durationMs) }.forEach(::enqueue)
    }

    /** A step the platform glue saw: an `orientation` or `device` change (monitor-v1, "Error", steps). */
    fun addEvent(type: String, member: String, value: String, level: String? = null) =
        addStep(Records.step(clock(), type, mapOf(member to value, "level" to level)))

    fun setUser(id: String?) = synchronized(lock) { user = id }

    fun setCode(updateId: String?, bundleDigest: String?, dartBuildId: String?) = synchronized(lock) {
        if (disabled) return
        @Suppress("UNCHECKED_CAST")
        val code = LinkedHashMap(session["code"] as Map<String, Any?>)
        code["updateId"] = updateId?.let { Text.clean(it, 64) }
        code["bundleDigest"] = bundleDigest?.lowercase()?.takeIf { Regex("[0-9a-f]{64}").matches(it) }
        code["dartBuildId"] = dartBuildId?.let { Text.clean(it, 64) }
        session = LinkedHashMap(session).also { it["code"] = code }
        store.writeJson("session.json", session)
    }

    fun captureError(e: Throwable) = capture(Records.ErrorInput(exceptions(e), handled = true, mechanism = "captured"), fatal = false)

    /** Set once a wrapper reported a fatal error, which React Native then rethrows as [REACT_JS_EXCEPTION]. */
    @Volatile private var wrapperFatal = false

    fun captureException(input: Records.ErrorInput, fatal: Boolean, screenshot: MonitorScreenshot? = null, frames: List<CapturedFrame>? = null) {
        if (fatal) wrapperFatal = true
        capture(input, fatal, screenshot, frames)
    }

    /** A message at [level] (monitor-v1 mechanism `message`, since S6): an issue grouped by its text, with the caller's stack. */
    fun captureMessage(message: String, level: String) {
        val frames = Thread.currentThread().stackTrace.dropWhile { it.className == "java.lang.Thread" || it.className == "dalvik.system.VMStack" ||
            it.className.startsWith("dev.patchpilot.monitor.") }.map { frame(it) }
        capture(Records.ErrorInput(listOf(MonitorException("Message", message, "jvm", frames)), handled = true, mechanism = "message",
            level = level.takeIf { it in Records.LEVELS } ?: "info"), fatal = false)
    }

    /** Sets [key] to [value] in the extra data sent with each error; null removes it. At most 20 keys of 1 to 64 bytes. */
    fun setExtra(key: String, value: Any?) = synchronized(lock) {
        when {
            value == null -> extra.remove(key)
            Text.utf8Length(key) !in 1..64 || (key !in extra && extra.size >= Records.MAX_EXTRA) -> {}
            value is String || value is Boolean || (value is Number && value.toDouble().isFinite()) -> extra[key] = value
        }
    }

    /**
     * Attaches a file to the next error (monitor-v1 "Error", `attachments`): at most [MAX_FILES], each [FILE_TYPES] and 1 byte to
     * [MAX_FILE_BYTES], the name 1 to 128 bytes. Returns false when the file was not kept.
     */
    fun addAttachment(name: String, bytes: ByteArray, contentType: String): Boolean = synchronized(lock) {
        val n = Text.clean(name, 128)
        if (disabled || n.isEmpty() || contentType !in FILE_TYPES || bytes.size !in 1..MAX_FILE_BYTES || files.size >= MAX_FILES) return false
        files.add(AppFile(n, bytes.copyOf(), contentType))
        true
    }

    fun setCapturing(on: Boolean) {
        capturing = on
        if (!on) ring.clear()
    }

    /** Whether the frame ring may run now: as for a screenshot, with the video option, and in the foreground. */
    @Suppress("UNCHECKED_CAST")
    fun framesAllowed(): Boolean = synchronized(lock) {
        capturing && collecting() && consent() == Consent.GRANTED && sessionStarted && backgroundAt == null &&
            (answer()?.get("capture") as? Map<String, Any?>)?.get("video") == true
    }

    /** One tick of the frame ring: a masked frame when frames are allowed, kept for replay too. The timer and tests call it. */
    fun tickFrame() {
        if (!framesAllowed()) return
        env.screenCapture?.let { s -> runCatching { s.capture(FrameRing.MAX_SIDE) }.getOrNull() }?.let {
            ring.add(it)
            addReplayFrame(it)
        }
    }

    /**
     * Whether this session is being recorded for replay (ADR-0056 §2): frames are allowed, the session was drawn under
     * the console's rate the first time it was asked, and it hasn't sent [MAX_REPLAY_SEGMENTS] segments yet.
     */
    @Suppress("UNCHECKED_CAST")
    fun replayActive(): Boolean {
        if (!framesAllowed()) return false
        return synchronized(lock) {
            if (!replayDecided) {
                replayDecided = true
                val rate = (answer()?.get("capture") as? Map<String, Any?>)?.get("replays") as? Double ?: 0.0
                replaying = rate > 0 && Math.random() < rate
            }
            replaying && replaySegment < MAX_REPLAY_SEGMENTS
        }
    }

    /** A masked frame for the replay; every 30 seconds or 30 frames the segment is sent. Wrappers call it with their frames. */
    fun addReplayFrame(image: MonitorScreenshot) {
        if (!replayActive()) return
        val full = synchronized(lock) {
            if (replayFrames.lastOrNull()?.second?.jpeg?.contentEquals(image.jpeg) != true) replayFrames.add(clock() to image)
            replayFrames.size >= FrameRing.MAX || clock() - replayFrames.first().first >= FrameRing.WINDOW_MS
        }
        if (full) flushReplay()
    }

    /** Sends the frames since the last segment as a `replay` record, its bundle following like an error's frames. */
    private fun flushReplay() {
        val (r, id, bundle, e) = synchronized(lock) {
            if (replayFrames.isEmpty() || !collecting()) return
            val now = clock()
            val frames = replayFrames.map { CapturedFrame(now - it.first, it.second) }
            replayFrames.clear()
            val id = Store.uuid7(now)
            val member = FrameRing.member(id, frames) ?: return
            val r = Records.common(Store.uuid7(now), "replay", now).also { it["segment"] = replaySegment.toLong(); it["frames"] = member.first }
            replaySegment++
            Quad(r, id, member.second, epoch)
        }
        val entry = synchronized(lock) { mapOf("session" to LinkedHashMap(session), "record" to r) }
        io.execute {
            synchronized(lock) {
                if (e == epoch) {
                    write(r, entry)
                    store.addAttachment(r["time"] as Long, id, r["id"] as String, bundle, "replay")
                }
            }
        }
    }

    private data class Quad(val r: Map<String, Any?>, val id: String, val bundle: ByteArray, val epoch: Int)

    /** Whether an error may carry a screenshot now: the build, the saved answer, consent and the app all allow it. */
    @Suppress("UNCHECKED_CAST")
    fun screenshotAllowed(): Boolean = synchronized(lock) {
        capturing && collecting() && consent() == Consent.GRANTED && (answer()?.get("capture") as? Map<String, Any?>)?.get("screenshot") == true
    }

    fun sendTestError() {
        // Android adds dalvik.system.VMStack before Thread.getStackTrace; neither is the caller.
        val frames = Thread.currentThread().stackTrace.dropWhile { it.className == "java.lang.Thread" || it.className == "dalvik.system.VMStack" }.map { frame(it) }
        capture(
            Records.ErrorInput(
                listOf(MonitorException("PatchPilotTestError", "Test error from the PatchPilot monitor SDK", "jvm", frames)),
                handled = true, mechanism = "captured", fingerprint = listOf("patchpilot-test-error"),
            ),
            fatal = false,
        )
    }

    /**
     * Deletes the queue, timeline and session at once and asks the server to delete this installation's data, before
     * any record is sent. Allowed in every consent and monitoring state; consent is kept.
     */
    fun deleteData() {
        synchronized(lock) {
            epoch++
            wipe()
            store.delete("session.json")
            state.remove("dropped")
            if (state["deletePending"] == null) {
                state["deletePending"] = linkedMapOf("installationId" to state["installationId"], "token" to token())
            }
            saveState()
            if (!disabled) {
                val foreground = sessionStarted && backgroundAt == null
                newSession()
                if (foreground) beginSession()
            }
        }
        io.execute { send() }
    }

    fun flush() {
        synchronized(lock) { flushTimeline() }
        io.execute { send() }
    }

    // ---- lifecycle ----

    fun onForeground() {
        synchronized(lock) {
            if (disabled) return
            val now = clock()
            val bg = backgroundAt
            backgroundAt = null
            if (sessionStarted && bg != null && now - bg > 30_000) {
                record(Records.session(Store.uuid7(now), now, "ok", bg - (session["startedAt"] as Long)))
                newSession()
            }
            if (!sessionStarted) beginSession()
        }
        addStep(Records.step(clock(), "lifecycle", mapOf("event" to "foreground")))
        val done = synchronized(lock) { screen?.let { tracer.screen(it, clock()) } }
        done?.forEach(::enqueue)
    }

    /** Marks the current session as reaching the foreground and records `started`. Holds [lock]. */
    private fun beginSession() {
        replayDecided = false
        replaying = false
        replaySegment = 0
        replayFrames.clear()
        sessionStarted = true
        session["foreground"] = true
        store.writeJson("session.json", session)
        val now = clock()
        record(Records.session(Store.uuid7(now), now, "started", null))
    }

    fun onBackground() {
        val done = synchronized(lock) {
            if (disabled) return
            backgroundAt = clock()
            tracer.end()
        }
        done.forEach(::enqueue)
        ring.clear()
        stopProfile()
        flushReplay()
        addStep(Records.step(clock(), "lifecycle", mapOf("event" to "background")))
        flush()
    }

    // ---- records ----

    private fun addStep(step: Map<String, Any?>) = synchronized(lock) {
        if (!collecting()) return
        val json = Json.write(step)
        steps.addLast(json)
        while (steps.size > Records.MAX_STEPS) steps.removeFirst()
        pendingTimeline.add(json)
        if (pendingTimeline.size >= 10) flushTimeline()
    }

    private fun flushTimeline() {
        if (pendingTimeline.isEmpty()) return
        val lines = pendingTimeline.toList()
        pendingTimeline.clear()
        timelineLines += lines.size
        val e = epoch
        if (timelineLines > 2 * Records.MAX_STEPS) {
            val keep = steps.toList()
            timelineLines = keep.size
            io.execute { synchronized(lock) { if (e == epoch) store.rewriteTimeline(keep) } }
        } else {
            io.execute { synchronized(lock) { if (e == epoch) store.appendTimeline(lines) } }
        }
    }

    private fun enqueue(r: Map<String, Any?>) {
        val (entry, e) = synchronized(lock) {
            if (!collecting()) return
            mapOf("session" to LinkedHashMap(session), "record" to r) to epoch
        }
        io.execute {
            val count = synchronized(lock) {
                if (e != epoch) return@execute
                write(r, entry)
                ++sinceSend
            }
            if (count >= 30) send()
        }
    }

    /** Writes a record for the current session now; the caller holds [lock]. */
    private fun record(r: Map<String, Any?>) {
        if (!collecting()) return
        write(r, mapOf("session" to LinkedHashMap(session), "record" to r))
    }

    private fun write(r: Map<String, Any?>, entry: Map<String, Any?>) {
        drop("queueFull", store.enqueue(r["time"] as Long, r["id"] as String, r["kind"] as String, entry))
    }

    @Suppress("UNCHECKED_CAST")
    private fun capture(input: Records.ErrorInput, fatal: Boolean, given: MonitorScreenshot? = null, givenFrames: List<CapturedFrame>? = null) {
        // Outside the lock: native capture waits for the main thread.
        val allowed = screenshotAllowed()
        val shot = if (allowed) given ?: env.screenCapture?.let { runCatching { it.capture(Screenshots.MAX_SIDE) }.getOrNull() } else null
        val views = if (allowed) env.screenCapture?.let { runCatching { it.viewHierarchy() }.getOrNull() } else null
        val frames = if (framesAllowed()) givenFrames ?: ring.take() else emptyList<CapturedFrame>().also { ring.clear() }
        val contexts = runCatching { env.contexts(options.accessibilityContext) }.getOrDefault(emptyMap()).toMutableMap()
        if (!options.accessibilityContext) contexts.remove("accessibility")
        if (options.runtime.isNotEmpty()) contexts["runtime"] = options.runtime
        val platformState = runCatching { env.state() }.getOrDefault(emptyMap())
        synchronized(lock) {
            if (!collecting()) return
            val now = clock()
            val steps = this.steps.map { Json.parse(it) as Map<String, Any?> }
            val state = platformState + mapOf("foreground" to (sessionStarted && backgroundAt == null), "uptimeMs" to now - startedAt)
            val id = Store.uuid7(now)
            lastError = id
            var r = Records.error(id, now, input, steps, state, user, screen, now - startedAt < 5_000, contexts, extra.toMap(), views)
            tracer.current(now)?.let { t -> r = LinkedHashMap(r).also { it["trace"] = t } }
            val shotId = Store.uuid7(now)
            val member = shot?.let { Screenshots.member(shotId, it) }
            if (member != null) r = LinkedHashMap(r).also { it["screenshot"] = member }
            val framesId = Store.uuid7(now)
            val bundle = FrameRing.member(framesId, frames)
            if (bundle != null) r = LinkedHashMap(r).also { it["frames"] = bundle.first }
            val sent = files.map { Store.uuid7(now) to it }
            files.clear()
            if (sent.isNotEmpty()) {
                r = LinkedHashMap(r).also { m ->
                    m["attachments"] = sent.map { (fid, f) -> mapOf("id" to fid, "name" to f.name, "contentType" to f.contentType, "size" to f.bytes.size) }
                }
            }
            val attach = {
                if (member != null) store.addAttachment(now, shotId, id, shot.jpeg)
                if (bundle != null) store.addAttachment(now, framesId, id, bundle.second, "frames")
                sent.forEach { (fid, f) -> store.addAttachment(now, fid, id, f.bytes, "file") }
            }
            if (fatal) {
                record(r)
                attach()
                record(Records.session(Store.uuid7(now), now, "crashed", now - (session["startedAt"] as Long)))
                this.state["pendingCrash"] = true
                this.state["fatalSession"] = session["id"]
                this.state["lastErrorId"] = id
                saveState()
                store.appendTimeline(pendingTimeline.toList())
                pendingTimeline.clear()
                return
            }
            flushTimeline()
            val e = epoch
            io.execute {
                synchronized(lock) {
                    if (e == epoch) {
                        write(r, mapOf("session" to LinkedHashMap(session), "record" to r))
                        attach()
                    }
                }
                send()
            }
        }
    }

    private fun exceptions(e: Throwable): List<MonitorException> {
        val chain = ArrayList<Throwable>()
        var t: Throwable? = e
        while (t != null && chain.size < 8 && chain.none { it === t }) {
            chain.add(t)
            t = t.cause
        }
        return chain.map { MonitorException(it.javaClass.name, it.message, "jvm", it.stackTrace.map { f -> frame(f) }) }
    }

    private fun frame(f: StackTraceElement): MonitorFrame {
        val pkg = options.appPackage
        return MonitorFrame(
            function = f.methodName, file = f.fileName, module = f.className, line = f.lineNumber.toLong().takeIf { it > 0 },
            inApp = pkg != null && f.className.startsWith("$pkg."),
        )
    }

    // ---- network (on io only) ----

    private fun base(): LinkedHashMap<String, Any?> = linkedMapOf(
        "protocol" to 1L, "organizationId" to embedded.organizationId, "appId" to embedded.appId, "platform" to embedded.platform,
        "installationId" to state["installationId"],
        "sdk" to mapOf("name" to options.sdkName, "version" to options.sdkVersion, "integrations" to integrations),
    )

    /** The batch's sdk.integrations: the core's own, the platform glue's and the wrapper's, at most 32. */
    private val integrations: List<String> = (listOf("uncaughtExceptions", "sessions", "timeline") + env.integrations + options.integrations)
        .filter { INTEGRATION.matches(it) }.distinct().take(32)

    @Suppress("UNCHECKED_CAST")
    private fun token(): String? = (state["config"] as? Map<String, Any?>)?.get("token") as? String

    /**
     * Calls config when the saved answer is missing or over an hour old, or when [force]d. Unforced, it waits while a
     * delete is pending; forced, it runs even on a disabled core, for the delete's token.
     */
    private fun refreshConfig(force: Boolean) {
        val body = synchronized(lock) {
            if (!force && (disabled || state["deletePending"] != null)) return
            val fetched = state["configFetchedAt"] as? Long ?: 0L
            if (!force && answer() != null && clock() - fetched < 3_600_000) return
            base().apply {
                put("appVersion", Text.clean(env.appVersion, 64))
                put("appBuild", Text.clean(env.appBuild, 64))
                put("osVersion", Text.clean(env.osVersion, 64))
                put("token", token())
            }
        }
        val answer = try {
            http.post("${embedded.ingestUrl}/v1/monitor/config", Json.write(body).toByteArray())
        } catch (e: Exception) {
            return
        }
        if (answer.status != 200) return
        val parsed = parseConfig(answer.body) ?: return
        synchronized(lock) {
            state["config"] = parsed
            state["configFetchedAt"] = clock()
            saveState()
            apply()
        }
    }

    /** A config answer in saved form, or null when it is malformed; a malformed answer changes nothing. */
    @Suppress("UNCHECKED_CAST")
    private fun parseConfig(bytes: ByteArray): Map<String, Any?>? = try {
        val o = Json.parse(String(bytes)) as Map<String, Any?>
        val monitoring = o["monitoring"] as String
        val capture = o["capture"] as Map<String, Any?>
        val expires = o["expiresAt"] as Long
        if (monitoring !in setOf("on", "paused", "off") || 1L !in (o["protocols"] as List<Any?>)) null
        else linkedMapOf(
            "monitoring" to monitoring,
            "capture" to listOf("screenshot", "video", "taps").associateWith { capture[it] == true && embedded.capture[it] == true } +
                ("traces" to ((capture["traces"] as? Number)?.toDouble() ?: 0.0).coerceIn(0.0, 1.0)) +
                ("replays" to ((capture["replays"] as? Number)?.toDouble() ?: 0.0).coerceIn(0.0, 1.0)) +
                ("profiles" to ((capture["profiles"] as? Number)?.toDouble() ?: 0.0).coerceIn(0.0, 1.0)),
            "launchCrashWaitMs" to ((o["launchCrashWaitMs"] as? Long) ?: 0L).coerceIn(0, 2_000),
            "token" to o["token"] as? String,
            "expiresAt" to minOf(expires, clock() + 7 * 86_400_000L),
        )
    } catch (e: Exception) {
        null
    }

    /** Applies the current state: off deletes everything held, on installs the handler. Holds [lock]. */
    private fun apply() {
        if (disabled) return
        when (monitoring()) {
            "off" -> wipe()
            "on" -> installHandler()
        }
    }

    private fun canSend() = !disabled && monitoring() == "on" && consent() == Consent.GRANTED &&
        clock() >= (state["notBefore"] as? Long ?: 0L)

    /**
     * Sends a pending delete (monitor-v1, "delete"); true when none is left, so records may follow. Without a token,
     * or after a 401, it calls config for the old installation first, then tries once more.
     */
    @Suppress("UNCHECKED_CAST")
    private fun sendDelete(): Boolean {
        for (attempt in 0..1) {
            val pending = synchronized(lock) {
                val p = state["deletePending"] as? Map<String, Any?> ?: return true
                if (clock() < (state["notBefore"] as? Long ?: 0L)) return false
                p
            }
            val token = pending["token"] as? String ?: run {
                refreshConfig(true)
                synchronized(lock) { token()?.also { state["deletePending"] = pending + ("token" to it); saveState() } }
            }
            val answer = if (token == null) null else try {
                val body = base().apply {
                    put("installationId", pending["installationId"])
                    put("token", token)
                }
                http.post("${embedded.ingestUrl}/v1/monitor/delete", Json.write(body).toByteArray())
            } catch (e: Exception) {
                null
            }
            val status = answer?.status ?: 0
            synchronized(lock) {
                when {
                    // A 400 can never succeed; holding it would stop monitoring for good.
                    status == 202 || status == 400 -> forgetInstallation()
                    status == 401 && attempt == 0 && token != null -> {
                        state["deletePending"] = pending - "token"
                        (state["config"] as? Map<String, Any?>)?.let { state["config"] = it - "token" }
                        saveState()
                        null
                    }
                    else -> {
                        backoff(answer)
                        saveState()
                        return false
                    }
                }
            } ?: continue
            refreshConfig(false)
            return true
        }
        return false
    }

    /** A delete was accepted: a new installation ID, no saved answer or token, nothing pending. Holds [lock]. */
    private fun forgetInstallation() {
        state["installationId"] = Store.installationId()
        listOf("config", "configFetchedAt", "deletePending", "notBefore").forEach { state.remove(it) }
        failures = 0
        saveState()
        apply()
    }

    /** Sends batches until the queue is empty or a send fails, then waiting screenshots; a pending delete goes first. */
    private fun send() {
        if (!sendDelete()) return
        if (sendRecords()) sendAttachments()
    }

    /** True when the queue was emptied. */
    private fun sendRecords(): Boolean {
        repeat(20) {
            val batch = synchronized(lock) {
                sinceSend = 0
                if (!canSend()) return false
                build() ?: return true
            }
            val answer = try {
                http.post("${embedded.ingestUrl}/v1/monitor/records", batch.body)
            } catch (e: Exception) {
                null
            }
            val again = synchronized(lock) { settle(batch, answer) }
            if (!again) return false
        }
        return false
    }

    /**
     * Uploads screenshots whose records were accepted (monitor-v1, "attachments"), oldest first. A final answer
     * deletes the file; a 401 asks config for a token; anything else waits for the next send.
     */
    private fun sendAttachments() {
        for (name in synchronized(lock) { store.attachmentNames() }) {
            val ext = name.substringAfterLast('.')
            val (time, id, recordId) = name.substringBeforeLast('.').split("-", limit = 2).let { p ->
                val rest = p.getOrNull(1) ?: ""
                Triple(p[0].toLongOrNull() ?: 0L, rest.take(36), rest.drop(37))
            }
            val token = synchronized(lock) {
                if (!canSend()) return
                if (time < clock() - 7 * 86_400_000L) {
                    store.removeAttachment(name)
                    null
                } else if (store.queueNames().any { it.contains(recordId) }) {
                    null
                } else {
                    token() ?: return
                }
            } ?: continue
            val jpeg = store.readAttachment(name)
            val answer = if (jpeg == null) null else try {
                http.upload("${embedded.ingestUrl}/v1/monitor/attachments/$id", jpeg, token, Exits.CONTENT_TYPES[ext] ?: when (ext) {
                    "frames" -> FRAMES_TYPE
                    "file" -> FILE_TYPE
                    "replay" -> REPLAY_TYPE
                    else -> "image/jpeg"
                })
            } catch (e: Exception) {
                null
            }
            synchronized(lock) {
                when (if (jpeg == null) 400 else answer?.status ?: 0) {
                    202, 400, 404, 409, 413 -> store.removeAttachment(name)
                    401 -> {
                        io.execute { refreshConfig(true) }
                        return
                    }
                    else -> {
                        backoff(answer)
                        saveState()
                        return
                    }
                }
            }
        }
    }

    private class Batch(val body: ByteArray, val names: List<String>, val dropped: Map<String, Long>)

    /** The oldest records that fit in one request, deleting expired ones on the way. Holds [lock]. */
    @Suppress("UNCHECKED_CAST")
    private fun build(): Batch? {
        val now = clock()
        val sessions = ArrayList<Map<String, Any?>>()
        val records = ArrayList<Map<String, Any?>>()
        val names = ArrayList<String>()
        val dropped = (state["dropped"] as? Map<String, Any?>).orEmpty().mapValues { it.value as Long }.filterValues { it > 0 }
        val head = base().apply {
            put("batchId", Store.uuid7(now))
            put("token", token())
            put("sentAt", now)
            put("device", (env.device + ("osVersion" to env.osVersion)).mapValues { (_, v) -> if (v is String) Text.clean(v, 64) else v })
            if (dropped.isNotEmpty()) put("dropped", dropped)
        }
        var size = Text.utf8Length(Json.write(head)) + 64
        var expired = 0
        for (name in store.queueNames()) {
            if (records.size == 100) break
            val entry = store.readEntry(name)
            val record = entry?.get("record") as? Map<String, Any?>
            val s = entry?.get("session") as? Map<String, Any?>
            if (record == null || s == null || (record["time"] as? Long ?: 0L) < now - 7 * 86_400_000L) {
                store.remove(name)
                if (record != null) expired++
                continue
            }
            var index = sessions.indexOfFirst { it["id"] == s["id"] }
            if (index < 0 && sessions.size == 16) break
            val add = if (index < 0) Text.utf8Length(Json.write(s)) + 1 else 0
            val r = LinkedHashMap(record).also { it["session"] = (if (index < 0) sessions.size else index).toLong() }
            val rs = Text.utf8Length(Json.write(r)) + 1
            if (size + add + rs > 262_144) break
            if (index < 0) {
                index = sessions.size
                sessions.add(s)
            } else if (s["foreground"] == true) {
                sessions[index] = s
            }
            size += add + rs
            records.add(r)
            names.add(name)
        }
        drop("expired", expired)
        if (records.isEmpty()) return null
        head["sessions"] = sessions
        head["records"] = records
        return Batch(Json.write(head).toByteArray(), names, dropped)
    }

    /** Applies a records answer; true when another batch may follow. Holds [lock]. */
    @Suppress("UNCHECKED_CAST")
    private fun settle(batch: Batch, answer: HttpAnswer?): Boolean {
        val status = answer?.status ?: 0
        when {
            status == 202 || status == 400 || status == 413 -> {
                batch.names.forEach { store.remove(it) }
                failures = 0
                state.remove("notBefore")
                if (status == 202) {
                    val d = LinkedHashMap(state["dropped"] as? Map<String, Any?> ?: emptyMap())
                    for ((k, v) in batch.dropped) d[k] = ((d[k] as? Long ?: 0L) - v).coerceAtLeast(0)
                    state["dropped"] = d.filterValues { it != 0L }
                    if (store.queueNames().none { it.endsWith("-e.json") }) state.remove("pendingCrash")
                    reportedState(answer!!.body)
                }
                saveState()
                return true
            }
            else -> backoff(answer)
        }
        saveState()
        return false
    }

    /** After a failed call: `Retry-After` for a 429, else 30 s doubling to an hour. Holds [lock]. */
    private fun backoff(answer: HttpAnswer?) {
        if (answer?.status == 429) {
            state["notBefore"] = clock() + 1_000 * (answer.retryAfterSeconds ?: 60L).coerceIn(1, 3_600)
        } else {
            state["notBefore"] = clock() + minOf(3_600_000L, 30_000L shl minOf(failures, 7))
            failures++
        }
    }

    /** A records answer's monitoring state is saved like config's; a change asks config again. Holds [lock]. */
    @Suppress("UNCHECKED_CAST")
    private fun reportedState(body: ByteArray) {
        val m = try {
            (Json.parse(String(body)) as Map<String, Any?>)["monitoring"] as? String
        } catch (e: Exception) {
            null
        }
        if (m == null || m !in setOf("on", "paused", "off") || m == monitoring()) return
        val saved = LinkedHashMap(answer() ?: mapOf("capture" to emptyMap<String, Any?>(), "launchCrashWaitMs" to 0L, "expiresAt" to clock() + 3_600_000L))
        saved["monitoring"] = m
        state["config"] = saved
        state["configFetchedAt"] = 0L
        apply()
        io.execute { refreshConfig(true) }
    }

    /** Waits until queued work is done; for tests. */
    fun drain() {
        repeat(3) { io.submit {}.get(10, TimeUnit.SECONDS) }
    }

    @Suppress("UNCHECKED_CAST")
    fun debugState(): Map<String, Any?> = synchronized(lock) { LinkedHashMap(state) + ("queue" to store.queueCount) + ("session" to session) }
}

/**
 * React Native ends the process for a fatal JavaScript error by throwing this on a JVM thread. The wrapper has
 * already reported the JavaScript error, so the JVM handler leaves it out (monitor-v1 "Grouping", the duplicate rule).
 */
internal const val REACT_JS_EXCEPTION = "com.facebook.react.common.JavascriptException"

/** The content type of a replay segment's upload, in the frames format (ADR-0056). */
internal const val REPLAY_TYPE = "application/vnd.patchpilot.replay"

/** How many segments one session's replay sends: 30 minutes. */
internal const val MAX_REPLAY_SEGMENTS = 60

/** How many metric records a core sends a minute (ADR-0053 §2). */
internal const val MAX_METRICS_PER_MINUTE = 120

/** The content type of an app's file upload (monitor-v1 "Error", `attachments`). */
internal const val FILE_TYPE = "application/vnd.patchpilot.file"

/** What a file the app attaches may be. */
internal val FILE_TYPES = setOf("text/plain", "application/json", "image/png", "image/jpeg")
internal const val MAX_FILES = 3
internal const val MAX_FILE_BYTES = 256 * 1024

/** A file waiting for the next error. */
internal class AppFile(val name: String, val bytes: ByteArray, val contentType: String)

/** The content type of a frames bundle upload (monitor-v1, "Frames"). */
internal const val FRAMES_TYPE = "application/vnd.patchpilot.frames"

/** An integration name the server keeps (monitor-v1, "records"). */
private val INTEGRATION = Regex("^[A-Za-z][A-Za-z0-9]{0,39}$")
