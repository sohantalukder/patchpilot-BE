import 'dart:convert';

import 'messages.g.dart';

final _frameLine = RegExp(r'^#\d+\s+(.+) \((.+?)(?::(\d+))?(?::(\d+))?\)$');

/// Packages whose frames are not in the app when no app package is given.
const _notInApp = [
  'dart:',
  'package:flutter/',
  'package:flutter_test/',
  'package:patchpilot_monitor/',
];

/// Parses a Dart stack [trace] into at most 50 frames, failing frame first.
///
/// Reads the `#0      Foo.bar (package:app/foo.dart:12:5)` lines of JIT and
/// non-obfuscated AOT traces and skips every other line, so an obfuscated or
/// `--split-debug-info` trace (only `#00 abs … virt …` lines) gives none.
///
/// A frame is in the app when its file is under `package:<appPackage>/`, or,
/// with no [appPackage], when it is outside `dart:`, Flutter and this plugin.
List<DartFrame> parseFrames(String trace, String? appPackage) {
  final frames = <DartFrame>[];
  for (final line in LineSplitter.split(trace)) {
    final m = _frameLine.firstMatch(line.trim());
    if (m == null) continue;
    final file = m[2]!;
    frames.add(
      DartFrame(
        function: _cut(m[1]!),
        file: _cut(file),
        line: int.tryParse(m[3] ?? ''),
        column: int.tryParse(m[4] ?? ''),
        inApp: appPackage != null
            ? file.startsWith('package:$appPackage/')
            : !_notInApp.any(file.startsWith),
      ),
    );
    if (frames.length == 50) break;
  }
  return frames;
}

/// [s] cut to at most 512 UTF-8 bytes, on a character boundary.
String _cut(String s) {
  if (s.length <= 170) return s;
  final bytes = utf8.encode(s);
  if (bytes.length <= 512) return s;
  var end = 512;
  while (bytes[end] & 0xC0 == 0x80) {
    end--;
  }
  return utf8.decode(bytes.sublist(0, end));
}
