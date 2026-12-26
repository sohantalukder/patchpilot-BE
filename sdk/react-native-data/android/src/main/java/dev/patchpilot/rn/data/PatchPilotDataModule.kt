package dev.patchpilot.rn.data

import android.content.Context
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReadableMap
import com.facebook.react.module.annotations.ReactModule
import dev.patchpilot.data.BoolValue
import dev.patchpilot.data.DoubleValue
import dev.patchpilot.data.IntValue
import dev.patchpilot.data.JsonValue
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.StringValue
import dev.patchpilot.data.create
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/** Forwards the TurboModule to the PatchPilot Kotlin data SDK; all verification happens there. */
@ReactModule(name = PatchPilotDataModule.NAME)
class PatchPilotDataModule(private val context: ReactApplicationContext) : NativePatchPilotDataSpec(context) {
    companion object {
        const val NAME = "PatchPilotData"

        @Volatile private var instance: PatchPilotData? = null

        /** One SDK per process: it owns its state directory, and a reloaded React instance shares it. */
        private fun shared(context: Context): PatchPilotData =
            instance ?: synchronized(this) { instance ?: PatchPilotData.create(context).also { instance = it } }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var watching = false

    override fun getName() = NAME

    /** Runs body off the JS thread; a failure (for example a missing embedded file) rejects instead of crashing. */
    private fun answer(promise: Promise, body: suspend (PatchPilotData) -> Any?) {
        scope.launch {
            try {
                val data = shared(context.applicationContext)
                watch(data)
                promise.resolve(body(data))
            } catch (e: Exception) {
                promise.reject("patchpilot_data", e.message ?: e.toString(), e)
            }
        }
    }

    /** Emits onChange for every switch after the first call, while this module lives. */
    @Synchronized
    private fun watch(data: PatchPilotData) {
        if (watching) return
        watching = true
        scope.launch {
            var first = true
            data.changes.collect { s ->
                if (!first) emitOnChange(Arguments.createMap().apply { putString("revisionId", s.revisionId) })
                first = false
            }
        }
    }

    /** One read from one snapshot, so a refresh between calls can't mix revisions. */
    private fun value(data: PatchPilotData, key: String) = data.changes.value.value(key)

    override fun getBool(key: String, promise: Promise) = answer(promise) { (value(it, key) as? BoolValue)?.value }

    override fun getInt(key: String, promise: Promise) = answer(promise) { (value(it, key) as? IntValue)?.value?.toDouble() }

    override fun getDouble(key: String, promise: Promise) = answer(promise) { (value(it, key) as? DoubleValue)?.value }

    override fun getString(key: String, promise: Promise) = answer(promise) { (value(it, key) as? StringValue)?.value }

    override fun getJson(key: String, promise: Promise) = answer(promise) { (value(it, key) as? JsonValue)?.json }

    override fun flag(key: String, attributes: ReadableMap, promise: Promise) = answer(promise) { data ->
        val attrs = attributes.toHashMap().mapValues { it.value.toString() }
        data.flag(key, attrs)?.let { f ->
            Arguments.createMap().apply {
                putString("variant", f.variant)
                putString("type", f.value.type)
                when (val v = f.value) {
                    is BoolValue -> putBoolean("value", v.value)
                    is IntValue -> putDouble("value", v.value.toDouble())
                    is DoubleValue -> putDouble("value", v.value)
                    is StringValue -> putString("value", v.value)
                    is JsonValue -> putString("value", v.json)
                }
            }
        }
    }

    override fun resource(path: String, promise: Promise) = answer(promise) { it.resource(path) }

    override fun revisionId(promise: Promise) = answer(promise) { it.changes.value.revisionId }

    override fun refresh(promise: Promise) = answer(promise) { data ->
        val r = data.refresh()
        Arguments.createMap().apply {
            putString("status", r.status)
            putString("revisionId", r.revisionId)
            putString("error", r.error)
        }
    }

    override fun invalidate() {
        scope.cancel()
        super.invalidate()
    }
}
