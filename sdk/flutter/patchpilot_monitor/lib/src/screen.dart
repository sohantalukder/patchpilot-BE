import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

import 'messages.g.dart';

/// The longest side of a screenshot, in pixels (monitor-v1 "Screenshots").
const maxScreenshotSide = 1280;

const _maskColor = Color(0xFF2B3036);
const _always = {'secure', 'web', 'video', 'custom'};

final _screenKey = GlobalKey(debugLabel: 'MonitorScreen');

/// The part of the app screenshots show.
///
/// Wrap the app once, usually in `MaterialApp.builder`. Without it no
/// screenshot is taken.
class MonitorScreen extends StatelessWidget {
  /// Shows [child] and lets the monitor capture it.
  const MonitorScreen({super.key, required this.child});

  /// The app.
  final Widget child;

  @override
  Widget build(BuildContext context) =>
      RepaintBoundary(key: _screenKey, child: child);
}

/// Masks [child] whole in screenshots, whatever it draws.
class MonitorMask extends SingleChildRenderObjectWidget {
  /// Masks [child].
  const MonitorMask({super.key, required super.child});

  @override
  RenderObject createRenderObject(BuildContext context) => _MaskBox();
}

/// Lifts the default masking of text, inputs and images for [child].
///
/// Secure fields, platform views and video stay masked.
class MonitorUnmask extends SingleChildRenderObjectWidget {
  /// Unmasks [child].
  const MonitorUnmask({super.key, required super.child});

  @override
  RenderObject createRenderObject(BuildContext context) => _UnmaskBox();
}

class _MaskBox extends RenderProxyBox {}

class _UnmaskBox extends RenderProxyBox {}

/// The boxes to paint over, in [root]'s logical pixels, from the render tree.
///
/// It walks the children semantics would visit, so routes and pages that
/// aren't on screen are skipped.
@visibleForTesting
List<MaskMessage> masksOf(RenderBox root) {
  final out = <MaskMessage>[];
  final bounds = Offset.zero & root.size;
  void add(RenderObject o, String kind) {
    if (o is! RenderBox || !o.hasSize) return;
    final r = MatrixUtils.transformRect(
      o.getTransformTo(root),
      Offset.zero & o.size,
    ).intersect(bounds);
    if (r.width < 1 || r.height < 1) return;
    out.add(
      MaskMessage(
        x: r.left.floor(),
        y: r.top.floor(),
        w: r.width.ceil(),
        h: r.height.ceil(),
        kind: kind,
      ),
    );
  }

  void walk(RenderObject o, bool unmasked) {
    if (o is RenderOpacity && o.opacity == 0) return;
    final kind = o is _MaskBox ? 'custom' : _kindOf(o);
    if (kind != null && (_always.contains(kind) || !unmasked)) {
      add(o, kind);
      return;
    }
    final next = unmasked || o is _UnmaskBox;
    o.visitChildrenForSemantics((c) => walk(c, next));
  }

  root.visitChildrenForSemantics((c) => walk(c, false));
  return out;
}

String? _kindOf(RenderObject o) => switch (o) {
  RenderEditable(:final obscureText) => obscureText ? 'secure' : 'input',
  RenderParagraph() => 'text',
  RenderImage() => 'image',
  PlatformViewRenderBox() || RenderAndroidView() || RenderUiKitView() => 'web',
  TextureBox() => 'video',
  _ => null,
};

bool _sameMasks(List<MaskMessage> a, List<MaskMessage> b) {
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    final (x, y) = (a[i], b[i]);
    if (x.x != y.x || x.y != y.y || x.w != y.w || x.h != y.h) return false;
    if (x.kind != y.kind) return false;
  }
  return true;
}

/// Captures [MonitorScreen] with its masks painted over, as a PNG at most
/// [maxSide] pixels on its longer side.
///
/// Waits for the current frame to end first, at most 500 ms. Null when there
/// is no [MonitorScreen], when the masks changed while the pixels were read,
/// or when anything failed.
Future<ScreenshotMessage?> captureScreen({
  int maxSide = maxScreenshotSide,
}) async {
  try {
    await SchedulerBinding.instance.endOfFrame.timeout(
      const Duration(milliseconds: 500),
    );
    final root = _screenKey.currentContext?.findRenderObject();
    if (root is! RenderRepaintBoundary || !root.attached || !root.hasSize) {
      return null;
    }
    final size = root.size;
    if (size.isEmpty) return null;
    final before = masksOf(root);
    final dpr = ui.PlatformDispatcher.instance.views.first.devicePixelRatio;
    final ratio = math.min(dpr, maxSide / size.longestSide);
    final image = await root.toImage(pixelRatio: ratio);
    if (!root.attached || !_sameMasks(before, masksOf(root))) {
      image.dispose();
      return null;
    }
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder)..drawImage(image, Offset.zero, Paint());
    final paint = Paint()..color = _maskColor;
    final scaled = [
      for (final m in before)
        MaskMessage(
          x: (m.x * ratio).floor(),
          y: (m.y * ratio).floor(),
          w: math.max(1, (m.w * ratio).ceil()),
          h: math.max(1, (m.h * ratio).ceil()),
          kind: m.kind,
        ),
    ];
    for (final m in scaled) {
      canvas.drawRect(
        Rect.fromLTWH(
          m.x.toDouble(),
          m.y.toDouble(),
          m.w.toDouble(),
          m.h.toDouble(),
        ),
        paint,
      );
    }
    final masked = await recorder.endRecording().toImage(
      image.width,
      image.height,
    );
    image.dispose();
    final png = await masked.toByteData(format: ui.ImageByteFormat.png);
    masked.dispose();
    if (png == null) return null;
    return ScreenshotMessage(png: png.buffer.asUint8List(), masks: scaled);
  } on Object {
    return null;
  }
}
