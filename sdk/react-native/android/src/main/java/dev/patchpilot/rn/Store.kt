package dev.patchpilot.rn

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.google.android.gms.tasks.Task
import com.google.android.play.core.appupdate.AppUpdateInfo
import com.google.android.play.core.appupdate.AppUpdateManagerFactory
import com.google.android.play.core.appupdate.AppUpdateOptions
import com.google.android.play.core.install.model.AppUpdateType
import com.google.android.play.core.install.model.UpdateAvailability
import dev.patchpilot.rn.core.Fail
import dev.patchpilot.rn.core.StoreCheck
import kotlin.concurrent.thread

/**
 * Store update prompts on Play In-App Updates. A check offers an update only when PatchPilot knows a newer production
 * release and Play says this device can install one. The app decides whether and when to prompt.
 */
internal class Store(private val context: ReactApplicationContext) {
    private val manager by lazy { AppUpdateManagerFactory.create(context.applicationContext) }

    fun check(promise: Promise) {
        val e = PatchPilot.engine(context.applicationContext) ?: return promise.reject("store_check", "disabled")
        @Suppress("DEPRECATION")
        val version = context.packageManager.getPackageInfo(context.packageName, 0).versionName ?: ""
        thread(name = "PatchPilot-store", isDaemon = true) {
            val s = try {
                StoreCheck.run(AndroidHttp(), e.embedded, version)
            } catch (f: Fail) {
                return@thread promise.reject("store_check", f.code)
            } catch (x: Exception) {
                return@thread promise.reject("store_check", "network")
            }
            val latest = s.latestVersion?.takeIf { s.status == "update_available" } ?: return@thread promise.resolve(null)
            info(promise) { info ->
                if (info.updateAvailability() != UpdateAvailability.UPDATE_AVAILABLE) return@info promise.resolve(null)
                promise.resolve(Arguments.createMap().apply {
                    putString("latestVersion", latest)
                    putInt("priority", info.updatePriority())
                    info.clientVersionStalenessDays()?.let { putInt("stalenessDays", it) } ?: putNull("stalenessDays")
                })
            }
        }
    }

    fun start(type: String, promise: Promise) {
        val kind = when (type) {
            "flexible" -> AppUpdateType.FLEXIBLE
            "immediate" -> AppUpdateType.IMMEDIATE
            else -> return promise.reject("store_update", "type must be flexible or immediate")
        }
        val activity = context.currentActivity ?: return promise.reject("store_update", "no foreground activity")
        info(promise) { info ->
            val availability = info.updateAvailability()
            val resumable = kind == AppUpdateType.IMMEDIATE && availability == UpdateAvailability.DEVELOPER_TRIGGERED_UPDATE_IN_PROGRESS
            val options = AppUpdateOptions.newBuilder(kind).build()
            if ((!resumable && availability != UpdateAvailability.UPDATE_AVAILABLE) || !info.isUpdateTypeAllowed(options)) {
                return@info promise.resolve(false)
            }
            manager.startUpdateFlow(info, activity, options).done(promise) { promise.resolve(it == Activity.RESULT_OK) }
        }
    }

    fun complete(promise: Promise) = manager.completeUpdate().done(promise) { promise.resolve(null) }

    fun open(promise: Promise) {
        val pkg = context.packageName
        val intent = { url: String -> Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) }
        try {
            context.startActivity(intent("market://details?id=$pkg"))
        } catch (_: ActivityNotFoundException) {
            context.startActivity(intent("https://play.google.com/store/apps/details?id=$pkg"))
        }
        promise.resolve(true)
    }

    private fun info(promise: Promise, then: (AppUpdateInfo) -> Unit) = manager.appUpdateInfo.done(promise, then)

    /** Runs then with the task's result on the completing thread, or rejects with Play's error. */
    private fun <T> Task<T>.done(promise: Promise, then: (T) -> Unit) {
        addOnCompleteListener(Runnable::run) { t ->
            val e = t.exception
            if (e != null) promise.reject("store_update", e.message ?: "Play error", e) else then(t.result)
        }
    }
}
