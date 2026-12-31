package dev.patchpilot.rn.monitor

import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReadableArray
import com.facebook.react.bridge.ReadableMap
import com.facebook.react.module.annotations.ReactModule
import dev.patchpilot.monitor.Consent
import dev.patchpilot.monitor.MonitorException
import dev.patchpilot.monitor.MonitorOptions
import dev.patchpilot.monitor.PatchPilotMonitor
import dev.patchpilot.monitor.Severity
import dev.patchpilot.monitor.start

/** Forwards the TurboModule to the PatchPilot Kotlin monitor core; redaction and limits happen there. */
@ReactModule(name = PatchPilotMonitorModule.NAME)
class PatchPilotMonitorModule(private val context: ReactApplicationContext) : NativePatchPilotMonitorSpec(context) {
    companion object {
        const val NAME = "PatchPilotMonitor"

        @Volatile private var started: Boolean? = null
    }

    override fun getName() = NAME

    /** Once per process: a reloaded React instance must not register the activity callbacks again. */
    override fun start(sendDebug: Boolean, sdkVersion: String, promise: Promise) {
        val active = synchronized(Companion) {
            started ?: PatchPilotMonitor.start(
                context.applicationContext,
                MonitorOptions(sendDebug, context.packageName, sdkName = "react-native", sdkVersion = sdkVersion),
            ).also { started = it }
        }
        promise.resolve(active)
    }

    override fun setConsent(consent: String) {
        Consent.entries.firstOrNull { it.name.equals(consent, ignoreCase = true) }?.let { PatchPilotMonitor.setConsent(it) }
    }

    override fun log(severity: String, body: String, attributes: ReadableMap) {
        val s = Severity.entries.firstOrNull { it.name.equals(severity, ignoreCase = true) } ?: return
        PatchPilotMonitor.log(s, body, attributes.toHashMap())
    }

    override fun addStep(body: String) = PatchPilotMonitor.addStep(body)

    override fun addScreen(name: String) = PatchPilotMonitor.addScreen(name)

    override fun captureException(exceptions: ReadableArray, handled: Boolean, mechanism: String, rawTrace: String?) {
        val list = (0 until exceptions.size()).mapNotNull { i ->
            exceptions.getMap(i)?.let { MonitorException(it.getString("type") ?: "Error", it.getString("message"), it.getString("language") ?: "javascript") }
        }
        PatchPilotMonitor.captureException(list, handled, mechanism, rawTrace)
    }

    override fun setUser(id: String?) = PatchPilotMonitor.setUser(id)

    override fun sendTestError() = PatchPilotMonitor.sendTestError()

    override fun flush() = PatchPilotMonitor.flush()
}
