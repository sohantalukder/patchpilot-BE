package dev.patchpilot.rn.data

import com.facebook.react.BaseReactPackage
import com.facebook.react.bridge.NativeModule
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.module.model.ReactModuleInfo
import com.facebook.react.module.model.ReactModuleInfoProvider

/** Registers the PatchPilotData TurboModule; autolinking adds it to the app's package list. */
class PatchPilotDataPackage : BaseReactPackage() {
    override fun getModule(name: String, reactContext: ReactApplicationContext): NativeModule? =
        if (name == PatchPilotDataModule.NAME) PatchPilotDataModule(reactContext) else null

    override fun getReactModuleInfoProvider() = ReactModuleInfoProvider {
        mapOf(
            PatchPilotDataModule.NAME to ReactModuleInfo(
                PatchPilotDataModule.NAME, PatchPilotDataModule::class.java.name,
                canOverrideExistingModule = false, needsEagerInit = false, isCxxModule = false, isTurboModule = true,
            ),
        )
    }
}
