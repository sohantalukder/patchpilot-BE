# patchpilot_data

A Flutter plugin for PatchPilot signed remote config, feature flags and resource files (data protocol v1). It calls the native data SDKs in this repository: the Kotlin SDK (`sdk/kotlin`) on Android and the Swift SDK (`sdk/swift`) on iOS. Those SDKs check every signature, target and generation. The Dart code does no verification and no cryptography; it only carries values across a Pigeon platform channel.

Status: unreleased, and the protocol has not had its independent security review yet (ADR-0005). Don't ship it in a production app.

## Requirements

- Flutter 3.47 or later, Dart 3.13 or later. Built and tested with Flutter 3.47.9 and Dart 3.13.7.
- Android: minSdk 24, compileSdk 36. Built with AGP 9.1.0 and Kotlin 2.4.0 (the Flutter 3.47 template versions).
- iOS 16 or later, with Swift Package Manager turned on in Flutter (the default in 3.47). The plugin has no CocoaPods podspec.

## Install

The plugin isn't on pub.dev. Add it from a checkout of this repository:

```yaml
dependencies:
  patchpilot_data:
    path: ../patchpilot-BE/sdk/flutter/patchpilot_data
```

### Android

The Kotlin SDK (`io.github.sohantalukder:patchpilot-data:0.1.0` and `patchpilot-store:0.1.0`) isn't on a public Maven repository either. Publish it to your local Maven repository once, and again after it changes:

```sh
cd patchpilot-BE/sdk/kotlin
ANDROID_HOME=~/Library/Android/sdk ./gradlew publishToMavenLocal
```

The plugin adds `mavenLocal()` to your app's Gradle projects, limited to the `io.github.sohantalukder` group, so nothing else changes in your build. If your `settings.gradle.kts` sets `RepositoriesMode.FAIL_ON_PROJECT_REPOS`, add `mavenLocal { content { includeGroup("io.github.sohantalukder") } }` to `dependencyResolutionManagement` yourself.

A Gradle composite build (`includeBuild`) would skip the publish step, but it has to go into the app's own settings file and pulls the SDK's Gradle and AGP versions into the app build, so the plugin uses Maven Local.

### iOS

The plugin's `Package.swift` depends on the Swift SDK through `ios/patchpilot_data/PatchPilotData`, a relative symlink to `sdk/swift`, so keep both folders in the same checkout. A symlink is needed because Flutter links the plugin into the app's build folder; a plain `../` path in the manifest would then point at the wrong folder. Flutter also requires the plugin folder to be named `patchpilot_data`, the package name, which is why the plugin sits in `sdk/flutter/patchpilot_data` and not directly in `sdk/flutter`. Set your app's iOS deployment target to 16.0 in Xcode (Runner target, and the project).

If you turned Swift Package Manager off (`flutter config --no-enable-swift-package-manager`), turn it back on: the plugin doesn't ship a podspec.

## The embedded file

Ship `PatchPilotData.embedded.json` with the app. Its format is in `sdk/kotlin/README.md` and `sdk/swift/README.md`; set `platform` to `android` or `ios` to match the file's place:

- Android: `android/app/src/main/assets/PatchPilotData.embedded.json`.
- iOS: add `ios/Runner/PatchPilotData.embedded.json` to the Runner target in Xcode, so it is copied into the app bundle. Putting it in the folder isn't enough.

It doesn't go in Flutter's `assets:`. The native SDKs read it from the native asset folder and the main bundle.

## Use

```dart
import 'package:patchpilot_data/patchpilot_data.dart';

final data = PatchPilotData.instance;

final title = await data.getString('home.title') ?? 'Welcome';
final maxItems = await data.getInt('maxItems') ?? 20;
final ratio = await data.getDouble('ratio');
final enabled = await data.getBool('checkout.enabled') ?? false;
final theme = await data.getJson('theme'); // decoded JSON: Map, List, num, String, bool or null

final checkout = await data.flag('checkout.v2', attributes: {'tier': 'gold'});
if (checkout?.variant == 'new') { /* ... */ }

final logo = await data.resource('img/logo.png'); // File?, or null

final result = await data.refresh(); // RefreshResult(status, revisionId, error)
data.changes.listen((revisionId) { /* reload; null means back to the defaults */ });
final active = await data.revisionId();
```

The native SDK starts on the first call. If the embedded file is missing or fails its checks, that call throws a `PlatformException`, and the next call tries again.

Getters return the value of the active signed revision, then the embedded default, then null. A signed value of another type than the getter asks for is skipped. `flag` returns null until a signed revision defines the flag; flag attributes stay on the device. `refresh()` never throws for network or verification failures: it returns status `error` with the failure class, and the current values stay. When to call it is up to you (at launch, on resume, on a timer).

Each read of `changes` opens a new stream that starts with the current revision ID. Use `asBroadcastStream()` to share one.

### Store update prompts

```dart
final store = PatchPilotStore.instance;
final update = await store.check(); // StoreUpdate(latestVersion, priority, stalenessDays), or null
if (update != null) {
  // Android: Play In-App Updates. iOS: both return false; use openStore().
  if (await store.startFlexible()) { /* later, once Play has downloaded it: */ await store.completeUpdate(); }
  // or: await store.startImmediate();
  // or: await store.openStore(); // Play listing, or the App Store page named by appStoreId in the embedded file
}
```

`check()` asks delivery-api's `/v1/store/check`. On Android it returns an update only when Play also offers one to this device; priority and staleness come from Play. The plugin doesn't report Play's download progress, so call `completeUpdate()` at a moment that suits the app, for example on the next resume. Nothing here blocks the app or forces an update: the app decides whether and when to ask.

## Signed UI screens

A resource at `ui/<id>.json` in a revision is a screen (ADR-0035). The native SDK checks and resolves it; `screen(id)` returns it, or null, and `screenFailure(id)` says why it is null. Draw it with `PatchPilotScreen`:

```dart
final promo = await PatchPilotData.instance.screen('promo');

PatchPilotScreen(
  screen: promo,
  onAction: (a) => switch (a.kind) {
    'navigate' => router.go(a.value),
    'openUrl' => launchUrl(Uri.parse(a.value)),
    _ => handlers[a.value]?.call(a.args),
  },
  custom: {'loyaltyBadge': (context, args, _) => LoyaltyBadge(args)},
  fallback: const BuiltInPromo(),
)
```

The fallback draws when there is no screen, it failed a check, or it names a custom component you didn't register. The widget uses your `Theme` and doesn't scroll: put it in your own scroll view. Load the screen again after a `changes` event. Treat `call` args as untrusted input.

## Sessions

```dart
PatchPilotData.instance.reportSession();
```

Call `reportSession()` once per launch to show the app in the dashboard's Insights: installations, weekly and monthly active, best time to release, OS version, SDK version, channel, country and app version (ADR-0039). It sends one `session_start` event with the embedded IDs, the installation ID, the OS's major.minor version, this SDK's version and the app's version, and returns whether delivery-api took it. One attempt; a failed report is dropped. Nothing is sent unless you call it, so cover it in your privacy policy and store privacy labels first (the server keeps the report's country unless the app's Country setting is off, never the address). Update funnels and Native build are for React Native code updates and stay empty.

## Limits

- Every getter is an async platform call. Read the values you need once per screen or after a `changes` event, not in every `build`.
- Data is signed, not secret. Never put secrets in config.
- SVG resources are files. Hand them to an image decoder, never to a web view.
- The Kotlin SDK's getters take a default instead of returning null, so on Android the plugin reads twice with two defaults to tell an absent key from a real value. A refresh that switches revisions between those two reads can return null once.
- On iOS, `FlagContext.appVersion` is the bundle's `CFBundleShortVersionString`; on Android, the package's `versionName`.
- The Swift SDK is a process-wide singleton (`PatchPilotData.shared`), and the Android plugin keeps one SDK instance per process, so several Flutter engines share the same data.

## Development

The platform channel code comes from Pigeon 31.1.0 (pinned in `pubspec.yaml`). After changing `pigeons/messages.dart`, regenerate and commit the output:

```sh
dart run pigeon --input pigeons/messages.dart
```

Checks:

```sh
flutter analyze
flutter test                       # Dart API against a fake host API
cd example
flutter build apk --debug
flutter build ios --simulator --no-codesign
```

`example/` is a minimal app with an embedded file signed by the test root from `docs/spec/vectors/data-protocol-v1.json` (test keys only). It shows the embedded defaults and a refresh against `http://127.0.0.1:8080`. Android debug builds allow plain http to `127.0.0.1` only (`android/app/src/debug/res/xml/network_security_config.xml`); release builds keep Android's default.
