/// Signed remote config, feature flags and resource files for Flutter apps.
///
/// Every call goes to the PatchPilot native data SDK (Kotlin on Android,
/// Swift on iOS), which does all verification. This package only carries
/// values across the platform channel.
library;

import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';

import 'src/messages.g.dart';
import 'src/screen.dart';

export 'src/screen.dart'
    show CustomComponent, PatchPilotScreen, ScreenAction, SignedScreen;
export 'src/store.dart' show PatchPilotStore, StoreUpdate;

/// The variant a flag serves on this device and its value.
///
/// The value is a bool, int, double, String, or the decoded JSON of a
/// `json` variant.
@immutable
class FlagValue {
  /// Creates a flag answer.
  const FlagValue(this.variant, this.value);

  /// The variant name.
  final String variant;

  /// The variant's value.
  final Object? value;

  @override
  bool operator ==(Object other) =>
      other is FlagValue && other.variant == variant && other.value == value;

  @override
  int get hashCode => Object.hash(variant, value);

  @override
  String toString() => 'FlagValue($variant, $value)';
}

/// The outcome of a refresh.
///
/// [status] is `data_available`, `withdrawn`, `no_update`,
/// `temporarily_unavailable` or `error`; [error] names the failure class.
@immutable
class RefreshResult {
  /// Creates a refresh outcome.
  const RefreshResult(this.status, {this.revisionId, this.error});

  /// What the refresh found.
  final String status;

  /// The active revision after the refresh, or null for the defaults.
  final String? revisionId;

  /// The failure class when [status] is `error`.
  final String? error;

  @override
  String toString() => 'RefreshResult($status, $revisionId, $error)';
}

/// Reads PatchPilot data through the native SDK.
///
/// Values come from the active signed revision, then the embedded defaults,
/// then null. The native SDK starts on the first call and reads
/// `PatchPilotData.embedded.json` from the app's assets or bundle.
class PatchPilotData {
  PatchPilotData._(this._api);

  /// Wraps [api]; tests pass a fake host API here.
  @visibleForTesting
  factory PatchPilotData.withApi(PatchPilotDataHostApi api) = PatchPilotData._;

  /// The app-wide instance.
  static final PatchPilotData instance = PatchPilotData._(
    PatchPilotDataHostApi(),
  );

  final PatchPilotDataHostApi _api;

  /// The `bool` value for [key], or null.
  Future<bool?> getBool(String key) => _api.getBool(key);

  /// The `int` value for [key], or null.
  Future<int?> getInt(String key) => _api.getInt(key);

  /// The `double` value for [key], or null.
  Future<double?> getDouble(String key) => _api.getDouble(key);

  /// The `string` value for [key], or null.
  Future<String?> getString(String key) => _api.getString(key);

  /// The decoded `json` value for [key], or null when absent.
  Future<Object?> getJson(String key) async {
    final text = await _api.getJson(key);
    return text == null ? null : jsonDecode(text);
  }

  /// Evaluates flag [key] on the device.
  ///
  /// [attributes] never leave the device. Returns null while no signed
  /// revision defines the flag, so the app picks its own default.
  Future<FlagValue?> flag(
    String key, {
    Map<String, String> attributes = const {},
  }) async {
    final m = await _api.flag(key, attributes);
    if (m == null) return null;
    final value = m.type == 'json' ? jsonDecode(m.value! as String) : m.value;
    return FlagValue(m.variant, value);
  }

  /// The local file of a resource of the active revision, or null.
  ///
  /// Hand SVG files to an image decoder, never to a web view.
  Future<File?> resource(String path) async {
    final p = await _api.resource(path);
    return p == null ? null : File(p);
  }

  /// The signed UI screen [id] (ADR-0035), or null.
  ///
  /// The native SDK reads `ui/<id>.json` from the active revision, checks it
  /// against ui-v1 and resolves its texts, URLs and images. Null means show
  /// the app's built-in screen; [screenFailure] says why.
  Future<SignedScreen?> screen(String id) async {
    final json = (await _api.screen(id)).json;
    return json == null ? null : SignedScreen.fromJson(json);
  }

  /// Why [screen] returns null for [id]: `missing`, or a ui-v1 failure class.
  ///
  /// Null when [screen] returns a screen.
  Future<String?> screenFailure(String id) async =>
      (await _api.screen(id)).failure;

  /// Checks for new signed data and switches to it when it all verifies.
  ///
  /// Never throws for network or verification failures; they come back as
  /// an `error` status and the current values stay.
  Future<RefreshResult> refresh() async {
    final r = await _api.refresh();
    return RefreshResult(r.status, revisionId: r.revisionId, error: r.error);
  }

  /// Reports one app session to delivery-api, for the dashboard's
  /// installations, reach, OS, SDK, app version and country charts.
  ///
  /// Call it once per launch, and only if your privacy policy covers it. The
  /// native SDK sends the embedded IDs, the installation ID, the OS and SDK
  /// versions and the store build's version; the server keeps the country of
  /// the address, never the address. True when delivery-api took the report;
  /// a failed one is dropped.
  Future<bool> reportSession() => _api.reportSession();

  /// The active revision ID, or null while the embedded defaults are in use.
  Future<String?> revisionId() => _api.revisionId();

  /// The active revision ID each time the values switch.
  ///
  /// Each access opens a new stream that starts with the current revision.
  /// Null means back to the embedded defaults.
  Stream<String?> get changes => _api.changes().map((c) => c.revisionId);
}
