package dev.patchpilot.store

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.IntentSenderRequest
import com.google.android.gms.tasks.Task
import com.google.android.play.core.appupdate.AppUpdateInfo
import com.google.android.play.core.appupdate.AppUpdateManager
import com.google.android.play.core.appupdate.AppUpdateManagerFactory
import com.google.android.play.core.appupdate.AppUpdateOptions
import com.google.android.play.core.install.InstallState
import com.google.android.play.core.install.InstallStateUpdatedListener
import com.google.android.play.core.install.model.AppUpdateType
import com.google.android.play.core.install.model.UpdateAvailability
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.StoreStatus
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * Store update prompts on Play In-App Updates. [check] offers an update only when PatchPilot knows a newer production
 * release and Play says this device can install one (a staged rollout may not have reached it yet).
 *
 * A flexible update downloads in the background: watch [installState] and call [completeUpdate] once it reports
 * `InstallStatus.DOWNLOADED`. An immediate update is Play's full-screen flow.
 */
public actual class StoreUpdates internal constructor(
    private val status: suspend () -> StoreStatus,
    private val manager: AppUpdateManager,
) {
    public constructor(context: Context, data: PatchPilotData) :
        this(data::storeStatus, AppUpdateManagerFactory.create(context.applicationContext))

    public actual suspend fun check(): StoreUpdate? {
        val server = status().update() ?: return null
        val info = manager.appUpdateInfo.await()
        if (info.updateAvailability() != UpdateAvailability.UPDATE_AVAILABLE) return null
        return server.copy(priority = info.updatePriority(), stalenessDays = info.clientVersionStalenessDays())
    }

    /** Starts Play's flexible flow; false when Play has no update this flow can install. */
    public suspend fun startFlexible(launcher: ActivityResultLauncher<IntentSenderRequest>): Boolean =
        start(AppUpdateType.FLEXIBLE) { info, options -> manager.startUpdateFlowForResult(info, launcher, options) }

    /** Starts (or resumes) Play's immediate flow; false when Play has no update this flow can install. */
    public suspend fun startImmediate(launcher: ActivityResultLauncher<IntentSenderRequest>): Boolean =
        start(AppUpdateType.IMMEDIATE) { info, options -> manager.startUpdateFlowForResult(info, launcher, options) }

    /** [startFlexible] for hosts without an activity result launcher (Flutter, React Native); true when the user accepted. */
    public suspend fun startFlexible(activity: Activity): Boolean =
        start(AppUpdateType.FLEXIBLE) { info, options -> manager.startUpdateFlow(info, activity, options).await() == Activity.RESULT_OK }

    /** [startImmediate] for hosts without an activity result launcher; false when the user left the flow. */
    public suspend fun startImmediate(activity: Activity): Boolean =
        start(AppUpdateType.IMMEDIATE) { info, options -> manager.startUpdateFlow(info, activity, options).await() == Activity.RESULT_OK }

    /** Installs a downloaded flexible update; Play restarts the app. */
    public suspend fun completeUpdate() {
        manager.completeUpdate().await()
    }

    /** Opens this app's Play Store listing (the Play Store app, or the web page without it). */
    public fun openStore(activity: Activity) {
        val pkg = activity.packageName
        val market = Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$pkg"))
        try {
            activity.startActivity(market)
        } catch (_: ActivityNotFoundException) {
            activity.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("https://play.google.com/store/apps/details?id=$pkg")))
        }
    }

    /** Play's install state for flexible updates (downloading, downloaded, installing, failed, ...). */
    public val installState: Flow<InstallState> = callbackFlow {
        val listener = InstallStateUpdatedListener { trySend(it) }
        manager.registerListener(listener)
        awaitClose { manager.unregisterListener(listener) }
    }

    private suspend fun start(type: Int, launch: suspend (AppUpdateInfo, AppUpdateOptions) -> Boolean): Boolean {
        val info = manager.appUpdateInfo.await()
        val resumable = type == AppUpdateType.IMMEDIATE &&
            info.updateAvailability() == UpdateAvailability.DEVELOPER_TRIGGERED_UPDATE_IN_PROGRESS
        if (!resumable && info.updateAvailability() != UpdateAvailability.UPDATE_AVAILABLE) return false
        val options = AppUpdateOptions.newBuilder(type).build()
        return info.isUpdateTypeAllowed(options) && launch(info, options)
    }
}

/** Awaits a Play task on the thread that completes it, so no main looper is needed. */
internal suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { c ->
    addOnCompleteListener(Runnable::run) { t ->
        val e = t.exception
        if (e != null) c.resumeWithException(e) else c.resume(t.result)
    }
}
