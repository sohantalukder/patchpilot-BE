import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    // PATCHPILOT_DEMO_REFRESH=1 in the launch environment asks the demo to run Refresh once at launch, for scripted
    // runs: the iOS simulator has no tap command, and Dart's Platform.environment is empty on iOS.
    guard let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "DemoLaunch") else { return }
    FlutterMethodChannel(name: "patchpilot_data_demo/launch", binaryMessenger: registrar.messenger())
      .setMethodCallHandler { _, result in
        result(ProcessInfo.processInfo.environment["PATCHPILOT_DEMO_REFRESH"] != nil)
      }
  }
}
