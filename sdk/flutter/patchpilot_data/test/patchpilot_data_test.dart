import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_data/patchpilot_data.dart';
import 'package:patchpilot_data/src/messages.g.dart';

class FakeHostApi extends PatchPilotDataHostApi {
  final calls = <String>[];
  final values = <String, Object?>{};
  final flags = <String, FlagMessage>{};
  final resources = <String, String>{};
  String? active;
  Map<String, String>? lastAttributes;
  RefreshMessage nextRefresh = RefreshMessage(status: 'no_update');
  final changeEvents = StreamController<ChangeMessage>();

  T? _get<T>(String key) {
    calls.add(key);
    return values[key] as T?;
  }

  @override
  Future<bool?> getBool(String key) async => _get<bool>(key);

  @override
  Future<int?> getInt(String key) async => _get<int>(key);

  @override
  Future<double?> getDouble(String key) async => _get<double>(key);

  @override
  Future<String?> getString(String key) async => _get<String>(key);

  @override
  Future<String?> getJson(String key) async => _get<String>(key);

  @override
  Future<FlagMessage?> flag(String key, Map<String, String> attributes) async {
    lastAttributes = attributes;
    return flags[key];
  }

  @override
  Future<String?> resource(String path) async => resources[path];

  @override
  Future<String?> revisionId() async => active;

  @override
  Future<RefreshMessage> refresh() async => nextRefresh;

  int sessions = 0;

  @override
  Future<bool> reportSession() async {
    sessions++;
    return true;
  }

  @override
  Stream<ChangeMessage> changes() => changeEvents.stream;
}

void main() {
  late FakeHostApi api;
  late PatchPilotData data;

  setUp(() {
    api = FakeHostApi();
    data = PatchPilotData.withApi(api);
  });

  test('typed getters pass values and nulls through', () async {
    api.values.addAll({
      'enabled': true,
      'max': 20,
      'ratio': 0.5,
      'title': 'Welcome',
    });
    expect(await data.getBool('enabled'), isTrue);
    expect(await data.getInt('max'), 20);
    expect(await data.getDouble('ratio'), 0.5);
    expect(await data.getString('title'), 'Welcome');
    expect(await data.getString('missing'), isNull);
    expect(await data.getBool('missing'), isNull);
    expect(api.calls, [
      'enabled',
      'max',
      'ratio',
      'title',
      'missing',
      'missing',
    ]);
  });

  test('getJson decodes the native JSON text', () async {
    api.values['theme'] = '{"color":"#ff0000","sizes":[1,2]}';
    expect(await data.getJson('theme'), {
      'color': '#ff0000',
      'sizes': [1, 2],
    });
    expect(await data.getJson('missing'), isNull);
  });

  test('flag passes attributes and returns scalar values as is', () async {
    api.flags['checkout.v2'] = FlagMessage(
      variant: 'new',
      type: 'bool',
      value: true,
    );
    final f = await data.flag('checkout.v2', attributes: {'tier': 'gold'});
    expect(f, const FlagValue('new', true));
    expect(api.lastAttributes, {'tier': 'gold'});
  });

  test('flag decodes json variants', () async {
    api.flags['layout'] = FlagMessage(
      variant: 'b',
      type: 'json',
      value: '{"columns":3}',
    );
    final f = await data.flag('layout');
    expect(f!.variant, 'b');
    expect(f.value, {'columns': 3});
    expect(api.lastAttributes, isEmpty);
  });

  test('flag is null when no revision defines it', () async {
    expect(await data.flag('unknown'), isNull);
  });

  test('resource wraps the native path in a File', () async {
    api.resources['img/logo.png'] = '/data/rev/img/logo.png';
    expect(
      (await data.resource('img/logo.png'))!.path,
      '/data/rev/img/logo.png',
    );
    expect(await data.resource('missing.png'), isNull);
  });

  test('refresh maps every field of the native result', () async {
    api.nextRefresh = RefreshMessage(
      status: 'error',
      revisionId: 'rev-1',
      error: 'signature',
    );
    final r = await data.refresh();
    expect(r.status, 'error');
    expect(r.revisionId, 'rev-1');
    expect(r.error, 'signature');
  });

  test('reportSession forwards to the native SDK once', () async {
    expect(await data.reportSession(), isTrue);
    expect(api.sessions, 1);
  });

  test('revisionId returns the active revision', () async {
    expect(await data.revisionId(), isNull);
    api.active = 'rev-2';
    expect(await data.revisionId(), 'rev-2');
  });

  test('changes maps each native event to its revision ID', () async {
    final seen = data.changes.toList();
    api.changeEvents
      ..add(ChangeMessage())
      ..add(ChangeMessage(revisionId: 'rev-1'))
      ..add(ChangeMessage());
    await api.changeEvents.close();
    expect(await seen, [null, 'rev-1', null]);
  });

  test('platform errors from the native SDK reach the caller', () async {
    final failing = PatchPilotData.withApi(_FailingApi());
    expect(failing.getString('x'), throwsA(isA<PlatformException>()));
  });
}

class _FailingApi extends PatchPilotDataHostApi {
  @override
  Future<String?> getString(String key) =>
      Future.error(PlatformException(code: 'missingEmbeddedFile'));
}
