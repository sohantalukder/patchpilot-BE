# patchpilot_monitor

A Flutter plugin for PatchPilot app monitoring (monitor protocol v1, ADR-0036): logs, steps, screens, handled errors and sessions. It calls the native monitor cores in this repository: the Kotlin core (`sdk/kotlin/monitor`) on Android and the Swift `PatchPilotMonitor` target (`sdk/swift`) on iOS. The cores redact, store, batch and send every record. The Dart code only carries values across a Pigeon platform channel.

Status: unreleased, and the protocol has not had its independent security review yet. Don't ship it in a production app.

## Requirements

- Flutter 3.47 or later, Dart 3.13 or later. Built and tested with Flutter 3.47.9 and Dart 3.13.7.
- Android: minSdk 24, compileSdk 36. Built with AGP 9.1.0 and Kotlin 2.4.0 (the Flutter 3.47 template versions).
- iOS 16 or later, with Swift Package Manager turned on in Flutter (the default in 3.47). The plugin has no CocoaPods podspec.

## Install

The plugin isn't on pub.dev. Add it from a checkout of this repository:

```yaml
dependencies:
  patchpilot_monitor:
    path: ../patchpilot-BE/sdk/flutter/patchpilot_monitor
```

### Android

The Kotlin core (`io.github.sohantalukder:patchpilot-monitor:0.1.0`) isn't on a public Maven repository either. Publish it to your local Maven repository once, and again after it changes:

```sh
cd patchpilot-BE/sdk/kotlin
ANDROID_HOME=~/Library/Android/sdk ./gradlew :patchpilot-monitor:publishToMavenLocal
```

The plugin adds `mavenLocal()` to your app's Gradle projects, limited to the `io.github.sohantalukder` group, as `patchpilot_data` does. If your `settings.gradle.kts` sets `RepositoriesMode.FAIL_ON_PROJECT_REPOS`, add `mavenLocal { content { includeGroup("io.github.sohantalukder") } }` to `dependencyResolutionManagement` yourself.

### iOS

The plugin's `Package.swift` depends on the Swift SDK through `ios/patchpilot_monitor/PatchPilotData`, a relative symlink to `sdk/swift`, so keep both folders in the same checkout. The symlink has the same name as `patchpilot_data`'s, so an app with both plugins sees one Swift package. Set your app's iOS deployment target to 16.0 in Xcode (Runner target, and the project).

## The embedded file

Ship `PatchPilotMonitor.embedded.json` with the app. Write it with the CLI, once per platform:

```sh
patchpilot monitor embed --platform android --ingest-url https://ingest.example.com --out android/app/src/main/assets/PatchPilotMonitor.embedded.json
patchpilot monitor embed --platform ios --ingest-url https://ingest.example.com --out ios/Runner/PatchPilotMonitor.embedded.json
```

- Android: `android/app/src/main/assets/PatchPilotMonitor.embedded.json`.
- iOS: add `ios/Runner/PatchPilotMonitor.embedded.json` to the Runner target in Xcode, so it is copied into the app bundle. Putting it in the folder isn't enough.

It doesn't go in Flutter's `assets:`. Without the file, `start` returns false and every other call does nothing.

## Use

```dart
import 'package:patchpilot_monitor/patchpilot_monitor.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Monitor.start(appPackage: 'my_app'); // false: no embedded file, debug build, or start-up crash loop
  runApp(MaterialApp(navigatorObservers: [Monitor.navigatorObserver], home: const Home()));
}

Monitor.setConsent(Consent.granted);      // or Consent.pending (default) or Consent.refused
Monitor.log.warning('Cart was empty at checkout', {'cartId': id});
Monitor.addStep('Tapped Pay');
Monitor.addScreen('Checkout');
try { ... } catch (e, stack) { Monitor.captureError(e, stack); }
Monitor.setUser('u-4821');                // null clears it
Monitor.sendTestError();                  // shows up in the console's setup checklist
Monitor.flush();
```

Nothing leaves the device until consent is granted. Debug builds send nothing unless you pass `start(sendDebug: true)`. Each error carries the app, culture, theme and Flutter runtime details and the device's battery, memory, storage and orientation; `start(accessibilityContext: true)` also sends the accessibility settings (font scale, bold text, reduced motion, screen reader), which stay off by default because screen-reader use can reveal a disability. Log attribute values may be strings, booleans, ints or finite doubles; the core drops other values. `navigatorObserver` adds a screen step for each named route on push, replace and pop, and skips routes without a name; add it to one navigator only.

After a successful start, `start` installs handlers for uncaught errors, once: `FlutterError.onError` (mechanism `dartFlutter`, silent errors skipped), `PlatformDispatcher.instance.onError` (`dartPlatform`) and the root isolate's error listener (`dartIsolate`). Each is sent unhandled and not fatal, then the handler installed before it runs, so Flutter's own reporting still happens. Set your own handlers before calling `start` to keep that order. An error both Flutter handlers see is sent once.

Errors carry Dart frames parsed from the stack trace, failing frame first, at most 50. A frame is in the app when its file is under `package:<appPackage>/`, with `start(appPackage: 'my_app')`; without `appPackage`, every frame outside `dart:`, `package:flutter/`, `package:flutter_test/` and this plugin counts as in the app.

`start` reports the sessions' code to the core: the Dart build ID (`NativeRuntime.buildId`) in AOT builds. Debug (JIT) builds have none.

## Traces

With tracing on for the app (Stability settings), the core keeps one trace per screen the navigator observer reports, and sends spans for the share of traces the console sets (ADR-0045). Report taps with `Monitor.addTap('Pay')`. The plugin has no `http` dependency; if your app uses `package:http`, wrap its client:

```dart
class MonitoredClient extends http.BaseClient {
  MonitoredClient(this._inner);
  final http.Client _inner;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final start = DateTime.now();
    try {
      final res = await _inner.send(request);
      unawaited(Monitor.recordHttp(request.method, request.url, status: res.statusCode, start: start, duration: DateTime.now().difference(start)));
      return res;
    } on TimeoutException {
      unawaited(Monitor.recordHttp(request.method, request.url, start: start, duration: DateTime.now().difference(start), failure: 'timeout'));
      rethrow;
    } catch (_) {
      unawaited(Monitor.recordHttp(request.method, request.url, start: start, duration: DateTime.now().difference(start), failure: 'error'));
      rethrow;
    }
  }
}
```

`recordHttp` never sends the URL's query or fragment.

## More calls

```dart
Monitor.captureMessage('Checkout took the slow path', level: MonitorLevel.warning);
Monitor.setExtra('cartSize', 3);                                   // sent with later errors, up to 20 keys
Monitor.addAttachment('cart.json', bytes, 'application/json');     // up to 256 KiB, 3 per error
Monitor.increment('checkout.started', tags: {'plan': 'pro'});      // also distribution(...) and gauge(...)
Monitor.captureFeedback('The pay button did nothing', email: email, errorId: await Monitor.lastErrorId());
showMonitorFeedback(context, aboutLastError: true);                // a ready-made feedback dialog
```

Metrics (ADR-0053) take a unit and up to 10 tags, at most 120 a minute per device. Feedback (ADR-0057) sends a name and email only if the user typed them.

## Not yet

- Readable obfuscated Dart traces on iOS. An obfuscated or `--split-debug-info` AOT trace has no readable frames on the device, so the error carries the trace as `rawTrace` (cut to 32,768 bytes by the core) and no frames. On Android the server turns it into frames when the build's `app.android-*.symbols` were uploaded with `patchpilot symbols upload --native`, and restores the original type names with `--dart-obfuscation-map` (S6).
- `sendTestError` comes from the native core, so its frames are JVM frames on Android.

## Limits

- Every call is an async platform call. Calls before a successful start do nothing.
- On Android the core's start registers activity callbacks itself. Flutter calls `start` after the first activity has started, so the session starts from the process's foreground state.
- On iOS before the device's first unlock, the core waits for protected data. `start` then returns true and the Dart build ID isn't reported for that launch.
- The cores are process-wide, so several Flutter engines share one monitor and only the first `start` applies its options.

## Development

The platform channel code comes from Pigeon 31.1.0 (pinned in `pubspec.yaml`). After changing `pigeons/messages.dart`, regenerate and commit the output:

```sh
dart run pigeon --input pigeons/messages.dart
```

Checks:

```sh
flutter analyze
flutter test                       # Dart API against a fake host API
cd ../../../examples/flutter
flutter build apk --debug
flutter build ios --simulator --debug --no-codesign
```

`examples/flutter` uses the plugin: it starts monitoring in `main()` and has a Monitoring section with consent, test error and captured error buttons.

## Screenshots

Wrap the app once, then call `Monitor.startCapture()`:

```dart
MaterialApp(
  builder: (context, child) => MonitorScreen(child: child!),
  // ...
);
```

Screenshots also need `patchpilot monitor embed --allow-screenshot`, the console setting and granted consent. Text, inputs and images are masked in Dart before the image leaves the widget tree; obscured fields, platform views and video always. Wrap a custom-painted view in `MonitorMask`, and use `MonitorUnmask` for text you want to see. Show your users that the screen may be captured.

With frames turned on in the console (and `--allow-video` in the embedded file), `startCapture()` also keeps up to one masked frame a second from the last 30 seconds in Dart memory, and sends them with the next error.

## Android crashes and ANRs

On Android 11 and later the plugin also reports what killed the app last time: an ANR, a native crash (Android 12 and later, with the OS tombstone) or a Java crash nothing else caught. They arrive at the next start, under the session that died. Nothing to call; consent and the monitoring switch apply as for every error. Native frames are read with line tables uploaded by `patchpilot symbols upload --native` (`docs/sdk/symbols.md`).
