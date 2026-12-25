import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:patchpilot_data/patchpilot_data.dart';

void main() =>
    runApp(const MaterialApp(title: 'PatchPilot Data', home: DemoPage()));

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
  bool _refreshing = false;

  /// Runs Refresh once at launch when the iOS host says PATCHPILOT_DEMO_REFRESH is set.
  ///
  /// It is for scripted runs: the iOS simulator has no tap command. Android has
  /// no such channel, so the call fails there and nothing happens.
  @override
  void initState() {
    super.initState();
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
                Text('Last refresh: $_status', style: text.bodySmall),
                const SizedBox(height: 12),
                FilledButton(
                  onPressed: _refreshing ? null : _refresh,
                  style: FilledButton.styleFrom(
                    minimumSize: const Size.fromHeight(48),
                  ),
                  child: Text(_refreshing ? 'Refreshing…' : 'Refresh'),
                ),
              ],
            );
          },
        ),
      ),
    );
  }
}
