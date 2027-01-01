package dev.patchpilot.monitor

import java.util.concurrent.Executors

/**
 * App monitoring for Android and JVM apps (ADR-0036, docs/spec/monitor-v1.md). On Android call
 * `PatchPilotMonitor.start(context)`; elsewhere pass a [MonitorEnvironment]. Every call before a successful start,
 * or after the core disabled itself, does nothing.
 */
public object PatchPilotMonitor {
    public const val VERSION: String = "0.1.0"

    @Volatile
    private var core: Core? = null

    /**
     * Starts the core once. False when the embedded file is missing or invalid, when this is a debug build without
     * [MonitorOptions.sendDebug], or when the last three starts of this app version died during start-up.
     */
    @JvmStatic
    @JvmOverloads
    public fun start(env: MonitorEnvironment, options: MonitorOptions = MonitorOptions(), http: MonitorHttp? = null): Boolean =
        synchronized(this) {
            core?.let { return it.active }
            val embedded = env.embeddedJson?.let { Embedded.parse(it) } ?: return false
            val c = Core(env, embedded, options, http ?: UrlConnectionHttp, Executors.newSingleThreadExecutor { r ->
                Thread(r, "patchpilot-monitor").apply { isDaemon = true }
            })
            core = c
            c.start()
            c.active
        }

    @JvmStatic public fun setConsent(consent: Consent): Unit = core?.setConsent(consent) ?: Unit

    @JvmStatic
    @JvmOverloads
    public fun log(severity: Severity, body: String, attributes: Map<String, Any?> = emptyMap()): Unit =
        core?.log(severity, body, attributes) ?: Unit

    @JvmStatic public fun addStep(body: String): Unit = core?.addStep(body) ?: Unit

    @JvmStatic public fun addScreen(name: String): Unit = core?.addScreen(name) ?: Unit

    /** A tap on [target] (a label, never typed text): a `tap` step when the taps option is on, and a `ui.action` span. */
    @JvmStatic public fun addTap(target: String?): Unit = core?.addTap(target) ?: Unit

    /**
     * A finished HTTP call for tracing (ADR-0045). [path] is the URL path; its query and fragment are removed.
     * [status] is null when no response came; [failure] is then "cancelled", "timeout" or another reason.
     */
    @JvmStatic
    @JvmOverloads
    public fun recordHttp(method: String, host: String?, path: String, status: Int?, startMs: Long, durationMs: Long, failure: String? = null): Unit =
        core?.recordHttp(method, host, path, status, failure, startMs, durationMs) ?: Unit

    /** An orientation or device step from the platform glue (monitor-v1, "Error", steps). */
    internal fun event(type: String, member: String, value: String, level: String?): Unit = core?.addEvent(type, member, value, level) ?: Unit

    /** A handled error with its causes. */
    @JvmStatic public fun captureError(error: Throwable): Unit = core?.captureError(error) ?: Unit

    /**
     * For wrappers: an error already in protocol form. With [fatal] the error and a `crashed` session record are on
     * disk when this returns.
     */
    @JvmStatic
    @JvmOverloads
    public fun captureException(
        exceptions: List<MonitorException>, handled: Boolean, mechanism: String, rawTrace: String? = null, fatal: Boolean = false,
        screenshot: MonitorScreenshot? = null, frames: List<CapturedFrame>? = null,
    ): Unit = core?.captureException(Records.ErrorInput(exceptions, handled, mechanism, rawTrace), fatal, screenshot, frames) ?: Unit

    /**
     * Allows a masked screenshot with each error from now on, within what the build, the console and consent allow
     * (monitor-v1, "Screenshots"). Off at start. Show the user that the screen may be captured.
     */
    @JvmStatic public fun startCapture(): Unit = core?.setCapturing(true) ?: Unit

    @JvmStatic public fun stopCapture(): Unit = core?.setCapturing(false) ?: Unit

    /** For wrappers that capture themselves: whether an error may carry a screenshot now. */
    @JvmStatic public fun captureAllowed(): Boolean = core?.screenshotAllowed() ?: false

    /** For wrappers that keep their own frame ring: whether it may run now. */
    @JvmStatic public fun framesAllowed(): Boolean = core?.framesAllowed() ?: false

    /** Errors carry this ID (stored hashed by the server) until it is set to null. */
    @JvmStatic public fun setUser(id: String?): Unit = core?.setUser(id) ?: Unit

    /** Sends [message] at [level] (`debug`, `info`, `warning`, `error` or `fatal`) as an issue grouped by its text. */
    @JvmStatic @JvmOverloads public fun captureMessage(message: String, level: String = "info"): Unit = core?.captureMessage(message, level) ?: Unit

    /**
     * Attaches a file to the next error: text/plain, application/json, image/png or image/jpeg, at most 256 KiB, at most 3
     * files. Returns false when it was not kept. Reading it in the console needs the sensitive-data permission.
     */
    @JvmStatic public fun addAttachment(name: String, bytes: ByteArray, contentType: String): Boolean = core?.addAttachment(name, bytes, contentType) ?: false

    /**
     * Sends what the user wrote: [message], and the [name] and [email] they chose to give. Pass [errorId] ([lastErrorId]
     * in a crash dialog) when it is about an error.
     */
    @JvmStatic @JvmOverloads public fun captureFeedback(message: String, name: String? = null, email: String? = null, errorId: String? = null): Unit =
        core?.captureFeedback(message, name, email, errorId) ?: Unit

    /** The last error's ID, kept across a crash, for a feedback dialog about it. */
    @JvmStatic public fun lastErrorId(): String? = core?.lastErrorId()

    /** For wrappers: whether this session is being recorded for replay, so they send their frames (ADR-0056). */
    @JvmStatic public fun replayActive(): Boolean = core?.replayActive() ?: false

    /** For wrappers: a masked frame for the session replay, from [screenshotOf]. */
    @JvmStatic public fun addReplayFrame(image: MonitorScreenshot): Unit = core?.addReplayFrame(image) ?: Unit

    /** Adds [value] (1 by default) to the counter [name], e.g. `cart.items_added`. */
    @JvmStatic @JvmOverloads public fun increment(name: String, value: Double = 1.0, tags: Map<String, String> = emptyMap()): Unit =
        core?.metric("counter", name, value, null, tags) ?: Unit

    /** Records one measured [value] of [name], e.g. a duration in `ms`; Explore shows its percentiles. */
    @JvmStatic @JvmOverloads public fun distribution(name: String, value: Double, unit: String? = null, tags: Map<String, String> = emptyMap()): Unit =
        core?.metric("distribution", name, value, unit, tags) ?: Unit

    /** Records the current level of [name], e.g. a cache size in `mb`; Explore shows its last value. */
    @JvmStatic @JvmOverloads public fun gauge(name: String, value: Double, unit: String? = null, tags: Map<String, String> = emptyMap()): Unit =
        core?.metric("gauge", name, value, unit, tags) ?: Unit

    /** Sets extra data sent with each error: text, a number or a boolean; null removes the key. At most 20 keys. */
    @JvmStatic public fun setExtra(key: String, value: Any?): Unit = core?.setExtra(key, value) ?: Unit

    /** Frames drawn since the last call while the current screen showed: all, slow and frozen (ADR-0050 §2). */
    @JvmStatic public fun recordFrames(total: Long, slow: Long, frozen: Long): Unit = core?.recordFrames(total, slow, frozen) ?: Unit

    /** An app start from [startMs] (milliseconds since the epoch) lasting [durationMs]; [cold] for a new process. */
    @JvmStatic public fun recordAppStart(cold: Boolean, startMs: Long, durationMs: Long): Unit = core?.recordAppStart(cold, startMs, durationMs) ?: Unit

    /** The code the current session runs: the OTA update and bundle digest (React Native) or the Dart build ID. */
    @JvmStatic
    @JvmOverloads
    public fun setCode(updateId: String? = null, bundleDigest: String? = null, dartBuildId: String? = null): Unit =
        core?.setCode(updateId, bundleDigest, dartBuildId) ?: Unit

    /** A handled `PatchPilotTestError`, sent at once, for the console's setup checklist. */
    @JvmStatic public fun sendTestError(): Unit = core?.sendTestError() ?: Unit

    /**
     * Deletes everything held on the device at once and asks the server to delete this installation's logs, sessions
     * and kept errors. Works in every consent and monitoring state. Once the server accepts, the device gets a new
     * installation ID; records collected meanwhile wait for that.
     */
    @JvmStatic public fun deleteData(): Unit = core?.deleteData() ?: Unit

    @JvmStatic public fun flush(): Unit = core?.flush() ?: Unit

    /** Platform glue: the app came to the foreground or went to the background. */
    @JvmStatic public fun onForeground(): Unit = core?.onForeground() ?: Unit

    @JvmStatic public fun onBackground(): Unit = core?.onBackground() ?: Unit
}
