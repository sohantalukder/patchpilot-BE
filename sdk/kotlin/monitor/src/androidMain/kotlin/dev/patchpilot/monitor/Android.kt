package dev.patchpilot.monitor

import android.app.Activity
import android.app.ActivityManager
import android.app.Application
import android.app.ApplicationExitInfo
import android.content.Context
import android.content.pm.ApplicationInfo
import android.os.Build
import android.os.Bundle
import java.io.File

/**
 * Starts monitoring from an Android context: reads `PatchPilotMonitor.embedded.json` from the app's assets, keeps
 * its files in the no-backup directory, and follows foreground and background through activity callbacks.
 * Call it in `Application.onCreate`.
 */
@JvmOverloads
public fun PatchPilotMonitor.start(context: Context, options: MonitorOptions = MonitorOptions(appPackage = context.packageName)): Boolean {
    val app = context.applicationContext as Application
    val embedded = try {
        app.assets.open("PatchPilotMonitor.embedded.json").use { it.readBytes().decodeToString() }
    } catch (e: Exception) {
        null
    }
    val info = app.packageManager.getPackageInfo(app.packageName, 0)
    @Suppress("DEPRECATION")
    val build = if (Build.VERSION.SDK_INT >= 28) info.longVersionCode.toString() else info.versionCode.toString()
    val process = ActivityManager.RunningAppProcessInfo().also { ActivityManager.getMyMemoryState(it) }
    val env = MonitorEnvironment(
        dir = File(app.noBackupFilesDir, "patchpilot-monitor"),
        embeddedJson = embedded,
        appVersion = info.versionName ?: build,
        appBuild = build,
        osVersion = Build.VERSION.RELEASE,
        device = androidDevice(app),
        debugBuild = app.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0,
        foregroundAtStart = process.importance == ActivityManager.RunningAppProcessInfo.IMPORTANCE_FOREGROUND,
        screenCapture = if (options.nativeScreenshots) AndroidScreens else null,
        frameIntervalMs = if (options.nativeScreenshots) 1_000 else 0,
        exits = if (Build.VERSION.SDK_INT >= 30) exits(app) else emptyList(),
        processSummary = if (Build.VERSION.SDK_INT >= 30) { id -> app.getSystemService(ActivityManager::class.java).setProcessStateSummary(id.toByteArray()) } else null,
        contexts = { accessibility -> androidContexts(app, accessibility) },
        state = { androidState(app) },
        integrations = listOfNotNull("activityLifecycle", "deviceEvents", "appStart", "frameMetrics".takeIf { options.nativeFrames }, "exitReasons".takeIf { Build.VERSION.SDK_INT >= 30 },
            "screenshots".takeIf { options.nativeScreenshots }, "frames".takeIf { options.nativeScreenshots }, "profiling"),
        mainThread = android.os.Looper.getMainLooper().thread,
    )
    if (!start(env, options)) return false
    watchDevice(app, ::event)
    // A cold start counts only for a process started in the last minute to show an activity (ADR-0050 §1).
    val young = Build.VERSION.SDK_INT >= 24 && android.os.SystemClock.uptimeMillis() - android.os.Process.getStartUptimeMillis() < Tracer.MAX_START_MS
    val vitals = AndroidVitals(options.nativeFrames, young && env.foregroundAtStart)
    app.registerActivityLifecycleCallbacks(object : Application.ActivityLifecycleCallbacks {
        private var started = 0
        override fun onActivityStarted(activity: Activity) {
            if (started++ == 0) onForeground()
        }
        override fun onActivityStopped(activity: Activity) {
            // A late start (a React Native module) missed the first activity's start, so the count can't go below zero.
            started = maxOf(0, started - 1)
            if (started == 0 && !activity.isChangingConfigurations) onBackground()
        }
        override fun onActivityCreated(activity: Activity, state: Bundle?) = vitals.created(activity)
        override fun onActivityResumed(activity: Activity) {
            AndroidScreens.resumed(activity)
            vitals.resumed(activity)
        }
        override fun onActivityPaused(activity: Activity) {
            AndroidScreens.paused(activity)
            vitals.paused(activity)
        }
        override fun onActivitySaveInstanceState(activity: Activity, state: Bundle) {}
        override fun onActivityDestroyed(activity: Activity) = vitals.destroyed()
    })
    return true
}

/**
 * The app's newest 16 process deaths that become exit records (monitor-v1, "Exit records"): ANRs, native crashes and
 * Java crashes. A report is read only when the core asks for it; a tombstone exists from Android 12.
 */
private fun exits(app: Application): List<ProcessExit> = runCatching {
    app.getSystemService(ActivityManager::class.java).getHistoricalProcessExitReasons(app.packageName, 0, 16).mapNotNull { x ->
        val kind = when (x.reason) {
            ApplicationExitInfo.REASON_ANR -> ProcessExit.Kind.ANR
            ApplicationExitInfo.REASON_CRASH_NATIVE -> ProcessExit.Kind.NATIVE_CRASH
            ApplicationExitInfo.REASON_CRASH -> ProcessExit.Kind.JAVA_CRASH
            else -> return@mapNotNull null
        }
        val canRead = kind == ProcessExit.Kind.ANR || (kind == ProcessExit.Kind.NATIVE_CRASH && Build.VERSION.SDK_INT >= 31)
        ProcessExit(x.timestamp, kind, x.description, x.processStateSummary?.decodeToString()) {
            if (canRead) x.traceInputStream?.use { Exits.readCapped(it) } else null
        }
    }
}.getOrDefault(emptyList())
