import 'package:flutter/material.dart';
import 'package:patchpilot_data/patchpilot_data.dart';

void main() => runApp(const MaterialApp(home: ExamplePage()));

/// Shows the values the native SDK serves, embedded defaults until signed
/// data arrives.
class ExamplePage extends StatefulWidget {
  /// Creates the page.
  const ExamplePage({super.key});

  @override
  State<ExamplePage> createState() => _ExamplePageState();
}

class _ExamplePageState extends State<ExamplePage> {
  final _data = PatchPilotData.instance;
  late final _revisions = _data.changes;
  Future<List<Object?>>? _values;
  String _refresh = 'not run';

  @override
  void initState() {
    super.initState();
    _load();
  }

  void _load() => setState(() {
    _values = Future.wait([
      _data.getString('home.title'),
      _data.getInt('maxItems'),
      _data.getDouble('ratio'),
      _data.getBool('banner.enabled'),
      _data.getJson('theme'),
      _data.flag('checkout.v2', attributes: {'tier': 'gold'}),
    ]);
  });

  Future<void> _runRefresh() async {
    final r = await _data.refresh();
    setState(() => _refresh = r.toString());
    _load();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('patchpilot_data example')),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          StreamBuilder<String?>(
            stream: _revisions,
            builder: (context, s) =>
                Text('revision: ${s.hasData ? s.data : 'embedded defaults'}'),
          ),
          FutureBuilder<List<Object?>>(
            future: _values,
            builder: (context, s) {
              if (s.hasError) return Text('error: ${s.error}');
              final v = s.data;
              if (v == null) return const Text('loading');
              return Text(
                'home.title: ${v[0]}\nmaxItems: ${v[1]}\nratio: ${v[2]}\n'
                'banner.enabled: ${v[3]}\ntheme: ${v[4]}\ncheckout.v2: ${v[5]}',
                key: const Key('values'),
              );
            },
          ),
          Text('refresh: $_refresh'),
          FilledButton(onPressed: _runRefresh, child: const Text('Refresh')),
        ],
      ),
    );
  }
}
