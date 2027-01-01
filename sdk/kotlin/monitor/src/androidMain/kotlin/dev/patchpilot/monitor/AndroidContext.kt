package dev.patchpilot.monitor

import android.Manifest
import android.app.ActivityManager
import android.app.Application
import android.content.BroadcastReceiver
import android.content.ComponentCallbacks
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.Build
import android.os.Debug
import android.os.PowerManager
import android.os.Process
import android.os.StatFs
import android.os.SystemClock
import android.provider.Settings
import android.text.format.DateFormat
import android.view.accessibility.AccessibilityManager
import java.util.Calendar
import java.util.Locale
import java.util.TimeZone

/** What Android tells about the device, read once at start (monitor-v1, "records", device). */
internal fun androidDevice(app: Application): Map<String, Any> {
    val metrics = app.resources.displayMetrics
    val memory = ActivityManager.MemoryInfo().also { app.getSystemService(ActivityManager::class.java).getMemoryInfo(it) }
    return mapOf(
        "manufacturer" to Build.MANUFACTURER, "model" to Build.MODEL, "arch" to (Build.SUPPORTED_ABIS.firstOrNull() ?: ""),
        "osBuild" to Build.ID, "kernelVersion" to (System.getProperty("os.version") ?: ""),
        "locale" to Locale.getDefault().toLanguageTag(), "timezone" to TimeZone.getDefault().id,
        "screenWidth" to metrics.widthPixels, "screenHeight" to metrics.heightPixels, "screenDensity" to metrics.density.toDouble(),
        "processorCount" to Runtime.getRuntime().availableProcessors(), "memoryTotalBytes" to memory.totalMem,
        "simulator" to emulator(),
    ).filterValues { it != "" }
}

private fun emulator(): Boolean = Build.FINGERPRINT.startsWith("generic") || Build.HARDWARE in setOf("goldfish", "ranchu") ||
    Build.PRODUCT.contains("sdk") || Build.MODEL.contains("Emulator")

/**
 * An error's context groups (monitor-v1, "Contexts"): the app, the theme, culture, the runtime and, when [accessibility]
 * is allowed, the accessibility settings.
 */
internal fun androidContexts(app: Application, accessibility: Boolean): Map<String, Map<String, Any>> {
    val config = app.resources.configuration
    val rt = Runtime.getRuntime()
    val out = linkedMapOf<String, Map<String, Any>>(
        "app" to mapOf(
            "name" to app.applicationInfo.loadLabel(app.packageManager).toString(), "identifier" to app.packageName,
            "startTime" to System.currentTimeMillis() - (SystemClock.uptimeMillis() - Process.getStartUptimeMillis()),
            "memoryUsedBytes" to rt.totalMemory() - rt.freeMemory() + Debug.getNativeHeapAllocatedSize(),
        ),
        "os" to mapOf("theme" to if (config.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES) "dark" else "light"),
        "culture" to buildMap {
            put("locale", Locale.getDefault().toLanguageTag())
            put("timezone", TimeZone.getDefault().id)
            put("is24Hour", DateFormat.is24HourFormat(app))
            if (Build.VERSION.SDK_INT >= 26) put("calendar", Calendar.getInstance().calendarType)
        },
        "runtime" to mapOf("name" to "android", "version" to Build.VERSION.RELEASE, "engine" to "art", "engineVersion" to (System.getProperty("java.vm.version") ?: "")),
    )
    if (accessibility) {
        val a11y = app.getSystemService(AccessibilityManager::class.java)
        out["accessibility"] = buildMap {
            put("fontScale", config.fontScale.toDouble())
            if (Build.VERSION.SDK_INT >= 31) put("boldText", config.fontWeightAdjustment > 0)
            put("reduceMotion", Settings.Global.getFloat(app.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f)
            put("invertColors", Settings.Secure.getInt(app.contentResolver, "accessibility_display_inversion_enabled", 0) == 1)
            put("screenReader", a11y?.isTouchExplorationEnabled == true)
        }
    }
    return out
}

/** An error's state that Android can tell (monitor-v1, "Error", state): memory, storage, battery, network, orientation. */
internal fun androidState(app: Application): Map<String, Any> = buildMap {
    val memory = ActivityManager.MemoryInfo().also { app.getSystemService(ActivityManager::class.java).getMemoryInfo(it) }
    put("memoryFreeBytes", memory.availMem)
    runCatching { put("storageFreeBytes", StatFs(app.filesDir.path).availableBytes) }
    app.getSystemService(BatteryManager::class.java)?.let { b ->
        b.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY).takeIf { it in 0..100 }?.let { put("battery", it) }
        put("charging", b.isCharging)
    }
    put("orientation", if (app.resources.configuration.orientation == Configuration.ORIENTATION_LANDSCAPE) "landscape" else "portrait")
    if (app.checkSelfPermission(Manifest.permission.ACCESS_NETWORK_STATE) == PackageManager.PERMISSION_GRANTED) {
        val cm = app.getSystemService(ConnectivityManager::class.java)
        val caps = cm?.getNetworkCapabilities(cm.activeNetwork)
        put("network", when {
            caps == null -> "none"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            else -> "other"
        })
    }
}

/** Turns orientation changes, battery and power events and thermal warnings into steps. */
internal fun watchDevice(app: Application, event: (type: String, member: String, value: String, level: String?) -> Unit) {
    var orientation = app.resources.configuration.orientation
    app.registerComponentCallbacks(object : ComponentCallbacks {
        override fun onConfigurationChanged(c: Configuration) {
            if (c.orientation == orientation) return
            orientation = c.orientation
            event("orientation", "orientation", if (c.orientation == Configuration.ORIENTATION_LANDSCAPE) "landscape" else "portrait", null)
        }
        @Deprecated("Deprecated in Java")
        override fun onLowMemory() {}
    })
    val receiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = when (intent.action) {
            Intent.ACTION_BATTERY_LOW -> event("device", "event", "batteryLow", "warning")
            Intent.ACTION_POWER_CONNECTED -> event("device", "event", "powerConnected", null)
            Intent.ACTION_POWER_DISCONNECTED -> event("device", "event", "powerDisconnected", null)
            else -> Unit
        }
    }
    val filter = IntentFilter().apply {
        addAction(Intent.ACTION_BATTERY_LOW)
        addAction(Intent.ACTION_POWER_CONNECTED)
        addAction(Intent.ACTION_POWER_DISCONNECTED)
    }
    runCatching {
        if (Build.VERSION.SDK_INT >= 33) app.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED) else app.registerReceiver(receiver, filter)
    }
    if (Build.VERSION.SDK_INT >= 29) {
        app.getSystemService(PowerManager::class.java)?.addThermalStatusListener { status ->
            if (status >= PowerManager.THERMAL_STATUS_SEVERE) event("device", "event", "thermalWarning", "warning")
        }
    }
    watchNetwork(app) { event("network", "state", it, null) }
}

/** A `network` step each time the default connection changes kind (monitor-v1 steps, since S6); needs ACCESS_NETWORK_STATE. */
private fun watchNetwork(app: Application, changed: (String) -> Unit) {
    if (Build.VERSION.SDK_INT < 24 || app.checkSelfPermission(Manifest.permission.ACCESS_NETWORK_STATE) != PackageManager.PERMISSION_GRANTED) return
    val cm = app.getSystemService(ConnectivityManager::class.java) ?: return
    var last: String? = null
    fun report(kind: String) {
        if (kind != last) {
            last = kind
            changed(kind)
        }
    }
    runCatching {
        cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
            override fun onCapabilitiesChanged(network: android.net.Network, caps: NetworkCapabilities) = report(when {
                caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                else -> "other"
            })
            override fun onLost(network: android.net.Network) = report("none")
        })
    }
}
