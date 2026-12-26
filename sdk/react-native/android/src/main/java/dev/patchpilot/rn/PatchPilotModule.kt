package dev.patchpilot.rn

import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.WritableMap
import com.facebook.react.module.annotations.ReactModule

/** The TurboModule JavaScript talks to: check, status, health, the telemetry switch and store prompts; nothing else. */
@ReactModule(name = PatchPilotModule.NAME)
class PatchPilotModule(private val context: ReactApplicationContext) : NativePatchPilotSpec(context) {
    companion object {
        const val NAME = "PatchPilot"
    }

    private val store = Store(context)

    override fun getName() = NAME

    override fun check(promise: Promise) {
        PatchPilot.check(context.applicationContext) { r ->
            promise.resolve(Arguments.createMap().apply {
                putString("status", r.status)
                putString("updateId", r.updateId)
                putString("error", r.error)
            })
        }
    }

    override fun getStatus(promise: Promise) {
        try {
            promise.resolve(toMap(PatchPilot.status(context.applicationContext)))
        } catch (e: Exception) {
            promise.reject("status_failed", "Couldn't read the update state.")
        }
    }

    override fun markHealthy() = PatchPilot.markHealthy(context.applicationContext)

    override fun setTelemetryEnabled(enabled: Boolean) = PatchPilot.setTelemetry(context.applicationContext, enabled)

    override fun checkStoreUpdate(promise: Promise) = store.check(promise)

    override fun startStoreUpdate(type: String, promise: Promise) = store.start(type, promise)

    override fun completeStoreUpdate(promise: Promise) = store.complete(promise)

    /** The Play listing; the App Store ID is for iOS. */
    override fun openStore(appStoreId: String?, promise: Promise) = store.open(promise)

    private fun toMap(m: Map<String, Any?>): WritableMap = Arguments.createMap().apply {
        for ((k, v) in m) {
            when (v) {
                null -> putNull(k)
                is String -> putString(k, v)
                is Long -> putDouble(k, v.toDouble())
                is Int -> putInt(k, v)
                is Boolean -> putBoolean(k, v)
                is List<*> -> putArray(k, Arguments.createArray().apply { v.forEach { pushString(it as String) } })
            }
        }
    }
}
