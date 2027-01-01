import 'package:pigeon/pigeon.dart';

@ConfigurePigeon(
  PigeonOptions(
    dartOut: 'lib/src/messages.g.dart',
    kotlinOut:
        'android/src/main/kotlin/dev/patchpilot/patchpilot_data/Messages.g.kt',
    kotlinOptions: KotlinOptions(package: 'dev.patchpilot.patchpilot_data'),
    swiftOut: 'ios/patchpilot_data/Sources/patchpilot_data/Messages.g.swift',
    dartPackageName: 'patchpilot_data',
  ),
)
/// A flag's variant and value; `value` is JSON text when `type` is `json`.
class FlagMessage {
  FlagMessage({required this.variant, required this.type, this.value});

  String variant;
  String type;
  Object? value;
}

/// The outcome of one native refresh.
class RefreshMessage {
  RefreshMessage({required this.status, this.revisionId, this.error});

  String status;
  String? revisionId;
  String? error;
}

/// The active revision after a switch; null means the embedded defaults.
class ChangeMessage {
  ChangeMessage({this.revisionId});

  String? revisionId;
}

/// A signed UI screen: its resolved JSON (ui-v1 "Resolved form"), or why it
/// can't be shown.
class ScreenMessage {
  ScreenMessage({this.json, this.failure});

  String? json;
  String? failure;
}

/// Calls into the native data SDK; every getter is an in-memory read there.
@HostApi()
abstract class PatchPilotDataHostApi {
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  bool? getBool(String key);
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  int? getInt(String key);
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  double? getDouble(String key);
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  String? getString(String key);

  /// The signed JSON text of a `json` value.
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  String? getJson(String key);
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  FlagMessage? flag(String key, Map<String, String> attributes);

  /// The local file path of a resource of the active revision.
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  String? resource(String path);
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  String? revisionId();

  /// The screen `ui/<id>.json`, checked and resolved by the native SDK.
  @TaskQueue(type: TaskQueueType.serialBackgroundThread)
  ScreenMessage screen(String id);
  @async
  RefreshMessage refresh();

  /// Reports one app session (ADR-0039); true when delivery-api took it.
  @async
  bool reportSession();

  /// The active revision ID, starting with the current one.
  Stream<ChangeMessage> changes();
}

/// A newer store build; priority and stalenessDays come from Play (Android).
class StoreUpdateMessage {
  StoreUpdateMessage({
    required this.latestVersion,
    this.priority,
    this.stalenessDays,
  });

  String latestVersion;
  int? priority;
  int? stalenessDays;
}

/// Calls into the native store module (Play In-App Updates, App Store page).
@HostApi()
abstract class PatchPilotStoreHostApi {
  @async
  StoreUpdateMessage? check();

  /// Play's flexible flow; true when the user accepted. False on iOS.
  @async
  bool startFlexible();

  /// Play's immediate flow; false when the user left it. False on iOS.
  @async
  bool startImmediate();

  /// Installs a downloaded flexible update (Android).
  @async
  void completeUpdate();

  /// Opens the app's store page; false when it can't (no appStoreId on iOS).
  @async
  bool openStore();
}
