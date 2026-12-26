import 'package:flutter/foundation.dart';

import 'messages.g.dart';

/// A newer store build the app may offer.
@immutable
class StoreUpdate {
  /// Creates a store update.
  const StoreUpdate(this.latestVersion, {this.priority, this.stalenessDays});

  /// The newer build's version name.
  final String latestVersion;

  /// Play's in-app update priority, 0 to 5 (Android only).
  final int? priority;

  /// Days since Play first offered the update to this device (Android only).
  final int? stalenessDays;

  @override
  bool operator ==(Object other) =>
      other is StoreUpdate &&
      other.latestVersion == latestVersion &&
      other.priority == priority &&
      other.stalenessDays == stalenessDays;

  @override
  int get hashCode => Object.hash(latestVersion, priority, stalenessDays);

  @override
  String toString() => 'StoreUpdate($latestVersion, $priority, $stalenessDays)';
}

/// Store update prompts through the native store modules.
///
/// Android uses Play In-App Updates; iOS opens the App Store page named by
/// `appStoreId` in `PatchPilotData.embedded.json`. The app decides whether
/// and when to prompt; nothing here blocks it or forces an update.
class PatchPilotStore {
  PatchPilotStore._(this._api);

  /// Wraps [api]; tests pass a fake host API here.
  @visibleForTesting
  factory PatchPilotStore.withApi(PatchPilotStoreHostApi api) =
      PatchPilotStore._;

  /// The app-wide instance.
  static final PatchPilotStore instance = PatchPilotStore._(
    PatchPilotStoreHostApi(),
  );

  final PatchPilotStoreHostApi _api;

  /// A newer store build this device can install, or null.
  ///
  /// On Android, Play must also offer the update to this device. Throws a
  /// `PlatformException` when the check fails.
  Future<StoreUpdate?> check() async {
    final m = await _api.check();
    if (m == null) return null;
    return StoreUpdate(
      m.latestVersion,
      priority: m.priority,
      stalenessDays: m.stalenessDays,
    );
  }

  /// Starts Play's flexible flow; true when the user accepted.
  ///
  /// The download runs in the background; call [completeUpdate] once it
  /// is done. Always false on iOS.
  Future<bool> startFlexible() => _api.startFlexible();

  /// Starts Play's immediate flow; false when the user left it.
  ///
  /// Always false on iOS.
  Future<bool> startImmediate() => _api.startImmediate();

  /// Installs a downloaded flexible update; Play restarts the app.
  Future<void> completeUpdate() => _api.completeUpdate();

  /// Opens the app's store page.
  ///
  /// False on iOS when the embedded file has no `appStoreId`.
  Future<bool> openStore() => _api.openStore();
}
