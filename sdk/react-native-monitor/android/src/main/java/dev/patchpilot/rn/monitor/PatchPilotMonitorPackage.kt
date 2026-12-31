package dev.patchpilot.rn.monitor

import com.facebook.react.BaseReactPackage
import com.facebook.react.bridge.NativeModule
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.module.model.ReactModuleInfo
import com.facebook.react.module.model.ReactModuleInfoProvider

/** Registers the PatchPilotMonitor TurboModule; autolinking adds it to the app's package list. */
class PatchPilotMonitorPackage : BaseReactPackage() {
    override fun getModule(name: String, reactContext: ReactApplicationContext): NativeModule? =
        if (name == PatchPilotMonitorModule.NAME) PatchPilotMonitorModule(reactContext) else null

    override fun getReactModuleInfoProvider() = ReactModuleInfoProvider {
        mapOf(
            PatchPilotMonitorModule.NAME to ReactModuleInfo(
                PatchPilotMonitorModule.NAME, PatchPilotMonitorModule::class.java.name,
                canOverrideExistingModule = false, needsEagerInit = false, isCxxModule = false, isTurboModule = true,
            ),
        )
    }
}
