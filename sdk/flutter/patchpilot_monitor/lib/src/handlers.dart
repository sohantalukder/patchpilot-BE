import 'dart:async';
import 'dart:isolate';

import 'package:flutter/foundation.dart';

/// Receives one uncaught error: its type, message, trace and mechanism.
typedef UncaughtReport = void Function(
  String type,
  String message,
  String? trace,
  String mechanism,
);

/// Reports uncaught Dart errors, each once, and calls the handlers installed
/// before it (ADR-0036 point 7).
final class UncaughtHandlers {
  /// Handlers that pass each uncaught error to [report].
  UncaughtHandlers(this.report);

  /// Called once per uncaught error.
  final UncaughtReport report;

  Object? _last;
  String? _lastText;

  /// Hooks `FlutterError.onError`, `PlatformDispatcher.instance.onError` and,
  /// when [isolate] is true, the root isolate's error listener.
  void install({bool isolate = true}) {
    final previousFlutter = FlutterError.onError;
    FlutterError.onError = (details) {
      if (!details.silent) {
        _error(details.exception, details.stack, 'dartFlutter');
      }
      previousFlutter?.call(details);
    };

    final dispatcher = PlatformDispatcher.instance;
    final previousPlatform = dispatcher.onError;
    dispatcher.onError = (error, stack) {
      _error(error, stack, 'dartPlatform');
      return previousPlatform?.call(error, stack) ?? false;
    };

    if (isolate) {
      Isolate.current.addErrorListener(RawReceivePort(isolateError).sendPort);
    }
  }

  /// Reports an isolate error message, `[error, stackString]`.
  ///
  /// Skipped when it repeats the last error the other handlers reported.
  @visibleForTesting
  void isolateError(Object? message) {
    final [Object? error, Object? stack] = message! as List<Object?>;
    final text = '$error\n$stack';
    if (text == _lastText) {
      _lastText = null;
      return;
    }
    report('IsolateError', '$error', stack as String?, 'dartIsolate');
  }

  /// Reports [error] unless it is the one just reported, as happens when an
  /// app's `FlutterError.onError` forwards to `PlatformDispatcher.onError`.
  void _error(Object error, StackTrace? stack, String mechanism) {
    if (identical(error, _last)) return;
    _last = error;
    _lastText = '$error\n$stack';
    scheduleMicrotask(() => _last = null);
    report(
      error.runtimeType.toString(),
      '$error',
      stack?.toString(),
      mechanism,
    );
  }
}
