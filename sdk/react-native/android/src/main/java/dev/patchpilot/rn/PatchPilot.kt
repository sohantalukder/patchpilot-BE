package dev.patchpilot.rn

import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import dev.patchpilot.rn.core.CheckResult
import dev.patchpilot.rn.core.DeviceInfo
import dev.patchpilot.rn.core.SDK_VERSION
import dev.patchpilot.rn.core.Embedded
import dev.patchpilot.rn.core.Engine
import java.io.File
import java.util.concurrent.Executors

/**
 * The Android entry point. The host app calls [bundleFile] once, while creating its ReactHost, and passes the
 * result as `jsBundleFilePath` (null keeps the embedded bundle). Everything else is reached from JavaScript.
 */
object PatchPilot {
    private const val TAG = "PatchPilot"
    private const val EMBEDDED_ASSET = "PatchPilot.embedded.json"
    /** How long the app must keep running after JavaScript reports health before an update becomes current. */
    private const val STABILITY_WINDOW_MS = 5_000L

    private val worker = Executors.newSingleThreadExecutor { r -> Thread(r, "PatchPilot").apply { isDaemon = true } }
    @Volatile private var engine: Engine? = null
    @Volatile private var healthScheduled = false

    /**
     * The verified bundle to start, or null for the embedded one. Call it from the main process before the
     * React instance is created. It never throws.
     */
    @JvmStatic
    fun bundleFile(context: Context): String? {
        val t0 = SystemClock.elapsedRealtime()
        val path = engine(context)?.launchBundle()?.absolutePath
        Log.i(TAG, "start: ${if (path == null) "embedded bundle" else "update"} chosen in ${SystemClock.elapsedRealtime() - t0} ms")
        return path
    }

    /**
     * The update this process started, as `updateId` and `bundleSha256` (its entry file, verified at launch), or null
     * for the embedded bundle. The monitor SDK reads it to name the code each session ran.
     */
    @JvmStatic
    fun launchedUpdate(): Map<String, String>? = engine?.launched?.let { u ->
        u.artifacts.firstOrNull { it.path == u.entry }?.let { mapOf("updateId" to u.updateId, "bundleSha256" to it.sha256) }
    }

    internal fun engine(context: Context): Engine? {
        engine?.let { return it }
        synchronized(this) {
            engine?.let { return it }
            val created = try {
                val bytes = context.assets.open(EMBEDDED_ASSET).use { it.readBytes() }
                Engine(File(context.noBackupFilesDir, "patchpilot"), Embedded.parse(bytes), binaryVersion(context), AndroidHttp(),
                    device = DeviceInfo(osVersion = android.os.Build.VERSION.RELEASE, sdkVersion = SDK_VERSION))
            } catch (e: java.io.FileNotFoundException) {
                Log.w(TAG, "$EMBEDDED_ASSET is missing from the app's assets; updates are off. Run `patchpilot embed`.")
                null
            } catch (e: Exception) {
                Log.e(TAG, "$EMBEDDED_ASSET is invalid; updates are off", e)
                null
            }
            engine = created
            return created
        }
    }

    /** The store build: version code plus install time, so reinstalling the same version also counts as new. */
    private fun binaryVersion(context: Context): String {
        val info = context.packageManager.getPackageInfo(context.packageName, 0)
        @Suppress("DEPRECATION")
        val code = if (Build.VERSION.SDK_INT >= 28) info.longVersionCode else info.versionCode.toLong()
        return "$code-${info.lastUpdateTime}"
    }

    internal fun check(context: Context, done: (CheckResult) -> Unit) {
        val e = engine(context) ?: return done(CheckResult("disabled"))
        worker.execute { done(e.check()) }
    }

    /** JavaScript says the app works; if it keeps running through the stability window, the update becomes current. */
    internal fun markHealthy(context: Context) {
        val e = engine(context) ?: return
        if (healthScheduled) return
        healthScheduled = true
        Handler(Looper.getMainLooper()).postDelayed({ worker.execute { e.promote() } }, STABILITY_WINDOW_MS)
    }

    /** Turns events on or off for this installation, off the main thread. */
    internal fun setTelemetry(context: Context, on: Boolean) {
        val e = engine(context) ?: return
        worker.execute { e.setTelemetry(on) }
    }

    internal fun status(context: Context): Map<String, Any?> =
        engine(context)?.status() ?: mapOf("running" to "embedded", "lastError" to "updates are off: no valid $EMBEDDED_ASSET")
}
