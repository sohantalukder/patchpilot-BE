import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_monitor/patchpilot_monitor.dart';
import 'package:patchpilot_monitor/src/messages.g.dart';

class FakeHostApi extends PatchPilotMonitorHostApi {
  final calls = <List<Object?>>[];
  bool started = true;

  @override
  Future<bool> start(bool sendDebug, bool debugBuild, String sdkVersion) async {
    calls.add(['start', sendDebug, debugBuild, sdkVersion]);
    return started;
  }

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
  Future<void> captureError(
    String type,
    String message,
    List<DartFrame> frames,
    bool handled,
    String mechanism,
    String? rawTrace,
    bool fatal,
  ) async => calls.add([
    'captureError',
    type,
    message,
    [for (final f in frames) f.file],
    handled,
    mechanism,
    rawTrace,
    fatal,
  ]);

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
