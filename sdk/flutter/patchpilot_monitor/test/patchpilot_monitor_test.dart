import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_monitor/patchpilot_monitor.dart';
import 'package:patchpilot_monitor/src/messages.g.dart';
import 'package:patchpilot_monitor/src/frame_ring.dart';
import 'package:patchpilot_monitor/src/screen.dart';

const captureScreenForTests = captureScreen;

final _onePixelPng = base64Decode(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==',
);

class FakeHostApi extends PatchPilotMonitorHostApi {
  final calls = <List<Object?>>[];
  final screenshots = <ScreenshotMessage?>[];
  final sentFrames = <List<FrameMessage>?>[];
  bool framesOk = true;
  bool started = true;
  bool allowed = true;

  @override
  Future<bool> start(
    bool sendDebug,
    bool debugBuild,
    String sdkVersion,
    bool accessibilityContext,
    List<String> integrations,
    Map<String, String> runtime,
  ) async {
    calls.add(['start', sendDebug, debugBuild, sdkVersion]);
    startExtras = [accessibilityContext, integrations, runtime];
    return started;
  }

  List<Object?> startExtras = [];

  @override
  Future<void> setConsent(String consent) async =>
      calls.add(['setConsent', consent]);

  @override
  Future<void> log(
    String severity,
    String body,
    Map<String, Object?> attributes,
  ) async => calls.add(['log', severity, body, attributes]);

  @override
  Future<void> addStep(String body) async => calls.add(['addStep', body]);

  @override
  Future<void> addScreen(String name) async => calls.add(['addScreen', name]);

  @override
  Future<void> addTap(String? target) async => calls.add(['addTap', target]);

  @override
  Future<void> recordHttp(
    String method,
    String? host,
    String path,
    int? status,
    int startMs,
    int durationMs,
    String? failure,
  ) async => calls.add([
    'recordHttp',
    method,
    host,
    path,
    status,
    startMs,
    durationMs,
    failure,
  ]);

  @override
  Future<void> captureError(
    String type,
    String message,
    List<DartFrame> frames,
    bool handled,
    String mechanism,
    String? rawTrace,
    bool fatal,
    ScreenshotMessage? screenshot,
    List<FrameMessage>? ring,
  ) async {
    screenshots.add(screenshot);
    sentFrames.add(ring);
    calls.add([
      'captureError',
      type,
      message,
      [for (final f in frames) f.file],
      handled,
      mechanism,
      rawTrace,
      fatal,
    ]);
  }

  @override
  Future<void> setCapture(bool on) async => calls.add(['setCapture', on]);

  @override
  Future<bool> captureAllowed() async => allowed;

  @override
  Future<bool> framesAllowed() async => framesOk;

  @override
  Future<void> setUser(String? id) async => calls.add(['setUser', id]);

  @override
  Future<void> setCode(String dartBuildId) async =>
      calls.add(['setCode', dartBuildId]);

  @override
  Future<void> sendTestError() async => calls.add(['sendTestError']);

  @override
  Future<void> flush() async => calls.add(['flush']);

  @override
  Future<void> deleteData() async => calls.add(['deleteData']);
}

void main() {
  late FakeHostApi api;

  setUp(() => Monitor.api = api = FakeHostApi());

  test('start passes the options and plugin version', () async {
    expect(await Monitor.start(sendDebug: true), isTrue);
    expect(api.calls.first, ['start', true, true, Monitor.version]);
    expect(api.calls.where((c) => c.first == 'setCode'), isEmpty);
    expect(api.startExtras[0], isFalse);
    expect(api.startExtras[1], Monitor.integrations);
    final runtime = api.startExtras[2] as Map<String, String>;
    expect(runtime['name'], 'flutter');
    expect(runtime['engine'], 'dart');
    expect(runtime['mode'], 'debug');
    expect(runtime['engineVersion'], matches(RegExp(r'^\d+\.\d+')));
  });

  test('start passes accessibilityContext when the app turns it on', () async {
    await Monitor.start(accessibilityContext: true);
    expect(api.startExtras[0], isTrue);
  });

  test('start returns false when the core does not start', () async {
    api.started = false;
    expect(await Monitor.start(), isFalse);
    expect(api.calls, [
      ['start', false, true, Monitor.version],
    ]);
  });

  test('start installs handlers that send uncaught errors unhandled', () async {
    final saved = FlutterError.onError;
    addTearDown(() => FlutterError.onError = saved);
    await Monitor.start(appPackage: 'shop');
    api.calls.clear();
    FlutterError.onError!(
      FlutterErrorDetails(
        exception: StateError('build'),
        stack: StackTrace.fromString(
          '#0      Cart.build (package:shop/cart.dart:3:1)\n'
          '#1      Other.f (package:other/o.dart:1:1)',
        ),
      ),
    );
    expect(api.calls, [
      [
        'captureError',
        'StateError',
        'Bad state: build',
        ['package:shop/cart.dart', 'package:other/o.dart'],
        false,
        'dartFlutter',
        null,
        false,
      ],
    ]);
  });

  test('log sends each severity with its attributes', () async {
    await Monitor.log.debug('d');
    await Monitor.log.info('i', {'n': 1});
    await Monitor.log.warning('Cart was empty', {'cartId': 'c-1', 'ok': true});
    await Monitor.log.error('e', {'ratio': 0.5});
    expect(api.calls, [
      ['log', 'debug', 'd', <String, Object?>{}],
      [
        'log',
        'info',
        'i',
        {'n': 1},
      ],
      [
        'log',
        'warning',
        'Cart was empty',
        {'cartId': 'c-1', 'ok': true},
      ],
      [
        'log',
        'error',
        'e',
        {'ratio': 0.5},
      ],
    ]);
  });

  test(
    'captureError sends frames, handled and the captured mechanism',
    () async {
      final jit = StackTrace.fromString(
        '#0      Cart.pay (package:shop/cart.dart:12:5)\n'
        '#1      _rootRun (dart:async/zone.dart:1525:13)\n',
      );
      final aot = StackTrace.fromString(
        '*** *** *** *** *** *** *** *** *** *** *** *** *** *** *** ***\n'
        'pid: 1, tid: 2, name 1.ui\n'
        '#00 abs 0000007a8b8c1234 virt 0000000000123456 _kDartIsolateSnapshotInstructions+0x1234\n',
      );
      await Monitor.captureError(StateError('cart empty'), jit);
      await Monitor.captureError(const FormatException('bad'));
      await Monitor.captureError('x', aot);
      expect(api.calls, [
        [
          'captureError',
          'StateError',
          'Bad state: cart empty',
          ['package:shop/cart.dart', 'dart:async/zone.dart'],
          true,
          'captured',
          null,
          false,
        ],
        [
          'captureError',
          'FormatException',
          'FormatException: bad',
          <String?>[],
          true,
          'captured',
          null,
          false,
        ],
        [
          'captureError',
          'String',
          'x',
          <String?>[],
          true,
          'captured',
          '$aot',
          false,
        ],
      ]);
    },
  );

  test('the other calls pass their values through', () async {
    await Monitor.setConsent(Consent.granted);
    await Monitor.addStep('Tapped Pay');
    await Monitor.addScreen('/cart');
    await Monitor.setUser('u-1');
    await Monitor.setUser(null);
    await Monitor.sendTestError();
    await Monitor.flush();
    await Monitor.deleteData();
    expect(api.calls, [
      ['setConsent', 'granted'],
      ['addStep', 'Tapped Pay'],
      ['addScreen', '/cart'],
      ['setUser', 'u-1'],
      ['setUser', null],
      ['sendTestError'],
      ['flush'],
      ['deleteData'],
    ]);
  });

  test(
    'taps and HTTP calls go to the core for tracing, without the query',
    () async {
      final start = DateTime.fromMillisecondsSinceEpoch(1798675200000);
      await Monitor.addTap('Pay');
      await Monitor.recordHttp(
        'POST',
        Uri.parse('https://api.example.com/v1/checkout?token=1#x'),
        status: 504,
        start: start,
        duration: const Duration(milliseconds: 30000),
      );
      await Monitor.recordHttp(
        'GET',
        Uri.parse('/v1/cart'),
        start: start,
        duration: Duration.zero,
        failure: 'timeout',
      );
      expect(api.calls, [
        ['addTap', 'Pay'],
        [
          'recordHttp',
          'POST',
          'api.example.com',
          '/v1/checkout',
          504,
          1798675200000,
          30000,
          null,
        ],
        [
          'recordHttp',
          'GET',
          null,
          '/v1/cart',
          null,
          1798675200000,
          0,
          'timeout',
        ],
      ]);
    },
  );

  test('screenshots go with errors only after startCapture and while the core allows them', () async {
    final shot = ScreenshotMessage(png: Uint8List(1), masks: []);
    Monitor.captureScreenshot = ({int maxSide = 1280}) async => shot;
    addTearDown(() => Monitor.captureScreenshot = captureScreenForTests);
    await Monitor.captureError('before');
    await Monitor.startCapture();
    await Monitor.captureError('on');
    api.allowed = false;
    await Monitor.captureError('not allowed');
    api.allowed = true;
    await Monitor.stopCapture();
    await Monitor.captureError('stopped');
    expect(api.screenshots, [null, shot, null, null]);
    expect(api.calls.where((c) => c.first == 'setCapture'), [
      ['setCapture', true],
      ['setCapture', false],
    ]);
  });

  test(
    'the frame ring sends the frames before an error, then empties',
    () async {
      var n = 0;
      Monitor.captureScreenshot = ({int maxSide = 1280}) async =>
          ScreenshotMessage(png: Uint8List.fromList([n++ ~/ 2]), masks: []);
      addTearDown(() => Monitor.captureScreenshot = captureScreenForTests);
      await Monitor.startCapture();
      addTearDown(Monitor.stopCapture);
      for (var i = 0; i < 4; i++) {
        await Monitor.tickFrame();
      }
      api.allowed = false;
      await Monitor.captureError('first');
      await Monitor.captureError('second');
      expect(api.sentFrames.first?.length, 2);
      expect(api.sentFrames.last, isNull);
      api.framesOk = false;
      await Monitor.tickFrame();
      await Monitor.captureError('not allowed');
      expect(api.sentFrames.last, isNull);
    },
  );

  test('a tick that overlaps a slow capture is skipped', () async {
    var captures = 0;
    Monitor.captureScreenshot = ({int maxSide = 1280}) async {
      captures++;
      await Future<void>.delayed(const Duration(milliseconds: 20));
      return ScreenshotMessage(png: Uint8List.fromList([captures]), masks: []);
    };
    addTearDown(() => Monitor.captureScreenshot = captureScreenForTests);
    await Monitor.startCapture();
    addTearDown(Monitor.stopCapture);
    await Future.wait([Monitor.tickFrame(), Monitor.tickFrame()]);
    expect(captures, 1);
  });

  test('FrameRing drops repeats and frames older than 30 seconds', () {
    var now = DateTime(2027);
    final ring = FrameRing(() => now);
    ring
      ..add(Uint8List.fromList([1]))
      ..add(Uint8List.fromList([1]));
    now = now.add(const Duration(seconds: 20));
    ring.add(Uint8List.fromList([2]));
    now = now.add(const Duration(seconds: 15));
    expect([for (final f in ring.take()) f.msBefore], [15000]);
    expect(ring.take(), isEmpty);
  });

  testWidgets(
    'masks cover text, inputs and images, always secure fields, and follow MonitorMask and MonitorUnmask',
    (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              children: [
                const Text('Balance 1,200'),
                const TextField(),
                const TextField(obscureText: true),
                Image.memory(_onePixelPng, width: 10, height: 10),
                const MonitorUnmask(child: Text('Welcome')),
                const MonitorUnmask(child: TextField(obscureText: true)),
                const MonitorMask(child: SizedBox(width: 30, height: 30)),
              ],
            ),
          ),
        ),
      );
      final kinds = masksOf(
        tester.renderObject<RenderBox>(find.byType(Scaffold)),
      ).map((m) => m.kind).toList();
      expect(kinds, ['text', 'input', 'secure', 'image', 'secure', 'custom']);
    },
  );

  testWidgets('navigatorObserver adds named routes as screens', (tester) async {
    final key = GlobalKey<NavigatorState>();
    await tester.pumpWidget(
      MaterialApp(
        navigatorKey: key,
        navigatorObservers: [Monitor.navigatorObserver],
        initialRoute: '/',
        routes: {
          '/': (_) => const Text('home'),
          '/cart': (_) => const Text('cart'),
          '/pay': (_) => const Text('pay'),
        },
      ),
    );
    key.currentState!.pushNamed('/cart');
    await tester.pumpAndSettle();
    key.currentState!.push(
      MaterialPageRoute<void>(builder: (_) => const Text('unnamed')),
    );
    await tester.pumpAndSettle();
    key.currentState!.pop();
    await tester.pumpAndSettle();
    key.currentState!.pushReplacementNamed('/pay');
    await tester.pumpAndSettle();
    key.currentState!.pop();
    await tester.pumpAndSettle();
    expect(api.calls, [
      ['addScreen', '/'],
      ['addScreen', '/cart'],
      ['addScreen', '/cart'],
      ['addScreen', '/pay'],
      ['addScreen', '/'],
    ]);
  });
}
