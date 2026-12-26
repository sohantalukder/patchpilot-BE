package dev.patchpilot.rn.core

/** This SDK's version; event batches carry it. Keep it equal to package.json's version (EngineCheck checks). */
const val SDK_VERSION = "0.2.0"

/**
 * What an event batch may say about the device (ADR-0017 amendment, insights slice 6): the OS version, cut to
 * major.minor, and the SDK version. Never the device model, an IP address or free text.
 */
data class DeviceInfo(val osVersion: String? = null, val sdkVersion: String? = null) {
    companion object {
        private val leading = Regex("^(\\d{1,3})(\\.\\d{1,3})?")

        /** "14.0.1" becomes "14.0" and "15" stays "15"; anything that doesn't start with a number is dropped. */
        fun majorMinor(raw: String?): String? = raw?.let { leading.find(it)?.value }
    }
}
