package dev.patchpilot.data

import android.content.Context
import java.io.File

/**
 * Builds the SDK from the app's assets: reads [asset], keeps state in filesDir/patchpilot-data/<appId>, and takes
 * the app version from the package. Call once and keep the instance.
 */
public fun PatchPilotData.Companion.create(context: Context, asset: String = "PatchPilotData.embedded.json"): PatchPilotData {
    val app = context.applicationContext
    val embedded = app.assets.open(asset).use { it.readBytes() }
    @Suppress("DEPRECATION")
    val version = app.packageManager.getPackageInfo(app.packageName, 0).versionName ?: ""
    val appId = Embedded.parse(embedded).appId
    return PatchPilotData(embedded, File(app.filesDir, "patchpilot-data/$appId").absolutePath, version)
}
