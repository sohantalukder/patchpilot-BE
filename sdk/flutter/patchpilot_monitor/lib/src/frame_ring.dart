import 'package:flutter/foundation.dart';

import 'messages.g.dart';

/// The longest side of a frame, in pixels (monitor-v1 "Frames").
const maxFrameSide = 480;

/// The frames of the last 30 seconds, kept in Dart memory only.
///
/// A frame identical to the one before it is skipped; at most 30 are kept.
class FrameRing {
  /// An empty ring reading time from [now].
  FrameRing([DateTime Function()? now]) : _now = now ?? DateTime.now;

  final DateTime Function() _now;
  final _frames = <(DateTime, Uint8List)>[];

  /// Adds a frame unless it repeats the last one.
  void add(Uint8List png) {
    if (_frames.isNotEmpty && listEquals(_frames.last.$2, png)) return;
    _frames.add((_now(), png));
    _trim();
  }

  /// The frames of the last 30 seconds, oldest first; the ring is emptied.
  List<FrameMessage> take() {
    _trim();
    final now = _now();
    final out = [
      for (final (t, png) in _frames)
        FrameMessage(png: png, msBefore: now.difference(t).inMilliseconds),
    ];
    _frames.clear();
    return out;
  }

  /// Forgets every frame.
  void clear() => _frames.clear();

  void _trim() {
    final now = _now();
    while (_frames.isNotEmpty &&
        (now.difference(_frames.first.$1).inMilliseconds > 30000 ||
            _frames.length > 30)) {
      _frames.removeAt(0);
    }
  }
}
