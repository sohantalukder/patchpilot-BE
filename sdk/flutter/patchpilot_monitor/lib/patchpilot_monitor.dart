/// Logs, errors and sessions from Flutter apps to PatchPilot.
///
/// Every call goes to the PatchPilot native monitor core (Kotlin on Android,
/// Swift on iOS), which redacts, stores and sends the records. This package
/// only carries values across the platform channel.
library;

import 'dart:async';
import 'dart:developer' show NativeRuntime;

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'src/messages.g.dart';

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

  /// Starts the native core once and reports the Dart build ID.
  ///
  /// False when `PatchPilotMonitor.embedded.json` is missing or invalid, when
  /// this is a debug build without [sendDebug], or when the last three starts
  /// of this app version died during start-up.
  static Future<bool> start({bool sendDebug = false}) async {
    final started = await api.start(sendDebug, kDebugMode, version);
    final buildId = NativeRuntime.buildId;
    if (started && buildId != null) await api.setCode(buildId);
    return started;
  }

  /// Sets whether records may leave the device.
  static Future<void> setConsent(Consent consent) =>
      api.setConsent(consent.name);

  /// Adds a `step` to the steps sent with the next error.
  static Future<void> addStep(String body) => api.addStep(body);

  /// Adds a `screen` step and names the screen errors happen on.
  static Future<void> addScreen(String name) => api.addScreen(name);

  /// Records a handled error, with [stack] as its raw trace.
  ///
  /// The error's frames aren't parsed yet; the core cuts the trace to its
  /// size limit.
  static Future<void> captureError(Object error, [StackTrace? stack]) => api
      .captureError(error.runtimeType.toString(), '$error', stack?.toString());

  /// Errors carry this user ID until it is set to null.
  static Future<void> setUser(String? id) => api.setUser(id);

  /// Sends a handled `PatchPilotTestError` at once, for the console's setup
  /// checklist.
  static Future<void> sendTestError() => api.sendTestError();

  /// Sends the queued records now.
  static Future<void> flush() => api.flush();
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
