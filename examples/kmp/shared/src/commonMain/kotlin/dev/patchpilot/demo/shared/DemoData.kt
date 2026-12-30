package dev.patchpilot.demo.shared

import dev.patchpilot.data.PatchPilotData

/** What the demo screen shows, read in one go from the SDK's current values. */
data class DemoState(
    val title: String,
    val revision: String,
    val bannerEnabled: Boolean,
    val bannerColor: String,
    val maxItems: Long,
    val ratio: Double,
    val theme: String,
    val checkout: String,
    /** Local file paths of the active revision's resources, or null on the embedded defaults. */
    val promoPath: String?,
    val catalogPath: String?,
)

/** The demo's shared logic over the PatchPilot data SDK; both apps render [state] and call [refresh]. */
class DemoData(val data: PatchPilotData) {
    fun state(): DemoState = DemoState(
        title = data.string("home.title", "Welcome"),
        revision = data.changes.value.revisionId ?: "embedded defaults",
        bannerEnabled = data.bool("banner.enabled", false),
        bannerColor = data.string("banner.color", "#9E9E9E"),
        maxItems = data.int("maxItems", 0),
        ratio = data.double("ratio", 0.0),
        theme = data.json("theme") ?: "none",
        checkout = data.flag("checkout.v2")?.let { "variant ${it.variant}" } ?: "no flag (defaults)",
        promoPath = data.resource("img/promo.png"),
        catalogPath = data.resource("catalog.json"),
    )

    /**
     * The newer store version PatchPilot knows (`/v1/store/check`), or null when there is none or the check failed.
     * This is the server's answer only; on Android, Play decides separately whether this install can update.
     */
    suspend fun storeVersion(): String? =
        runCatching { data.storeStatus() }.getOrNull()?.takeIf { it.status == "update_available" }?.latestVersion

    /** Reports one app session for the dashboard's insights (ADR-0039); call once per launch. */
    suspend fun reportSession(): Boolean = data.reportSession()

    /** Checks for new signed data; returns the outcome as text ("data_available", "error network", ...). */
    suspend fun refresh(): String = data.refresh().let { listOfNotNull(it.status, it.error).joinToString(" ") }
}
