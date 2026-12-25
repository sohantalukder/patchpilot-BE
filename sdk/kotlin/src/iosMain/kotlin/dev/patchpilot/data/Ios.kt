@file:OptIn(ExperimentalForeignApi::class)

package dev.patchpilot.data

import kotlinx.cinterop.ExperimentalForeignApi
import platform.Foundation.NSApplicationSupportDirectory
import platform.Foundation.NSBundle
import platform.Foundation.NSData
import platform.Foundation.NSFileManager
import platform.Foundation.NSNumber
import platform.Foundation.NSURL
import platform.Foundation.NSURLIsExcludedFromBackupKey
import platform.Foundation.NSUserDomainMask
import platform.Foundation.dataWithContentsOfFile

/**
 * Builds the SDK from the main bundle: reads PatchPilotData.embedded.json, keeps state in Application Support/patchpilot-data/<appId> (excluded from
 * backup, so a restore on another device never brings a stale revision along), and takes the app version from
 * CFBundleShortVersionString. Call once and keep the instance.
 */
public fun PatchPilotData.Companion.create(resource: String = "PatchPilotData.embedded"): PatchPilotData {
    val bundle = NSBundle.mainBundle
    val file = bundle.pathForResource(resource, "json") ?: error("$resource.json is not in the app bundle")
    val embedded = NSData.dataWithContentsOfFile(file)?.bytesCopy() ?: error("can't read $file")
    val support = NSFileManager.defaultManager.URLsForDirectory(NSApplicationSupportDirectory, NSUserDomainMask).first() as NSURL
    val root = support.URLByAppendingPathComponent("patchpilot-data")!!
    val dir = root.URLByAppendingPathComponent(Embedded.parse(embedded).appId)!!
    Fs.mkdirs(dir.path!!)
    root.setResourceValue(NSNumber(bool = true), NSURLIsExcludedFromBackupKey, null)
    val version = bundle.objectForInfoDictionaryKey("CFBundleShortVersionString") as? String ?: ""
    return PatchPilotData(embedded, dir.path!!, version)
}
