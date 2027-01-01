import 'dart:ui';

import 'package:flutter/scheduler.dart';

/// A batch of frames: how many were drawn, how many were slow and how many frozen.
typedef FrameCounts = ({int total, int slow, int frozen});

/// Counts frames whose build and raster took [spans]: slow over 1.5 frame
/// intervals at [refreshRate], frozen over 700 ms (ADR-0050 §2).
FrameCounts countFrames(Iterable<Duration> spans, double refreshRate) {
  final interval = 1e6 / (refreshRate >= 1 ? refreshRate : 60);
  var total = 0, slow = 0, frozen = 0;
  for (final d in spans) {
    total++;
    if (d.inMicroseconds > 1.5 * interval) slow++;
    if (d.inMilliseconds > 700) frozen++;
  }
  return (total: total, slow: slow, frozen: frozen);
}

/// Reports Flutter's frame timings to the core as they arrive (about once a
/// second while frames are drawn), because the platform can't see Flutter's
/// frames.
void watchFrames(void Function(FrameCounts counts) report) {
  SchedulerBinding.instance.addTimingsCallback((List<FrameTiming> timings) {
    final views = PlatformDispatcher.instance.views;
    final rate = views.isEmpty ? 60.0 : views.first.display.refreshRate;
    final counts = countFrames(timings.map((t) => t.totalSpan), rate);
    if (counts.total > 0) report(counts);
  });
}
