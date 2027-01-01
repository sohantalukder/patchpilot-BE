package dev.patchpilot.rn.monitor

import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReadableArray
import com.facebook.react.bridge.ReadableMap
import com.facebook.react.module.annotations.ReactModule
import dev.patchpilot.monitor.Consent
import dev.patchpilot.monitor.MonitorException
import dev.patchpilot.monitor.MonitorFrame
import dev.patchpilot.monitor.MonitorOptions
import dev.patchpilot.monitor.PatchPilotMonitor
import dev.patchpilot.monitor.Severity
import dev.patchpilot.monitor.setActivity
import dev.patchpilot.monitor.start

/** Forwards the TurboModule to the PatchPilot Kotlin monitor core; redaction and limits happen there. */
@ReactModule(name = PatchPilotMonitorModule.NAME)
class PatchPilotMonitorModule(private val context: ReactApplicationContext) : NativePatchPilotMonitorSpec(context) {
    companion object {
        const val NAME = "PatchPilotMonitor"

        @Volatile private var started: Boolean? = null
    }

    override fun getName() = NAME

    /**
     * Once per process: a reloaded React instance must not register the activity callbacks again.
     *
     * A first start also names the session's code ([BundleCode]) on a worker thread and resolves once that is saved.
     */
    override fun start(sendDebug: Boolean, sdkVersion: String, accessibilityContext: Boolean, integrations: ReadableArray, runtime: ReadableMap, promise: Promise) {
        var first = false
        val active = synchronized(Companion) {
            started ?: PatchPilotMonitor.start(
                context.applicationContext,
                MonitorOptions(
                    sendDebug, context.packageName, sdkName = "react-native", sdkVersion = sdkVersion, accessibilityContext = accessibilityContext,
                    integrations = (0 until integrations.size()).mapNotNull { integrations.getString(it) },
                    runtime = runtime.toHashMap().mapNotNull { (k, v) -> (v as? String)?.let { k to it } }.toMap(),
                ),
            ).also { started = it; first = true }
        }
        if (!(active && first)) return promise.resolve(active)
        Thread({
            runCatching { BundleCode.of(context.applicationContext) }.getOrNull()?.let { PatchPilotMonitor.setCode(it.first, it.second) }
            promise.resolve(true)
        }, "PatchPilotMonitorCode").start()
    }

    override fun setConsent(consent: String) {
        Consent.entries.firstOrNull { it.name.equals(consent, ignoreCase = true) }?.let { PatchPilotMonitor.setConsent(it) }
    }

    override fun log(severity: String, body: String, attributes: ReadableMap) {
        val s = Severity.entries.firstOrNull { it.name.equals(severity, ignoreCase = true) } ?: return
        PatchPilotMonitor.log(s, body, attributes.toHashMap())
    }

    override fun addStep(body: String) = PatchPilotMonitor.addStep(body)

    override fun captureMessage(message: String, level: String) = PatchPilotMonitor.captureMessage(message, level)

    override fun captureFeedback(message: String, name: String?, email: String?, errorId: String?) =
        PatchPilotMonitor.captureFeedback(message, name, email, errorId)

    override fun lastErrorId(): String? = PatchPilotMonitor.lastErrorId()

    override fun metric(type: String, name: String, value: Double, unit: String?, tags: ReadableMap) {
        val t = tags.toHashMap().mapNotNull { (k, v) -> (v as? String)?.let { k to it } }.toMap()
        when (type) {
            "counter" -> PatchPilotMonitor.increment(name, value, t)
            "distribution" -> PatchPilotMonitor.distribution(name, value, unit, t)
            else -> PatchPilotMonitor.gauge(name, value, unit, t)
        }
    }

    override fun addAttachment(name: String, base64: String, contentType: String): Boolean {
        val bytes = runCatching { android.util.Base64.decode(base64, android.util.Base64.DEFAULT) }.getOrNull() ?: return false
        return PatchPilotMonitor.addAttachment(name, bytes, contentType)
    }

    override fun setExtra(key: String, value: com.facebook.react.bridge.Dynamic) = PatchPilotMonitor.setExtra(key, when (value.type) {
        com.facebook.react.bridge.ReadableType.String -> value.asString()
        com.facebook.react.bridge.ReadableType.Number -> value.asDouble()
        com.facebook.react.bridge.ReadableType.Boolean -> value.asBoolean()
        else -> null
    })

    override fun addScreen(name: String) = PatchPilotMonitor.addScreen(name)

    override fun addTap(target: String?) = PatchPilotMonitor.addTap(target)

    override fun recordHttp(method: String, host: String?, path: String, status: Double, startMs: Double, durationMs: Double, failure: String?) =
        PatchPilotMonitor.recordHttp(method, host, path, status.toInt().takeIf { it >= 0 }, startMs.toLong(), durationMs.toLong(), failure)

    /** Synchronous on the JavaScript thread: with [fatal] the core writes the error and the crashed session before returning. */
    override fun captureException(exceptions: ReadableArray, handled: Boolean, mechanism: String, rawTrace: String?, fatal: Boolean): Boolean {
        val list = (0 until exceptions.size()).mapNotNull { i ->
            exceptions.getMap(i)?.let {
                MonitorException(it.getString("type") ?: "Error", it.getString("message"), it.getString("language") ?: "javascript", frames(it.getArray("frames")))
            }
        }
        PatchPilotMonitor.captureException(list, handled, mechanism, rawTrace, fatal)
        return true
    }

    private fun frames(array: ReadableArray?) = (0 until (array?.size() ?: 0)).mapNotNull { i ->
        array?.getMap(i)?.let {
            MonitorFrame(
                function = if (it.hasKey("function")) it.getString("function") else null,
                file = if (it.hasKey("file")) it.getString("file") else null,
                line = if (it.hasKey("line")) it.getDouble("line").toLong() else null,
                column = if (it.hasKey("column")) it.getDouble("column").toLong() else null,
                inApp = it.hasKey("inApp") && it.getBoolean("inApp"),
            )
        }
    }

    override fun setUser(id: String?) = PatchPilotMonitor.setUser(id)

    override fun sendTestError() = PatchPilotMonitor.sendTestError()

    override fun flush() = PatchPilotMonitor.flush()

    override fun deleteData() = PatchPilotMonitor.deleteData()

    /** The module starts after the first activity resumed, so it hands the core the one on screen. */
    override fun setCapture(on: Boolean) {
        if (on) context.currentActivity?.let { PatchPilotMonitor.setActivity(it) }
        if (on) PatchPilotMonitor.startCapture() else PatchPilotMonitor.stopCapture()
    }
}
