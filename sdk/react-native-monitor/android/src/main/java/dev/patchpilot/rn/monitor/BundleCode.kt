package dev.patchpilot.rn.monitor

import android.content.Context
import android.content.pm.ApplicationInfo
import android.os.Build
import java.io.FileNotFoundException
import java.io.InputStream
import java.security.MessageDigest

/** The JavaScript code this process runs: the OTA update ID (or null) and the bundle's lowercase hex SHA-256. */
internal object BundleCode {
    private const val PREFS = "dev.patchpilot.rn.monitor"

    /**
     * The update the PatchPilot OTA SDK started, else the embedded `index.android.bundle`, else null.
     *
     * A debuggable build loads from Metro, so it names no embedded bundle. The embedded digest is cached per
     * binary (version, version code and install time), so only the first start of a binary reads the bundle.
     */
    fun of(context: Context): Pair<String?, String>? {
        otaUpdate()?.let { return it }
        if (context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0) return null
        val info = context.packageManager.getPackageInfo(context.packageName, 0)
        @Suppress("DEPRECATION")
        val code = if (Build.VERSION.SDK_INT >= 28) info.longVersionCode else info.versionCode.toLong()
        val key = "${info.versionName}-$code-${info.lastUpdateTime}"
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (prefs.getString("binary", null) == key) prefs.getString("bundleDigest", null)?.let { return null to it }
        val digest = try {
            context.assets.open("index.android.bundle").use(::sha256Hex)
        } catch (_: FileNotFoundException) {
            return null
        }
        prefs.edit().putString("binary", key).putString("bundleDigest", digest).apply()
        return null to digest
    }

    /** Through reflection, so apps without `@sohantalukder/patchpilot-react-native` link nothing extra. */
    @Suppress("UNCHECKED_CAST")
    private fun otaUpdate(): Pair<String?, String>? = runCatching {
        val u = Class.forName("dev.patchpilot.rn.PatchPilot").getMethod("launchedUpdate").invoke(null) as Map<String, String>?
        u?.let { it["updateId"] to it.getValue("bundleSha256") }
    }.getOrNull()

    fun sha256Hex(input: InputStream): String {
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(64 * 1024)
        while (true) {
            val n = input.read(buf)
            if (n < 0) break
            md.update(buf, 0, n)
        }
        return md.digest().joinToString("") { "%02x".format(it.toInt() and 0xff) }
    }
}
