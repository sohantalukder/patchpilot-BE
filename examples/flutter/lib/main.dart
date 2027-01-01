import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:patchpilot_data/patchpilot_data.dart';
import 'package:patchpilot_monitor/patchpilot_monitor.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Monitor.start(
    sendDebug: true,
    appPackage: 'patchpilot_data_demo',
    accessibilityContext: true,
  );
  runApp(
    MaterialApp(
      title: 'PatchPilot Data',
      navigatorObservers: [Monitor.navigatorObserver],
      builder: (context, child) => MonitorScreen(child: child!),
      home: const DemoPage(),
    ),
  );
}

/// The values the screen shows, read once per load from the native SDK.
class DemoValues {
  /// Reads every value the demo shows.
  static Future<DemoValues> load(PatchPilotData data) async {
    final promo = await data.resource('img/promo.png');
    final catalog = await data.resource('catalog.json');
    return DemoValues._(
      title: await data.getString('home.title') ?? 'Welcome',
      revision: await data.revisionId() ?? 'embedded defaults',
      bannerEnabled: await data.getBool('banner.enabled') ?? false,
      bannerColor: await data.getString('banner.color') ?? '#9E9E9E',
      maxItems: await data.getInt('maxItems') ?? 0,
      ratio: await data.getDouble('ratio') ?? 0,
      theme: await data.getJson('theme'),
      checkout: (await data.flag('checkout.v2'))?.variant,
      promo: promo,
      catalog: catalog == null ? null : await catalog.readAsString(),
      screen: await data.screen('promo'),
      screenFailure: await data.screenFailure('promo'),
    );
  }

  DemoValues._({
    required this.title,
    required this.revision,
    required this.bannerEnabled,
    required this.bannerColor,
    required this.maxItems,
    required this.ratio,
    required this.theme,
    required this.checkout,
    required this.promo,
    required this.catalog,
    required this.screen,
    required this.screenFailure,
  });

  /// `home.title`.
  final String title;

  /// The active revision ID, or "embedded defaults".
  final String revision;

  /// `banner.enabled`.
  final bool bannerEnabled;

  /// `banner.color` as `#RRGGBB`.
  final String bannerColor;

  /// `maxItems`.
  final int maxItems;

  /// `ratio`.
  final double ratio;

  /// `theme`, decoded.
  final Object? theme;

  /// The `checkout.v2` variant, or null when no signed revision defines it.
  final String? checkout;

  /// The promo image file of the active revision.
  final File? promo;

  /// The catalog JSON text of the active revision.
  final String? catalog;

  /// The signed UI screen `ui/promo.json` (ADR-0035), or null.
  final SignedScreen? screen;

  /// Why [screen] is null.
  final String? screenFailure;
}

/// One screen: config values, the flagged checkout section, both resources and a Refresh button.
class DemoPage extends StatefulWidget {
  /// Creates the page.
  const DemoPage({super.key});

  @override
  State<DemoPage> createState() => _DemoPageState();
}

class _DemoPageState extends State<DemoPage> {
  final _data = PatchPilotData.instance;
  late Future<DemoValues> _values = DemoValues.load(_data);
  String _status = 'Not refreshed yet';

  /// The last action a tap on the signed screen handed to the app.
  ///
  /// A real app would route `navigate`, open `openUrl` and run its `call`
  /// handlers.
  String _screenAction = 'none';
  bool _refreshing = false;

  /// Runs Refresh once at launch when the iOS host says PATCHPILOT_DEMO_REFRESH is set.
  ///
  /// It is for scripted runs: the iOS simulator has no tap command. Android has
  /// no such channel, so the call fails there and nothing happens.
  @override
  void initState() {
    super.initState();
    // One session report per launch, for the dashboard's insights (ADR-0039).
    _data.reportSession();
    const MethodChannel('patchpilot_data_demo/launch')
        .invokeMethod<bool>('refreshAtLaunch')
        .then((yes) {
          if (yes == true && mounted) _refresh();
        }, onError: (_) {});
  }

  Future<void> _refresh() async {
    setState(() => _refreshing = true);
    final r = await _data.refresh();
    setState(() {
      _status = [r.status, ?r.error].join(' ');
      _refreshing = false;
      _values = DemoValues.load(_data);
    });
  }

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return Scaffold(
      body: SafeArea(
        child: FutureBuilder<DemoValues>(
          future: _values,
          builder: (context, snap) {
            final v = snap.data;
            if (v == null) {
              return Center(
                child: Text(snap.hasError ? '${snap.error}' : 'Loading'),
              );
            }
            final rgb = int.tryParse(v.bannerColor.substring(1), radix: 16);
            final color = Color(0xFF000000 | (rgb ?? 0x9E9E9E));
            return ListView(
              padding: const EdgeInsets.all(16),
              children: [
                const UpdateBanner(),
                Text(v.title, style: text.headlineMedium),
                const SizedBox(height: 8),
                Text('Revision: ${v.revision}', style: text.bodySmall),
                const SizedBox(height: 12),
                if (v.bannerEnabled)
                  Container(
                    padding: const EdgeInsets.all(16),
                    decoration: BoxDecoration(
                      color: color,
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Text(
                      'Banner ${v.bannerColor}',
                      style: text.titleMedium?.copyWith(
                        color: color.computeLuminance() > 0.4
                            ? Colors.black
                            : Colors.white,
                      ),
                    ),
                  )
                else
                  Text('Banner off', style: text.titleMedium),
                const SizedBox(height: 12),
                Text('Items: ${v.maxItems}   Ratio: ${v.ratio}'),
                const SizedBox(height: 12),
                Text(
                  'Theme: ${jsonEncode(v.theme)}',
                  style: const TextStyle(fontFamily: 'monospace'),
                ),
                const SizedBox(height: 12),
                Text(
                  'Checkout v2: ${v.checkout == null ? 'no flag (defaults)' : 'variant ${v.checkout}'}',
                  style: text.titleMedium,
                ),
                const SizedBox(height: 12),
                if (v.promo != null)
                  Image.file(
                    v.promo!,
                    semanticLabel: 'Promo image',
                    fit: BoxFit.fitWidth,
                  )
                else
                  const Text('No promo image'),
                const SizedBox(height: 12),
                Text(
                  'Catalog: ${v.catalog ?? 'none'}',
                  style: const TextStyle(fontFamily: 'monospace'),
                ),
                const SizedBox(height: 12),
                PatchPilotScreen(
                  screen: v.screen,
                  onAction: (a) => setState(() => _screenAction = '$a'),
                  fallback: Text(
                    'Signed screen: built-in fallback (${v.screenFailure})',
                    style: text.bodySmall,
                  ),
                ),
                Text(
                  'Last screen action: $_screenAction',
                  style: text.bodySmall,
                ),
                const SizedBox(height: 12),
                Text('Last refresh: $_status', style: text.bodySmall),
                const SizedBox(height: 12),
                FilledButton(
                  onPressed: _refreshing ? null : _refresh,
                  style: FilledButton.styleFrom(
                    minimumSize: const Size.fromHeight(48),
                  ),
                  child: Text(_refreshing ? 'Refreshing…' : 'Refresh'),
                ),
                const SizedBox(height: 24),
                const MonitorSection(),
              ],
            );
          },
        ),
      ),
    );
  }
}

/// The store banner, from `PatchPilotStore.check()`.
///
/// On iOS the check is PatchPilot's answer and the button opens the App Store
/// page. On Android Play must also offer the update, which it only does for an
/// app installed from Play, so this demo build shows Play's answer instead.
class UpdateBanner extends StatefulWidget {
  /// Creates the banner.
  const UpdateBanner({super.key});

  @override
  State<UpdateBanner> createState() => _UpdateBannerState();
}

class _UpdateBannerState extends State<UpdateBanner> {
  final _store = PatchPilotStore.instance;
  StoreUpdate? _update;
  String? _failure;

  @override
  void initState() {
    super.initState();
    _store.check().then(
      (u) => setState(() => _update = u),
      onError: (Object e) => setState(
        () => _failure = e is PlatformException ? (e.message ?? e.code) : '$e',
      ),
    );
  }

  Future<void> _open() async {
    final started = Platform.isAndroid && await _store.startFlexible();
    if (!started) await _store.openStore();
  }

  @override
  Widget build(BuildContext context) {
    final update = _update;
    final failure = _failure;
    if (update == null && failure == null) return const SizedBox.shrink();
    final scheme = Theme.of(context).colorScheme;
    final text = Theme.of(context).textTheme;
    return Container(
      margin: const EdgeInsets.only(bottom: 16),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: scheme.primaryContainer,
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 8,
        children: [
          Text(
            update != null
                ? 'Update available: version ${update.latestVersion}'
                : 'Store check: no update offered here',
            style: text.titleMedium?.copyWith(color: scheme.onPrimaryContainer),
          ),
          Text(
            update != null
                ? Platform.isIOS
                      ? "Opens the App Store page. The simulator can't load store pages, so it may close at once."
                      : 'Play offers this update.'
                : "Play's in-app update only runs for apps installed from Play; this demo build isn't. "
                      'Play said: error ${RegExp(r'-\d+').firstMatch(failure!)?[0] ?? failure}.',
            style: text.bodySmall?.copyWith(color: scheme.onPrimaryContainer),
          ),
          if (update != null)
            FilledButton(
              onPressed: _open,
              style: FilledButton.styleFrom(
                minimumSize: const Size.fromHeight(48),
              ),
              child: Text(Platform.isIOS ? 'Open App Store' : 'Update'),
            ),
        ],
      ),
    );
  }
}

/// Buttons for the monitor SDK: consent, the console's test error and a
/// handled Dart error.
class MonitorSection extends StatefulWidget {
  /// Creates the section.
  const MonitorSection({super.key});

  @override
  State<MonitorSection> createState() => _MonitorSectionState();
}

/// The demo's exit triggers in MainActivity. The monitor reports what they
/// cause at the app's next start.
const _exits = MethodChannel('patchpilot.demo/exits');

class _MonitorSectionState extends State<MonitorSection> {
  var _capturing = false;

  @override
  Widget build(BuildContext context) {
    final style = FilledButton.styleFrom(
      minimumSize: const Size.fromHeight(48),
    );
    final messenger = ScaffoldMessenger.of(context);
    void done(String message) =>
        messenger.showSnackBar(SnackBar(content: Text(message)));
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 12,
      children: [
        Text('Monitoring', style: Theme.of(context).textTheme.titleMedium),
        SwitchListTile(
          title: const Text('Screenshots with errors'),
          subtitle: _capturing
              ? const Text(
                  'Screen capture is on: errors send this screen and the 30 '
                  'seconds before, with text and images masked.',
                )
              : null,
          value: _capturing,
          onChanged: (on) async {
            await (on ? Monitor.startCapture() : Monitor.stopCapture());
            setState(() => _capturing = on);
          },
        ),
        const TextField(
          obscureText: true,
          decoration: InputDecoration(labelText: 'Card PIN (always masked)'),
        ),
        const MonitorMask(
          child: SizedBox(
            height: 48,
            child: CustomPaint(painter: _CardPainter()),
          ),
        ),
        FilledButton.tonal(
          onPressed: () async {
            await Monitor.setConsent(Consent.granted);
            done('Consent granted');
          },
          style: style,
          child: const Text('Grant consent'),
        ),
        FilledButton.tonal(
          onPressed: () async {
            await Monitor.sendTestError();
            done('Test error sent');
          },
          style: style,
          child: const Text('Send test error'),
        ),
        FilledButton.tonal(
          onPressed: () async {
            try {
              throw StateError('Demo error from the Monitoring section');
            } catch (e, stack) {
              await Monitor.captureError(e, stack);
            }
            done('Error captured');
          },
          style: style,
          child: const Text('Capture an error'),
        ),
        FilledButton.tonal(
          onPressed: () => throw StateError(
            'Demo uncaught error from the Monitoring section',
          ),
          style: style,
          child: const Text('Throw an uncaught error'),
        ),
        FilledButton.tonal(
          onPressed: () => _exits.invokeMethod<void>('freeze'),
          style: style,
          child: const Text('Freeze for 20 seconds (ANR)'),
        ),
        FilledButton.tonal(
          onPressed: () => _exits.invokeMethod<void>('nativeCrash'),
          style: style,
          child: const Text('Native crash (SIGSEGV)'),
        ),
      ],
    );
  }
}

/// A custom-drawn card number: masking can't see inside a painter, so the
/// demo wraps it in [MonitorMask].
class _CardPainter extends CustomPainter {
  const _CardPainter();

  @override
  void paint(Canvas canvas, Size size) {
    final text = TextPainter(
      text: const TextSpan(
        text: '4242 4242 4242 4242',
        style: TextStyle(color: Colors.black87, fontSize: 20),
      ),
      textDirection: TextDirection.ltr,
    )..layout();
    text.paint(canvas, Offset(0, (size.height - text.height) / 2));
  }

  @override
  bool shouldRepaint(_CardPainter oldDelegate) => false;
}
