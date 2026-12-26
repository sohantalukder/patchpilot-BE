package dev.patchpilot.store

import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContract
import androidx.core.app.ActivityOptionsCompat

/** A launcher that launches nothing; FakeAppUpdateManager never uses it. */
class NoLauncher : ActivityResultLauncher<IntentSenderRequest>() {
    override val contract: ActivityResultContract<IntentSenderRequest, *> get() = error("unused")

    override fun launch(input: IntentSenderRequest, options: ActivityOptionsCompat?) = Unit

    override fun unregister() = Unit
}
