import 'package:flutter_test/flutter_test.dart';
import 'package:patchpilot_data/patchpilot_data.dart';
import 'package:patchpilot_data/src/messages.g.dart';

class FakeStoreApi extends PatchPilotStoreHostApi {
  final calls = <String>[];
  StoreUpdateMessage? next;
  bool accept = true;

  @override
  Future<StoreUpdateMessage?> check() async {
    calls.add('check');
    return next;
  }

  @override
  Future<bool> startFlexible() async {
    calls.add('flexible');
    return accept;
  }

  @override
  Future<bool> startImmediate() async {
    calls.add('immediate');
    return accept;
  }

  @override
  Future<void> completeUpdate() async => calls.add('complete');

  @override
  Future<bool> openStore() async {
    calls.add('open');
    return true;
  }
}

void main() {
  late FakeStoreApi api;
  late PatchPilotStore store;

  setUp(() {
    api = FakeStoreApi();
    store = PatchPilotStore.withApi(api);
  });

  test('check maps the native answer', () async {
    expect(await store.check(), isNull);
    api.next = StoreUpdateMessage(
      latestVersion: '1.3.0',
      priority: 4,
      stalenessDays: 2,
    );
    expect(
      await store.check(),
      const StoreUpdate('1.3.0', priority: 4, stalenessDays: 2),
    );
  });

  test('flows and the store page go to the native module', () async {
    expect(await store.startFlexible(), isTrue);
    await store.completeUpdate();
    api.accept = false;
    expect(await store.startImmediate(), isFalse);
    expect(await store.openStore(), isTrue);
    expect(api.calls, ['flexible', 'complete', 'immediate', 'open']);
  });
}
