package dev.patchpilot.demo.patchpilot_data_demo

import android.os.Process
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

/** Adds the demo's exit triggers: an ANR and a native crash, which the monitor reports at the next start. */
class MainActivity : FlutterActivity() {
    override fun configureFlutterEngine(engine: FlutterEngine) {
        super.configureFlutterEngine(engine)
        MethodChannel(engine.dartExecutor.binaryMessenger, "patchpilot.demo/exits").setMethodCallHandler { call, result ->
            when (call.method) {
                "freeze" -> {
                    result.success(null)
                    window.decorView.post { Thread.sleep(20_000) }
                }
                "nativeCrash" -> Process.sendSignal(Process.myPid(), 11)
                else -> result.notImplemented()
            }
        }
    }
}
