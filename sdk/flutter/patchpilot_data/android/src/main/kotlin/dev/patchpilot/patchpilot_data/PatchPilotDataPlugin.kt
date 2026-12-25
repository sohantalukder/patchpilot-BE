package dev.patchpilot.patchpilot_data

import android.content.Context
import dev.patchpilot.data.BoolValue
import dev.patchpilot.data.DoubleValue
import dev.patchpilot.data.IntValue
import dev.patchpilot.data.JsonValue
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.StringValue
import dev.patchpilot.data.create
import io.flutter.embedding.engine.plugins.FlutterPlugin
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map

/** Forwards the Pigeon host API to the PatchPilot Kotlin data SDK; all verification happens there. */
class PatchPilotDataPlugin : FlutterPlugin, PatchPilotDataHostApi {
    private lateinit var context: Context

    /** One SDK per process: it owns its state directory, and every Flutter engine shares it. */
    private val data: PatchPilotData get() = shared(context)

    override fun onAttachedToEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        context = binding.applicationContext
        PatchPilotDataHostApi.setUp(binding.binaryMessenger, this)
    }

    override fun onDetachedFromEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        PatchPilotDataHostApi.setUp(binding.binaryMessenger, null)
    }

    override fun getBool(key: String): Boolean? = typed(false, true) { data.bool(key, it) }

    override fun getInt(key: String): Long? = typed(0L, 1L) { data.int(key, it) }

    override fun getDouble(key: String): Double? = typed(0.0, 1.0) { data.double(key, it) }

    override fun getString(key: String): String? = typed("", "-") { data.string(key, it) }

    override fun getJson(key: String): String? = data.json(key)

    override fun flag(key: String, attributes: Map<String, String>): FlagMessage? {
        val f = data.flag(key, attributes) ?: return null
        val value: Any = when (val v = f.value) {
            is BoolValue -> v.value
            is IntValue -> v.value
            is DoubleValue -> v.value
            is StringValue -> v.value
            is JsonValue -> v.json
        }
        return FlagMessage(f.variant, f.value.type, value)
    }

    override fun resource(path: String): String? = data.resource(path)

    override fun revisionId(): String? = data.changes.value.revisionId

    override suspend fun refresh(): RefreshMessage =
        data.refresh().let { RefreshMessage(it.status, it.revisionId, it.error) }

    override fun changes(): Flow<ChangeMessage> = data.changes.map { ChangeMessage(it.revisionId) }

    companion object {
        @Volatile private var instance: PatchPilotData? = null

        private fun shared(context: Context): PatchPilotData =
            instance ?: synchronized(this) { instance ?: PatchPilotData.create(context).also { instance = it } }

        /**
         * The SDK's getters take a default, so asking with two different defaults tells "absent" (both defaults
         * come back) from a real value.
         *
         * shortcut: a refresh switching revisions between the two reads can return null for one call; add nullable
         * getters to the Kotlin SDK if that ever matters.
         */
        private inline fun <T> typed(a: T, b: T, get: (T) -> T): T? {
            val x = get(a)
            if (x != a) return x
            return if (get(b) == a) a else null
        }
    }
}
