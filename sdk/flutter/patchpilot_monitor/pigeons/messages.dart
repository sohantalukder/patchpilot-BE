import 'package:pigeon/pigeon.dart';

@ConfigurePigeon(
  PigeonOptions(
    dartOut: 'lib/src/messages.g.dart',
    kotlinOut:
        'android/src/main/kotlin/dev/patchpilot/patchpilot_monitor/Messages.g.kt',
    kotlinOptions: KotlinOptions(package: 'dev.patchpilot.patchpilot_monitor'),
    swiftOut:
        'ios/patchpilot_monitor/Sources/patchpilot_monitor/Messages.g.swift',
    dartPackageName: 'patchpilot_monitor',
  ),
)
/// Calls into the native monitor core; every call before a successful start does nothing there.
@HostApi()
abstract class PatchPilotMonitorHostApi {
  /// Starts the core once; [debugBuild] is read on iOS only.
  bool start(bool sendDebug, bool debugBuild, String sdkVersion);

  /// `pending`, `granted` or `refused`.
  void setConsent(String consent);

  /// [severity] is `debug`, `info`, `warning` or `error`.
  void log(String severity, String body, Map<String, Object?> attributes);
  void addStep(String body);
  void addScreen(String name);

  /// One handled Dart exception without frames, with its stack trace as text.
  void captureError(String type, String message, String? rawTrace);
  void setUser(String? id);
  void setCode(String dartBuildId);
  void sendTestError();
  void flush();
}
