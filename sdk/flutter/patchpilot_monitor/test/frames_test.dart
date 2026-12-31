import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_monitor/src/frames.dart';
import 'package:patchpilot_monitor/src/messages.g.dart';

const _jit = '''
#0      Cart.pay (package:shop/cart.dart:12:5)
#1      Cart.checkout.<anonymous closure> (package:shop/cart.dart:30:7)
#2      <asynchronous suspension>
#3      State.setState (package:flutter/src/widgets/framework.dart:1199:30)
#4      _rootRun (dart:async/zone.dart:1525)
#5      Helper.run (package:other/helper.dart:4:1)
#6      main (file:///app/lib/main.dart:8:3)
#7      Monitor.captureError (package:patchpilot_monitor/patchpilot_monitor.dart:90:5)
''';

List<Object?> _row(DartFrame f) => [
  f.function,
  f.file,
  f.line,
  f.column,
  f.inApp,
];

void main() {
  test('reads JIT lines, closures and dart: frames, skips async gaps', () {
    expect(parseFrames(_jit, null).map(_row), [
      ['Cart.pay', 'package:shop/cart.dart', 12, 5, true],
      [
        'Cart.checkout.<anonymous closure>',
        'package:shop/cart.dart',
        30,
        7,
        true,
      ],
      [
        'State.setState',
        'package:flutter/src/widgets/framework.dart',
        1199,
        30,
        false,
      ],
      ['_rootRun', 'dart:async/zone.dart', 1525, null, false],
      ['Helper.run', 'package:other/helper.dart', 4, 1, true],
      ['main', 'file:///app/lib/main.dart', 8, 3, true],
      [
        'Monitor.captureError',
        'package:patchpilot_monitor/patchpilot_monitor.dart',
        90,
        5,
        false,
      ],
    ]);
  });

  test('appPackage marks only its own package in the app', () {
    expect(parseFrames(_jit, 'shop').map((f) => f.inApp), [
      true,
      true,
      false,
      false,
      false,
      false,
      false,
    ]);
  });

  test('an obfuscated AOT trace gives no frames', () {
    const aot = '''
*** *** *** *** *** *** *** *** *** *** *** *** *** *** *** ***
pid: 4321, tid: 4350, name 1.ui
build_id: '6b2d2f1e0a8c4b5f9e7d3c1a2b4f6e8d'
isolate_dso_base: 7a8b800000, vm_dso_base: 7a8b800000
isolate_instructions: 7a8b8c0000, vm_instructions: 7a8b8b0000
#00 abs 0000007a8b8c1234 virt 0000000000123456 _kDartIsolateSnapshotInstructions+0x1234
#01 abs 0000007a8b8c5678 virt 000000000012789a _kDartIsolateSnapshotInstructions+0x5678
''';
    expect(parseFrames(aot, null), isEmpty);
  });

  test('keeps at most 50 frames, failing frame first', () {
    final trace = [
      for (var i = 0; i < 60; i++)
        '#$i      f$i (package:app/a.dart:${i + 1}:1)',
    ].join('\n');
    final frames = parseFrames(trace, null);
    expect(frames, hasLength(50));
    expect(frames.first.function, 'f0');
    expect(frames.last.function, 'f49');
  });

  test('cuts function and file to 512 bytes on a character boundary', () {
    final long = 'é' * 300;
    final f = parseFrames(
      '#0      $long (package:app/$long.dart:1:1)',
      null,
    ).single;
    expect(f.function, 'é' * 256);
    expect(f.file, 'package:app/${'é' * 250}');
  });
}
