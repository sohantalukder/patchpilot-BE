import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

/// What a tap on a signed screen asks the app to do.
///
/// [kind] is `navigate` (a route for the app's router), `openUrl` (an https
/// URL the native SDK checked) or `call` (a handler the app registered, with
/// [args]). The SDK never acts on its own.
@immutable
class ScreenAction {
  /// Creates an action.
  const ScreenAction(this.kind, this.value, [this.args = const {}]);

  /// `navigate`, `openUrl` or `call`.
  final String kind;

  /// The route, URL or handler name.
  final String value;

  /// A call's args: strings, ints and bools.
  final Map<String, Object?> args;

  static ScreenAction? _from(Object? json) {
    if (json is! Map<String, Object?>) return null;
    if (json['navigate'] case final String r) {
      return ScreenAction('navigate', r);
    }
    if (json['openUrl'] case final String u) {
      return ScreenAction('openUrl', u);
    }
    return ScreenAction(
      'call',
      json['call']! as String,
      (json['args'] as Map<String, Object?>?) ?? const {},
    );
  }

  @override
  bool operator ==(Object other) =>
      other is ScreenAction &&
      other.kind == kind &&
      other.value == value &&
      mapEquals(other.args, args);

  @override
  int get hashCode => Object.hash(kind, value, args.length);

  @override
  String toString() => 'ScreenAction($kind, $value, $args)';
}

/// A signed UI screen (ADR-0035) that the native SDK verified, parsed and
/// resolved.
///
/// [root] is a node of ui-v1's resolved form: `type`, `props` with every
/// value filled in, `children` on containers and an optional `action`.
@immutable
class SignedScreen {
  /// Creates a screen from its resolved JSON.
  const SignedScreen(this.id, this.catalog, this.root);

  /// Reads the resolved JSON the native SDK sends.
  factory SignedScreen.fromJson(String text) {
    final m = jsonDecode(text) as Map<String, Object?>;
    return SignedScreen(
      m['screen']! as String,
      m['catalog']! as int,
      m['root']! as Map<String, Object?>,
    );
  }

  /// The screen ID, the resource `ui/<id>.json`.
  final String id;

  /// The catalog version the screen needs.
  final int catalog;

  /// The root component.
  final Map<String, Object?> root;
}

/// Draws a registered custom component from its args and action.
typedef CustomComponent = Widget Function(
  BuildContext context,
  Map<String, Object?> args,
  ScreenAction? action,
);

/// Draws a signed screen with the app's [Theme], or [fallback].
///
/// [fallback] is the app's built-in screen. It is drawn when [screen] is
/// null or names a custom component missing from [custom] (ui-v1's
/// `component` refusal). Taps go to [onAction]; an `openUrl` action should
/// go to the app's own URL handling. It doesn't scroll: wrap it in a
/// scroll view when it is a whole screen, or place it inside one.
class PatchPilotScreen extends StatelessWidget {
  /// Creates the widget.
  const PatchPilotScreen({
    super.key,
    required this.screen,
    required this.onAction,
    required this.fallback,
    this.custom = const {},
  });

  /// The screen from [PatchPilotData.screen], or null.
  final SignedScreen? screen;

  /// Receives every tap's action.
  final ValueChanged<ScreenAction> onAction;

  /// The app's built-in screen.
  final Widget fallback;

  /// Custom components the app registered, by name.
  final Map<String, CustomComponent> custom;

  /// True when every custom component in [node]'s tree is in [names].
  @visibleForTesting
  static bool customsRegistered(Map<String, Object?> node, Set<String> names) {
    if (node['type'] == 'custom') {
      return names.contains((node['props']! as Map)['name']);
    }
    final children = (node['children'] as List<Object?>?) ?? const [];
    return children.every(
      (c) => customsRegistered(c! as Map<String, Object?>, names),
    );
  }

  @override
  Widget build(BuildContext context) {
    final s = screen;
    if (s == null || !customsRegistered(s.root, custom.keys.toSet())) {
      return fallback;
    }
    return _node(context, s.root);
  }

  Widget _node(BuildContext context, Map<String, Object?> n) {
    final theme = Theme.of(context);
    final p = n['props']! as Map<String, Object?>;
    final action = ScreenAction._from(n['action']);
    final children = ((n['children'] as List<Object?>?) ?? const [])
        .map((c) => _node(context, c! as Map<String, Object?>))
        .toList();
    double d(String k) => (p[k] as int? ?? 0).toDouble();
    return switch (n['type']) {
      'text' => _tap(
        action,
        Text(
          p['value']! as String,
          style:
              switch (p['style']) {
                'title' => theme.textTheme.titleLarge,
                'headline' => theme.textTheme.headlineSmall,
                'caption' => theme.textTheme.bodySmall,
                _ => theme.textTheme.bodyLarge,
              }?.copyWith(
                color: switch (p['tone']) {
                  'muted' => theme.colorScheme.onSurfaceVariant,
                  'accent' => theme.colorScheme.primary,
                  'danger' => theme.colorScheme.error,
                  _ => theme.colorScheme.onSurface,
                },
              ),
        ),
      ),
      'image' => _tap(action, _image(p)),
      'button' => switch (p['style']) {
        'secondary' => OutlinedButton(
          onPressed: () => onAction(action!),
          child: Text(p['label']! as String),
        ),
        'plain' => TextButton(
          onPressed: () => onAction(action!),
          child: Text(p['label']! as String),
        ),
        _ => FilledButton(
          onPressed: () => onAction(action!),
          child: Text(p['label']! as String),
        ),
      },
      'column' => Padding(
        padding: EdgeInsets.all(d('padding')),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          spacing: d('gap'),
          crossAxisAlignment: switch (p['align']) {
            'center' => CrossAxisAlignment.center,
            'end' => CrossAxisAlignment.end,
            'stretch' => CrossAxisAlignment.stretch,
            _ => CrossAxisAlignment.start,
          },
          children: children,
        ),
      ),
      'row' => _row(p, d, children),
      'stack' => Padding(
        padding: EdgeInsets.all(d('padding')),
        child: Stack(children: children),
      ),
      'card' => Card(
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: action == null ? null : () => onAction(action),
          child: Padding(
            padding: EdgeInsets.all(d('padding')),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: children,
            ),
          ),
        ),
      ),
      'list' => Column(
        spacing: d('gap'),
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: children,
      ),
      'spacer' => SizedBox.square(dimension: d('size')),
      'divider' => const Divider(),
      _ => custom[p['name']]!(
        context,
        (p['args'] as Map<String, Object?>?) ?? const {},
        action,
      ),
    };
  }

  Widget _row(
    Map<String, Object?> p,
    double Function(String) d,
    List<Widget> children,
  ) {
    final row = Row(
      mainAxisSize: MainAxisSize.min,
      spacing: d('gap'),
      crossAxisAlignment: switch (p['align']) {
        'center' => CrossAxisAlignment.center,
        'end' => CrossAxisAlignment.end,
        'stretch' => CrossAxisAlignment.stretch,
        _ => CrossAxisAlignment.start,
      },
      children: children,
    );
    return Padding(
      padding: EdgeInsets.all(d('padding')),
      child: p['align'] == 'stretch' ? IntrinsicHeight(child: row) : row,
    );
  }

  Widget _image(Map<String, Object?> p) {
    final alt = p['alt']! as String;
    final (w, h) = (p['width'] as int?, p['height'] as int?);
    final Widget image = Image.file(
      File(p['file']! as String),
      fit: BoxFit.contain,
      semanticLabel: alt,
      errorBuilder: (_, _, _) => Semantics(label: alt, image: true),
    );
    return w != null && h != null
        ? AspectRatio(aspectRatio: w / h, child: image)
        : image;
  }

  Widget _tap(ScreenAction? action, Widget child) {
    if (action == null) return child;
    return Semantics(
      button: true,
      child: InkWell(
        onTap: () => onAction(action),
        child: ConstrainedBox(
          constraints: const BoxConstraints(
            minHeight: kMinInteractiveDimension,
          ),
          child: Align(
            alignment: Alignment.centerLeft,
            widthFactor: 1,
            child: child,
          ),
        ),
      ),
    );
  }
}
