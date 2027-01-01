import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_data/patchpilot_data.dart';
import 'package:patchpilot_data/src/messages.g.dart';

/// The resolved first ui-v1 vector that the Kotlin and Swift SDKs also
/// produce, byte for byte.
final fixture = File('../../../docs/spec/vectors/ui-v1-resolved.json')
    .readAsStringSync()
    .trim();

class ScreenHost extends PatchPilotDataHostApi {
  ScreenHost(this.message);

  final ScreenMessage message;
  final ids = <String>[];

  @override
  Future<ScreenMessage> screen(String id) async {
    ids.add(id);
    return message;
  }
}

Widget app(Widget child) =>
    MaterialApp(home: Scaffold(body: SingleChildScrollView(child: child)));

void main() {
  final screen = SignedScreen.fromJson(fixture);

  testWidgets('draws every component and hands taps to the app', (t) async {
    final taps = <ScreenAction>[];
    await t.pumpWidget(
      app(
        PatchPilotScreen(
          screen: screen,
          onAction: taps.add,
          custom: {
            'loyaltyBadge': (_, args, _) => Text('Tier ${args['tier']}'),
          },
          fallback: const Text('built-in'),
        ),
      ),
    );
    expect(find.text('Weekend menu'), findsOneWidget);
    expect(find.text('Free delivery on orders over \$20'), findsOneWidget);
    expect(find.bySemanticsLabel('A brunch table'), findsOneWidget);
    expect(find.text('Tier gold'), findsOneWidget);
    expect(find.text('built-in'), findsNothing);
    await t.tap(find.text('Order now'));
    await t.tap(find.text('Terms'));
    await t.ensureVisible(find.text('Brunch box'));
    await t.pumpAndSettle();
    await t.tap(find.text('Brunch box'));
    expect(taps, [
      const ScreenAction('navigate', '/menu/brunch'),
      const ScreenAction('openUrl', 'https://example.com/terms'),
      const ScreenAction('call', 'addToCart', {
        'gift': false,
        'qty': 1,
        'sku': 'brunch-box',
      }),
    ]);
  });

  testWidgets('an unregistered custom component shows the built-in screen', (
    t,
  ) async {
    await t.pumpWidget(
      app(
        PatchPilotScreen(
          screen: screen,
          onAction: (_) {},
          fallback: const Text('built-in'),
        ),
      ),
    );
    expect(find.text('built-in'), findsOneWidget);
    expect(find.text('Weekend menu'), findsNothing);
  });

  testWidgets('no screen shows the built-in screen', (t) async {
    await t.pumpWidget(
      app(
        PatchPilotScreen(
          screen: null,
          onAction: (_) {},
          fallback: const Text('built-in'),
        ),
      ),
    );
    expect(find.text('built-in'), findsOneWidget);
  });

  test('screen reads the native SDK resolved JSON', () async {
    final host = ScreenHost(ScreenMessage(json: fixture));
    final s = await PatchPilotData.withApi(host).screen('home');
    expect(host.ids, ['home']);
    expect(s!.id, 'home');
    expect(s.catalog, 1);
    expect(s.root['type'], 'column');
  });

  test('a refused screen is null with its failure class', () async {
    final data = PatchPilotData.withApi(
      ScreenHost(ScreenMessage(failure: 'binding')),
    );
    expect(await data.screen('home'), isNull);
    expect(await data.screenFailure('home'), 'binding');
  });
}
