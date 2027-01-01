package dev.patchpilot.patchpilot_monitor

import android.content.Context
import dev.patchpilot.monitor.CapturedFrame
import dev.patchpilot.monitor.Consent
import dev.patchpilot.monitor.MonitorException
import dev.patchpilot.monitor.MonitorFrame
import dev.patchpilot.monitor.MonitorMask
import dev.patchpilot.monitor.MonitorOptions
import dev.patchpilot.monitor.PatchPilotMonitor
import dev.patchpilot.monitor.Severity
import dev.patchpilot.monitor.screenshotOf
import dev.patchpilot.monitor.start
import io.flutter.embedding.engine.plugins.FlutterPlugin

/** Forwards the Pigeon host API to the PatchPilot Kotlin monitor core; redaction, storage and sending happen there. */
class PatchPilotMonitorPlugin : FlutterPlugin, PatchPilotMonitorHostApi {
    private lateinit var context: Context

    override fun onAttachedToEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        context = binding.applicationContext
        PatchPilotMonitorHostApi.setUp(binding.binaryMessenger, this)
    }

    override fun onDetachedFromEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        PatchPilotMonitorHostApi.setUp(binding.binaryMessenger, null)
    }

    /** Runs on the main thread, where the core registers its activity callbacks. The core starts once per process. */
    override fun start(
        sendDebug: Boolean, debugBuild: Boolean, sdkVersion: String, accessibilityContext: Boolean, integrations: List<String>, runtime: Map<String, String>,
    ): Boolean = PatchPilotMonitor.start(
        context,
        MonitorOptions(sendDebug, context.packageName, "flutter", sdkVersion, nativeScreenshots = false, nativeFrames = false,
            accessibilityContext = accessibilityContext, integrations = integrations, runtime = runtime),
    )

    override fun setConsent(consent: String) = PatchPilotMonitor.setConsent(Consent.valueOf(consent.uppercase()))

    override fun log(severity: String, body: String, attributes: Map<String, Any?>) =
        PatchPilotMonitor.log(Severity.valueOf(severity.uppercase()), body, attributes)

    override fun addStep(body: String) = PatchPilotMonitor.addStep(body)

    override fun addScreen(name: String) = PatchPilotMonitor.addScreen(name)

    override fun addTap(target: String?) = PatchPilotMonitor.addTap(target)

    override fun recordFrames(total: Long, slow: Long, frozen: Long) = PatchPilotMonitor.recordFrames(total, slow, frozen)

    override fun captureMessage(message: String, level: String) = PatchPilotMonitor.captureMessage(message, level)

    override fun setExtra(key: String, value: Any?) = PatchPilotMonitor.setExtra(key, value)

    override fun metric(type: String, name: String, value: Double, unit: String?, tags: Map<String, String>) = when (type) {
        "counter" -> PatchPilotMonitor.increment(name, value, tags)
        "distribution" -> PatchPilotMonitor.distribution(name, value, unit, tags)
        else -> PatchPilotMonitor.gauge(name, value, unit, tags)
    }

    override fun captureFeedback(message: String, name: String?, email: String?, errorId: String?) =
        PatchPilotMonitor.captureFeedback(message, name, email, errorId)

    override fun lastErrorId(): String? = PatchPilotMonitor.lastErrorId()

    override fun replayActive(): Boolean = PatchPilotMonitor.replayActive()

    override fun addReplayFrame(png: ByteArray) {
        PatchPilotMonitor.screenshotOf(png, emptyList(), FRAME_SIDE)?.let { PatchPilotMonitor.addReplayFrame(it) }
    }

    override fun addAttachment(name: String, bytes: ByteArray, contentType: String): Boolean = PatchPilotMonitor.addAttachment(name, bytes, contentType)

    override fun recordHttp(method: String, host: String?, path: String, status: Long?, startMs: Long, durationMs: Long, failure: String?) =
        PatchPilotMonitor.recordHttp(method, host, path, status?.toInt(), startMs, durationMs, failure)

    override fun captureError(
        type: String, message: String, frames: List<DartFrame>, handled: Boolean, mechanism: String, rawTrace: String?,
        fatal: Boolean, screenshot: ScreenshotMessage?, ring: List<FrameMessage>?,
    ) = PatchPilotMonitor.captureException(
        listOf(MonitorException(type, message, "dart", frames.map { MonitorFrame(it.function, it.file, null, it.line, it.column, it.inApp) })),
        handled, mechanism, rawTrace, fatal,
        screenshot?.let { s -> PatchPilotMonitor.screenshotOf(s.png, s.masks.map { MonitorMask(it.x.toInt(), it.y.toInt(), it.w.toInt(), it.h.toInt(), it.kind) }) },
        ring?.mapNotNull { f -> PatchPilotMonitor.screenshotOf(f.png, emptyList(), FRAME_SIDE)?.let { CapturedFrame(f.msBefore, it) } },
    )

    override fun setCapture(on: Boolean) = if (on) PatchPilotMonitor.startCapture() else PatchPilotMonitor.stopCapture()

    override fun captureAllowed(): Boolean = PatchPilotMonitor.captureAllowed()

    override fun framesAllowed(): Boolean = PatchPilotMonitor.framesAllowed()

    private companion object {
        const val FRAME_SIDE = 480
    }

    override fun setUser(id: String?) = PatchPilotMonitor.setUser(id)

    override fun setCode(dartBuildId: String) = PatchPilotMonitor.setCode(dartBuildId = dartBuildId)

    override fun sendTestError() = PatchPilotMonitor.sendTestError()

    override fun flush() = PatchPilotMonitor.flush()

    override fun deleteData() = PatchPilotMonitor.deleteData()
}
