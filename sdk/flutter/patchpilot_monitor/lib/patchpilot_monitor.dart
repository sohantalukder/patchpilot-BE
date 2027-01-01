/// Logs, errors and sessions from Flutter apps to PatchPilot.
///
/// Every call goes to the PatchPilot native monitor core (Kotlin on Android,
/// Swift on iOS), which redacts, stores and sends the records. This package
/// only carries values across the platform channel.
library;

import 'dart:async';
import 'dart:developer' show NativeRuntime;
import 'dart:io' show Platform;

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'src/frame_ring.dart';
import 'src/frames.dart';
import 'src/handlers.dart';
import 'src/messages.g.dart';
import 'src/screen.dart';

export 'src/screen.dart' show MonitorMask, MonitorScreen, MonitorUnmask;

/// Whether records may leave the device. The core saves it across starts.
enum Consent {
  /// Records are kept on the device until consent is granted or refused.
  pending,

  /// Records are sent.
  granted,

  /// Records held are deleted and nothing more is collected.
  refused,
}

/// App monitoring through the native PatchPilot monitor core.
///
/// Call [start] once in `main()`, after
/// `WidgetsFlutterBinding.ensureInitialized()` and before `runApp`. Every
/// other call before a successful start does nothing.
abstract final class Monitor {
  /// This plugin's version, reported as the SDK version.
  static const version = '0.1.0';

  /// The host API every call goes through; tests replace it.
  @visibleForTesting
  static PatchPilotMonitorHostApi api = PatchPilotMonitorHostApi();

  /// Log records at the four severities.
  static const log = MonitorLog._();

  /// Calls [addScreen] with the route's name on push, replace and pop.
  ///
  /// Routes without a name are skipped. Add it to one navigator only.
  static final NavigatorObserver navigatorObserver = _ScreenObserver();

  /// What this wrapper turns on, sent as the SDK's integrations.
  @visibleForTesting
  static const integrations = [
    'flutterError',
    'platformDispatcher',
    'isolateErrors',
    'navigatorObserver',
    'dartScreenshots',
    'dartFrames',
  ];

  /// The Flutter runtime context: the Flutter version when the tool passes
  /// it, Dart's version and the build mode.
  @visibleForTesting
  static Map<String, String> runtime() => {
    'name': 'flutter',
    if (const String.fromEnvironment('FLUTTER_VERSION').isNotEmpty)
      'version': const String.fromEnvironment('FLUTTER_VERSION'),
    'engine': 'dart',
    'engineVersion': Platform.version.split(' ').first,
    'mode': kReleaseMode ? 'release' : (kProfileMode ? 'profile' : 'debug'),
  };

  static String? _appPackage;
  static bool _handlersInstalled = false;
  static bool _capturing = false;
  static final _ring = FrameRing();
  static Timer? _frameTimer;

  /// Captures the masked screen for an error; tests replace it.
  @visibleForTesting
  static Future<ScreenshotMessage?> Function({int maxSide}) captureScreenshot =
      captureScreen;

  /// Starts the native core once, reports the Dart build ID and installs the
  /// uncaught error handlers.
  ///
  /// [appPackage] is the app's own Dart package name: frames under
  /// `package:<appPackage>/` are in the app. Without it, every frame outside
  /// `dart:`, Flutter and this plugin is.
  ///
  /// [accessibilityContext] sends the device's accessibility settings (font
  /// scale, bold text, reduced motion, screen reader and others) with each
  /// error. It is off unless you turn it on, because screen-reader use can
  /// reveal a disability.
  ///
  /// False when `PatchPilotMonitor.embedded.json` is missing or invalid, when
  /// this is a debug build without [sendDebug], or when the last three starts
  /// of this app version died during start-up.
  static Future<bool> start({
    bool sendDebug = false,
    String? appPackage,
    bool accessibilityContext = false,
  }) async {
    _appPackage = appPackage;
    final started = await api.start(
      sendDebug,
      kDebugMode,
      version,
      accessibilityContext,
      integrations,
      runtime(),
    );
    if (!started) return false;
    final buildId = NativeRuntime.buildId;
    if (buildId != null) await api.setCode(buildId);
    if (!_handlersInstalled) {
      _handlersInstalled = true;
      UncaughtHandlers((type, message, trace, mechanism) {
        _send(type, message, trace, false, mechanism).ignore();
      }).install();
    }
    return true;
  }

  /// Sets whether records may leave the device.
  static Future<void> setConsent(Consent consent) =>
      api.setConsent(consent.name);

  /// Adds a `step` to the steps sent with the next error.
  static Future<void> addStep(String body) => api.addStep(body);

  /// Adds a `screen` step and names the screen errors happen on.
  static Future<void> addScreen(String name) => api.addScreen(name);

  /// Records a tap on [target], a label and never typed text: a `tap` step
  /// when the taps option is on, and a `ui.action` span in the current trace.
  static Future<void> addTap(String? target) => api.addTap(target);

  /// Records a finished HTTP call as an `http.client` span in the current
  /// trace, when tracing samples it (ADR-0045).
  ///
  /// [url]'s query and fragment are never sent. Give [status] when a response
  /// came, else [failure]: `cancelled`, `timeout` or another reason.
  static Future<void> recordHttp(
    String method,
    Uri url, {
    int? status,
    required DateTime start,
    required Duration duration,
    String? failure,
  }) => api.recordHttp(
    method,
    url.host.isEmpty ? null : url.host,
    url.path,
    status,
    start.millisecondsSinceEpoch,
    duration.inMilliseconds,
    failure,
  );

  /// Records a handled error with the frames of [stack].
  ///
  /// A trace without readable frames, such as an obfuscated AOT trace, is
  /// sent as the raw trace instead.
  static Future<void> captureError(Object error, [StackTrace? stack]) => _send(
    error.runtimeType.toString(),
    '$error',
    stack?.toString(),
    true,
    'captured',
  );

  static Future<void> _send(
    String type,
    String message,
    String? trace,
    bool handled,
    String mechanism,
  ) async {
    final frames = trace == null
        ? <DartFrame>[]
        : parseFrames(trace, _appPackage);
    final shot = _capturing && await api.captureAllowed()
        ? await captureScreenshot()
        : null;
    final ring = _ring.take();
    await api.captureError(
      type,
      message,
      frames,
      handled,
      mechanism,
      frames.isEmpty ? trace : null,
      false,
      shot,
      ring.isEmpty ? null : ring,
    );
  }

  /// One tick of the frame ring: a masked frame while the app is in the
  /// foreground and the core allows frames.
  @visibleForTesting
  static Future<void> tickFrame() async {
    if (_ticking) return;
    _ticking = true;
    try {
      await _tick();
    } finally {
      _ticking = false;
    }
  }

  /// A capture can take longer than a tick; the next one waits for it.
  static bool _ticking = false;

  static Future<void> _tick() async {
    final state = WidgetsBinding.instance.lifecycleState;
    if (!_capturing || (state != null && state != AppLifecycleState.resumed)) {
      _ring.clear();
      return;
    }
    if (!await api.framesAllowed()) {
      _ring.clear();
      return;
    }
    final frame = await captureScreenshot(maxSide: maxFrameSide);
    if (frame != null) _ring.add(frame.png);
  }

  /// Allows a masked screenshot with each error from now on, within what the
  /// build, the console and consent allow.
  ///
  /// Off at start. Wrap the app in [MonitorScreen], and show the user that the
  /// screen may be captured.
  static Future<void> startCapture() {
    _capturing = true;
    _frameTimer ??= Timer.periodic(
      const Duration(seconds: 1),
      (_) => tickFrame().ignore(),
    );
    return api.setCapture(true);
  }

  /// Stops screenshots.
  static Future<void> stopCapture() {
    _capturing = false;
    _frameTimer?.cancel();
    _frameTimer = null;
    _ring.clear();
    return api.setCapture(false);
  }

  /// Errors carry this user ID until it is set to null.
  static Future<void> setUser(String? id) => api.setUser(id);

  /// Sends a handled `PatchPilotTestError` at once, for the console's setup
  /// checklist.
  static Future<void> sendTestError() => api.sendTestError();

  /// Sends the queued records now.
  static Future<void> flush() => api.flush();

  /// Deletes this installation's records on the device now, and on the server
  /// once it answers; counts already added to issues stay.
  static Future<void> deleteData() => api.deleteData();
}

/// Log records, reached through [Monitor.log].
///
/// Attribute values may be strings, booleans, ints or finite doubles; the
/// core drops any other value.
final class MonitorLog {
  const MonitorLog._();

  /// A `debug` record.
  Future<void> debug(
    String body, [
    Map<String, Object?> attributes = const {},
  ]) => Monitor.api.log('debug', body, attributes);

  /// An `info` record.
  Future<void> info(
    String body, [
    Map<String, Object?> attributes = const {},
  ]) => Monitor.api.log('info', body, attributes);

  /// A `warning` record.
  Future<void> warning(
    String body, [
    Map<String, Object?> attributes = const {},
  ]) => Monitor.api.log('warning', body, attributes);

  /// An `error` record.
  Future<void> error(
    String body, [
    Map<String, Object?> attributes = const {},
  ]) => Monitor.api.log('error', body, attributes);
}

class _ScreenObserver extends NavigatorObserver {
  void _screen(Route<dynamic>? route) {
    final name = route?.settings.name;
    if (name != null) unawaited(Monitor.addScreen(name));
  }

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      _screen(route);

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) =>
      _screen(newRoute);

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      _screen(previousRoute);
}
