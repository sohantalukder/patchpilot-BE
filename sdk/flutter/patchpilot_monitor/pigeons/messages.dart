import 'package:pigeon/pigeon.dart';

@ConfigurePigeon(
  PigeonOptions(
    dartOut: 'lib/src/messages.g.dart',
    kotlinOut: 'android/src/main/kotlin/dev/patchpilot/patchpilot_monitor/Messages.g.kt',
    kotlinOptions: KotlinOptions(package: 'dev.patchpilot.patchpilot_monitor'),
    swiftOut:
        'ios/patchpilot_monitor/Sources/patchpilot_monitor/Messages.g.swift',
    dartPackageName: 'patchpilot_monitor',
  ),
)
/// One Dart stack frame in monitor-v1 form; a null [line] or [column] is unknown.
class DartFrame {
  DartFrame({
    this.function,
    this.file,
    this.line,
    this.column,
    required this.inApp,
  });

  String? function;
  String? file;
  int? line;
  int? column;
  bool inApp;
}

/// A box painted over a screenshot, in image pixels.
class MaskMessage {
  MaskMessage({
    required this.x,
    required this.y,
    required this.w,
    required this.h,
    required this.kind,
  });

  int x;
  int y;
  int w;
  int h;
  String kind;
}

/// A screen captured and masked in Dart: a PNG and the boxes painted over it.
class ScreenshotMessage {
  ScreenshotMessage({required this.png, required this.masks});

  Uint8List png;
  List<MaskMessage> masks;
}

/// A frame captured in Dart: a PNG and how long before the error it was taken.
class FrameMessage {
  FrameMessage({required this.png, required this.msBefore});

  Uint8List png;
  int msBefore;
}

/// Calls into the native monitor core; every call before a successful start does nothing there.
@HostApi()
abstract class PatchPilotMonitorHostApi {
  /// Starts the core once; [debugBuild] is read on iOS only.
  bool start(
    bool sendDebug,
    bool debugBuild,
    String sdkVersion,
    bool accessibilityContext,
    List<String> integrations,
    Map<String, String> runtime,
  );

  /// `pending`, `granted` or `refused`.
  void setConsent(String consent);

  /// [severity] is `debug`, `info`, `warning` or `error`.
  void log(String severity, String body, Map<String, Object?> attributes);
  void addStep(String body);
  void addScreen(String name);

  /// A tap on [target], a label: a `tap` step when the taps option is on, and a `ui.action` span (since U5).
  void addTap(String? target);

  /// A finished HTTP call for tracing (since U5, ADR-0045). [status] is null when no response came.
  void recordHttp(String method, String? host, String path, int? status, int startMs, int durationMs, String? failure);

  /// One Dart exception of language `dart`, its frames failing frame first.
  ///
  /// [rawTrace] is set when the trace gave no frames (an obfuscated AOT trace).
  /// [screenshot] is attached only when the core allows screenshots now.
  void captureError(
    String type,
    String message,
    List<DartFrame> frames,
    bool handled,
    String mechanism,
    String? rawTrace,
    bool fatal,
    ScreenshotMessage? screenshot,
    List<FrameMessage>? ring,
  );

  /// Allows or stops screenshots for this process.
  void setCapture(bool on);

  /// Whether the build, the console setting, consent and [setCapture] all allow a screenshot now.
  bool captureAllowed();

  /// Whether the frame ring may run now: as for a screenshot, with the video option, in the foreground.
  bool framesAllowed();
  void setUser(String? id);
  void setCode(String dartBuildId);
  void sendTestError();
  void flush();

  /// Deletes this installation's records on the device now and on the server once it answers.
  void deleteData();
}
