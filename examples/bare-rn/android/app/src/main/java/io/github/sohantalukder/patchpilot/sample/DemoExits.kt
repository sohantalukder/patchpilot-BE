package io.github.sohantalukder.patchpilot.sample

import android.os.Handler
import android.os.Looper
import android.os.Process
import com.facebook.react.BaseReactPackage
import com.facebook.react.bridge.NativeModule
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.module.model.ReactModuleInfo
import com.facebook.react.module.model.ReactModuleInfoProvider

/** The demo's exit triggers: an ANR and a native crash, which the monitor reports at the app's next start. */
class DemoExitsModule(context: ReactApplicationContext) : ReactContextBaseJavaModule(context) {
    override fun getName() = NAME

    /** Blocks the main thread for 20 seconds; a tap meanwhile makes Android report an ANR. */
    @ReactMethod
    fun freeze() {
        Handler(Looper.getMainLooper()).post { Thread.sleep(20_000) }
    }

    /** Sends the process SIGSEGV, so debuggerd writes a tombstone as for any native crash. */
    @ReactMethod
    fun nativeCrash() {
        Process.sendSignal(Process.myPid(), 11)
    }

    companion object {
        const val NAME = "DemoExits"
    }
}

/** Registers [DemoExitsModule] as a legacy module, which the new architecture loads through its interop layer. */
class DemoExitsPackage : BaseReactPackage() {
    override fun getModule(name: String, reactContext: ReactApplicationContext): NativeModule? =
        if (name == DemoExitsModule.NAME) DemoExitsModule(reactContext) else null

    override fun getReactModuleInfoProvider() = ReactModuleInfoProvider {
        mapOf(DemoExitsModule.NAME to ReactModuleInfo(DemoExitsModule.NAME, DemoExitsModule::class.java.name, false, false, false, false))
    }
}
