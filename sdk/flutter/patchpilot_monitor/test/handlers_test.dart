import 'dart:ui';

import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_monitor/src/handlers.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late List<List<Object?>> reports;
  late List<Object> previousCalls;
  late FlutterExceptionHandler? savedFlutter;
  late ErrorCallback? savedPlatform;
  late UncaughtHandlers handlers;

  setUp(() {
    reports = [];
    previousCalls = [];
    savedFlutter = FlutterError.onError;
    savedPlatform = PlatformDispatcher.instance.onError;
    FlutterError.onError = previousCalls.add;
    PlatformDispatcher.instance.onError = (error, stack) {
      previousCalls.add(error);
      return true;
    };
    handlers = UncaughtHandlers(
      (type, message, trace, mechanism) =>
          reports.add([type, message, trace, mechanism]),
    )..install(isolate: false);
  });

  tearDown(() {
    FlutterError.onError = savedFlutter;
    PlatformDispatcher.instance.onError = savedPlatform;
  });

  test('FlutterError.onError reports, then calls the previous handler', () {
    final stack = StackTrace.fromString('#0      f (package:app/a.dart:1:1)');
    final details = FlutterErrorDetails(
      exception: StateError('boom'),
      stack: stack,
    );
    FlutterError.onError!(details);
    expect(reports, [
      ['StateError', 'Bad state: boom', '$stack', 'dartFlutter'],
    ]);
    expect(previousCalls, [details]);
  });

  test('silent Flutter errors are not reported but still passed on', () {
    final details = FlutterErrorDetails(exception: 'quiet', silent: true);
    FlutterError.onError!(details);
    expect(reports, isEmpty);
    expect(previousCalls, [details]);
  });

  test('PlatformDispatcher.onError passes the previous result through', () {
    final error = ArgumentError('bad');
    expect(
      PlatformDispatcher.instance.onError!(error, StackTrace.empty),
      isTrue,
    );
    expect(reports.single.last, 'dartPlatform');
    expect(previousCalls, [error]);
  });

  test('PlatformDispatcher.onError returns false with no previous handler', () {
    PlatformDispatcher.instance.onError = null;
    UncaughtHandlers((_, _, _, _) {}).install(isolate: false);
    expect(
      PlatformDispatcher.instance.onError!(Exception('x'), StackTrace.empty),
      isFalse,
    );
  });

  test('an error both handlers see is reported once', () {
    final error = StateError('twice');
    FlutterError.onError = (details) =>
        PlatformDispatcher.instance.onError!(details.exception, details.stack!);
    handlers.install(isolate: false);
    FlutterError.onError!(
      FlutterErrorDetails(exception: error, stack: StackTrace.empty),
    );
    expect(reports.map((r) => r.last), ['dartFlutter']);
  });

  test('isolate errors are reported, skipping a repeat of the last one', () {
    final error = StateError('iso');
    PlatformDispatcher.instance.onError!(error, StackTrace.empty);
    handlers.isolateError(['$error', '${StackTrace.empty}']);
    handlers.isolateError(['Bad state: other', '#0      f (a.dart:1:1)']);
    expect(reports, [
      ['StateError', 'Bad state: iso', '', 'dartPlatform'],
      [
        'IsolateError',
        'Bad state: other',
        '#0      f (a.dart:1:1)',
        'dartIsolate',
      ],
    ]);
  });
}
