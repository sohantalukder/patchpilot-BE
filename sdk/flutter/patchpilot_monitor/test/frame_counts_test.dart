import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_monitor/src/frame_counts.dart';

void main() {
  test('counts slow and frozen frames at the display rate', () {
    const ms = Duration(milliseconds: 1);
    final spans = [ms * 10, ms * 20, ms * 30, ms * 800];
    expect(countFrames(spans, 60), (total: 4, slow: 2, frozen: 1));
    expect(countFrames(spans, 120), (total: 4, slow: 3, frozen: 1));
    expect(countFrames(spans, 0), (
      total: 4,
      slow: 2,
      frozen: 1,
    ), reason: 'an unknown rate is 60 Hz');
    expect(countFrames(const [], 60), (total: 0, slow: 0, frozen: 0));
  });
}
