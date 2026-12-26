package dev.patchpilot.store

import dev.patchpilot.data.StoreStatus

/**
 * A newer store build the app may offer: its version name, Play's in-app update priority (0-5, Android) and how many
 * days Play has known about it (Android). Both are null on iOS.
 */
public data class StoreUpdate(val latestVersion: String, val priority: Int?, val stalenessDays: Int?)

/**
 * Store update prompts. [check] says whether to offer an update; showing it, and when, is up to the app. Nothing here
 * blocks the app or forces an update.
 */
public expect class StoreUpdates {
    /** A newer store build this device can install, or null. Throws on network, HTTP or parse errors. */
    public suspend fun check(): StoreUpdate?
}

/** delivery-api's answer as an update, or null unless it says `update_available`. */
internal fun StoreStatus.update(): StoreUpdate? =
    latestVersion?.takeIf { status == "update_available" }?.let { StoreUpdate(it, priority, null) }
