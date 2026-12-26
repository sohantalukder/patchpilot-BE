package dev.patchpilot.patchpilot_data

import android.app.Activity
import android.content.Context
import dev.patchpilot.store.StoreUpdates

/** Forwards the store host API to patchpilot-store (Play In-App Updates); flows need the plugin's current activity. */
class StoreHost(private val context: Context) : PatchPilotStoreHostApi {
    var activity: Activity? = null

    private val updates by lazy { StoreUpdates(context, PatchPilotDataPlugin.shared(context)) }

    private fun activity() = activity ?: throw FlutterError("no_activity", "The store flows need a foreground activity.", null)

    override suspend fun check(): StoreUpdateMessage? =
        updates.check()?.let { StoreUpdateMessage(it.latestVersion, it.priority?.toLong(), it.stalenessDays?.toLong()) }

    override suspend fun startFlexible(): Boolean = updates.startFlexible(activity())

    override suspend fun startImmediate(): Boolean = updates.startImmediate(activity())

    override suspend fun completeUpdate() = updates.completeUpdate()

    override suspend fun openStore(): Boolean {
        updates.openStore(activity())
        return true
    }
}
