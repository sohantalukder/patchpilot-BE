# SDK compatibility

Last checked: 2026-12-26, against the build files in this repository. None of the SDKs is published; apps inside this repository use them from source, local Maven or a path dependency.

## Data SDKs (P10)

All of them read signed config, feature flags and resource files (data protocol v1, ADR-0027). Design: ADR-0029. Store update prompts (P10.1, ADR-0031) are in `patchpilot-store`, the Swift `PatchPilotStore` product, the Flutter plugin and the React Native SDK.

### Kotlin Multiplatform: `io.github.sohantalukder:patchpilot-data` 0.1.0 (`sdk/kotlin`)

For native Android apps and KMP apps.

| Item | Version | Where it is set |
|---|---|---|
| Kotlin | 2.3.21 | `sdk/kotlin/build.gradle.kts` |
| Android Gradle Plugin | 9.2.1 (`com.android.kotlin.multiplatform.library`) | `sdk/kotlin/build.gradle.kts` |
| Gradle | 9.4.1 (wrapper) | `sdk/kotlin/gradle/wrapper/gradle-wrapper.properties` |
| JDK toolchain | 17 | `jvmToolchain(17)` |
| Android minSdk / compileSdk | 24 / 36 | `sdk/kotlin/build.gradle.kts` |
| kotlinx-coroutines | 1.11.0 (an `api` dependency) | `sdk/kotlin/build.gradle.kts` |
| KMP targets | `android`, `jvm`, `iosArm64`, `iosSimulatorArm64` | `sdk/kotlin/build.gradle.kts` |

There is no `iosX64` target, so the SDK does not run on Intel Mac simulators.

### Kotlin store prompts: `io.github.sohantalukder:patchpilot-store` 0.1.0 (`sdk/kotlin/store`)

A second module in the same Gradle build, with the same Kotlin, AGP, Gradle, JDK and minSdk/compileSdk. It depends on `patchpilot-data` (an `api` dependency) and keeps Play out of it.

| Item | Version | Where it is set |
|---|---|---|
| Play In-App Updates | `com.google.android.play:app-update:2.1.0` (an `api` dependency, Android only). It needs API 21+, so minSdk 24 is fine | `sdk/kotlin/store/build.gradle.kts` |
| androidx.activity | 1.10.1, `compileOnly`, for the `ActivityResultLauncher` overloads; apps that call them already have it | `sdk/kotlin/store/build.gradle.kts` |
| KMP targets | `android`, `iosArm64`, `iosSimulatorArm64` (no JVM target) | `sdk/kotlin/store/build.gradle.kts` |
| iOS frameworks | StoreKit (`SKStoreProductViewController`), UIKit | |

### Swift: `PatchPilotData` (`sdk/swift`)

For native iOS apps. No third-party dependencies; crypto is CryptoKit.

| Item | Version | Where it is set |
|---|---|---|
| Swift tools | 5.9 | `sdk/swift/Package.swift` |
| Platforms | iOS 16+, macOS 13+ (macOS for `swift test`) | `sdk/swift/Package.swift` |
| Products | `PatchPilotData`, and `PatchPilotStore` (App Store update prompt, StoreKit and UIKit, iOS only for `openStore`) | `sdk/swift/Package.swift` |
| Package manager | SwiftPM; a local `PatchPilotData.podspec` (not published) for the React Native data SDK | `sdk/swift/PatchPilotData.podspec` |

Built and tested here with Xcode 27.0 and Swift 6.4.

### Flutter: `patchpilot_data` 0.1.0 (`sdk/flutter/patchpilot_data`)

A Dart API over the two native SDKs (Android host on the Kotlin SDK, iOS host on the Swift package). Dart does no verification.

| Item | Version | Where it is set |
|---|---|---|
| Flutter | 3.47.9 used here; `>=3.47.0` required | `pubspec.yaml` |
| Dart | `^3.13.0` | `pubspec.yaml` |
| Pigeon | 31.1.0 (dev dependency, generated code committed) | `pubspec.yaml` |
| Android minSdk / compileSdk | 24 / 36 | `android/build.gradle.kts` |
| Plugin's Android build | AGP 9.1.0, Kotlin Gradle plugin 2.4.0 (Flutter's template), JVM target 17 | `android/build.gradle.kts` |
| Kotlin SDK dependency | `io.github.sohantalukder:patchpilot-data:0.1.0` and `patchpilot-store:0.1.0` from the local Maven repository (`./gradlew publishToMavenLocal` in `sdk/kotlin`); the store module brings Play app-update 2.1.0 | `android/build.gradle.kts` |
| iOS | 16.0+, Swift Package Manager only, depends on `sdk/swift` (`PatchPilotData`, `PatchPilotStore`) by path | `ios/patchpilot_data/Package.swift` |

### React Native data: `@sohantalukder/patchpilot-react-native-data` 0.1.0 (`sdk/react-native-data`)

A TurboModule over the two native SDKs, like the Flutter plugin; JavaScript does no verification. A separate package from the OTA SDK, so an OTA-only app doesn't need the data SDKs.

| Item | Version | Where it is set |
|---|---|---|
| React Native | 0.89.x, New Architecture only, no Expo | `package.json` |
| Android | minSdk 24; `io.github.sohantalukder:patchpilot-data:0.1.0` from the local Maven repository (group-scoped `mavenLocal`), kotlinx-coroutines-android 1.11.0 | `android/build.gradle` |
| iOS | 16.0+, CocoaPods. Depends on the `PatchPilotData` pod; the app's Podfile adds `pod 'PatchPilotData', :path => '<checkout>/sdk/swift'` | `PatchPilotReactNativeData.podspec` |
| JS tests | Node's built-in runner (`node --test`), no npm dependencies; Node 26 strips the TypeScript types | `package.json` |

## Monitor SDKs (P14 A1)

App monitoring (ADR-0036, `docs/spec/monitor-v1.md`). Separate from the data SDKs: neither depends on the other. Both cores pass the shared `monitor-v1` vectors and mirror one set of engine scenarios.

| Item | Version | Where it is set |
|---|---|---|
| Kotlin artifact | `io.github.sohantalukder:patchpilot-monitor` 0.1.0, targets `android` and `jvm` only (iOS apps use the Swift library) | `sdk/kotlin/monitor/build.gradle.kts` |
| Android minSdk / compileSdk | 24 / 36 | `sdk/kotlin/monitor/build.gradle.kts` |
| Kotlin dependencies | none | |
| Swift library | `PatchPilotMonitor` in `sdk/swift`, iOS 16+ (macOS 13+ for `swift test`), links only libz (for CRC-32) | `sdk/swift/Package.swift` |
| Embedded file | `PatchPilotMonitor.embedded.json`, format 1, written by `patchpilot monitor embed` | `internal/cli/cmd_monitor.go` |
| React Native wrapper | `@sohantalukder/patchpilot-react-native-monitor` 0.1.0, React Native 0.89 (New Architecture TurboModule), pod `PatchPilotReactNativeMonitor` over the `PatchPilotMonitor` pod | `sdk/react-native-monitor/package.json` |
| Flutter plugin | `patchpilot_monitor` 0.1.0, Flutter 3.47.9 (Dart 3.13), Android via Maven Local, iOS via Swift Package Manager | `sdk/flutter/patchpilot_monitor/pubspec.yaml` |

Tested with `make sdk-monitor-test`: Kotlin 21 JVM tests and the Android library build; Swift 21 tests and an iOS Simulator build. Both cores were also run against a real ingest-api on a scratch database (all records accepted, none invalid). The same target runs the wrappers' tests: 14 JavaScript tests, 18 Flutter tests and `flutter analyze`, and Kotlin and Swift run 26 and 25 core tests. Readable stacks need a source map per bundle (`docs/sdk/symbols.md`); default Flutter release builds are readable without one. Both demo apps sent test, captured and uncaught errors from an Android emulator (API 36) on 2026-12-31; no iOS simulator or phone run yet.

Screenshots (A4): Android capture needs Android 8 (API 26) or later and sends nothing below; iOS draws the key window; Flutter captures in Dart and needs `MonitorScreen` around the app. After A4, Kotlin runs 32 core tests, Swift 30 (1 skipped), React Native 14 and Flutter 20. Both demo apps sent masked screenshots from the Android emulator on 2026-12-31; the phone script is `docs/plans/a4-device-test.md`.

Frames (A5): the native ring runs in native and React Native apps (Android 8 and later), the Dart ring in Flutter apps. After A5, Kotlin runs 36 core tests, Swift 33 (1 skipped), React Native 14 and Flutter 23. Both demo apps sent masked frames from the Android emulator on 2027-01-01.

Exit records (B1): Android 11 (API 30) and later report ANRs and Java crashes the handler missed from the OS's exit reasons, and Android 12 (API 31) and later also native crashes with their tombstone. Native and React Native apps and the Flutter plugin get them with no new call. Readable Java and Kotlin needs the build's R8 mapping, native frames and obfuscated Dart need line tables (`patchpilot symbols upload --r8` and `--native`, `docs/sdk/symbols.md`). After B1, Kotlin runs 39 core tests. Both exit kinds came through from the Flutter demo on the Android emulator on 2027-01-01. iOS crashes are B2.

Event details (U2, ADR-0042): the Kotlin and Swift cores, and through them the Flutter and React Native wrappers, send context groups, more device members, step levels, the previous screen, orientation and device steps, and the SDK's integrations. These SDK versions need a server with U2: an older server refuses a step with `level` or `from` and so the whole error. Accessibility settings are sent only with `accessibilityContext`. Packages come from CI (`patchpilot monitor packages`). After U2, Kotlin runs 40 core tests, Swift 34, React Native 15 and Flutter 24; the Flutter demo sent every new member from the Android emulator on 2027-01-01.

Traces (U5, ADR-0045): both cores keep a trace per screen and send spans for sampled traces at the app's trace sample rate (off by default). Taps come through `addTap`, HTTP calls through `recordHttp`: Swift has `PatchPilotMonitor.data(for:)`, React Native `Monitor.fetch`; Kotlin and Flutter apps add the interceptor or client shown in their README. Logs and errors carry the trace they happened in. A server older than U5 refuses a `span` record, and a log or error that carries `trace`, so these SDK versions need a U5 server, as with U2. After U5's SDK slice, Kotlin runs 44 core tests, Swift 38 (1 skipped), React Native 17 and Flutter 25; not yet run on a device or emulator.

## What is tested where

| SDK | Where | What runs | Command |
|---|---|---|---|
| Kotlin | JVM (macOS host, JDK 17) | 95 data vectors, 34 flag cases, 10 root vectors, 7 buckets, 14 engine scenarios, and a redirect test of the real HTTP client against a local server (18 tests) | `./gradlew jvmTest` |
| Kotlin | iOS simulator (iPhone 18 Pro, iOS 27, arm64) | the 17 common tests | `./gradlew iosSimulatorArm64Test` |
| Kotlin | Android | no unit or instrumented tests of the data SDK on Android itself. The Android target shares its platform code with the JVM target. The native Android and KMP demo apps ran on the Android emulator (API 36, arm64) against the local stack | manual, slice 7 and the slice 8 gate run |
| Kotlin store | JVM (Android host tests) | `check()` against Play's `FakeAppUpdateManager`: an update only when PatchPilot and Play agree, Play's priority and staleness; the flows refuse to start without an update (2 tests). The fake's accepted-flow path needs Android's PendingIntent, which is a stub off a device, so it isn't run | `./gradlew testAndroidHostTest` |
| Kotlin store | iOS simulator | answer mapping and `openStore` without an App Store ID (2 tests). The `/v1/store/check` client itself is tested in `patchpilot-data` (`StoreStatusTest`, JVM and iOS) against a stubbed network | `./gradlew iosSimulatorArm64Test` |
| Swift | macOS | vectors and engine scenarios, `/v1/store/check` through the real URLSession client against a stubbed URLProtocol, `PatchPilotStore` mapping (13 tests) | `swift test` |
| Swift | iOS simulator (iPhone 18 Pro, iOS 27) | the same 8 tests; the SwiftUI and KMP iOS demos against the local stack | `xcodebuild test`, manual demo runs |
| Flutter | Dart VM | the Dart data and store APIs over fake hosts (12 tests), static analysis | `flutter test`, `flutter analyze` |
| React Native data | Node | the JS API over a fake native module (5 tests) | `node --test test/` |
| React Native data | Android, iOS | the Android module compiles inside `examples/bare-rn`; the Swift bridge compiles against the Swift SDK for the simulator. No run on a device yet | manual |
| React Native store | JVM, macOS | the store check in the Kotlin and Swift cores (part of `make sdk-test`); the Android module compiles and the bare RN example builds for the iOS simulator (Release) | `make sdk-test`, manual |
| Flutter | Android emulator, iOS simulator | the Flutter demo app against the local stack; the plugin's example app builds (`flutter build apk --debug`, `flutter build ios --simulator --no-codesign`) | manual |

`make sdk-data-test` runs the Go data vectors and every automated row above except `xcodebuild test` and `make sdk-test`. It needs a booted iPhone 18 Pro simulator (or `-PiosSimulator=<name>` passed to Gradle by hand).

Not tested: Play's in-app update flows end to end (they need an app installed from Play, for example through internal app sharing; slice 6), `SKStoreProductViewController` on a device, physical Android phones, physical iPhones, `iosArm64` device builds of the KMP SDK beyond compiling, Intel Macs, Android versions below API 36 (minSdk 24 is declared, not tried), and the native hosts of the Flutter plugin in isolation.

## Not supported

- Forced store updates. The store prompts only tell the app an update exists; the app decides whether and when to show anything (App Store guideline 3.2.2).
- An in-app update flow on iOS. Apple has none, so iOS opens the App Store page.
- Server-driven UI components.
- Executable payloads of any kind: DEX, JAR, `.so`, Mach-O, frameworks, scripts, Dart or Kotlin code. Resources are limited to JSON, text, PNG, JPEG, WebP and SVG, and SVG must be shown with an image decoder, never in a web view.
- Verification in Dart. The Flutter plugin needs the native SDKs.
- CocoaPods for the Flutter plugin. The Swift SDK has only an unpublished local podspec, for the React Native data SDK.
- Published packages. Nothing is on Maven Central, a Swift package registry or pub.dev yet; publishing needs accounts the founder has not approved.

## React Native SDK (P6), for completeness

`@sohantalukder/patchpilot-react-native` 0.1.0 (`sdk/react-native`, unpublished): bare React Native 0.89.x, New Architecture and Hermes only, no Expo (ADR-0008, ADR-0016). Android minSdk 24 (overridable by the app), iOS through CocoaPods at React Native's minimum, with a SwiftPM package (iOS 15+, macOS 13+) for the core's tests. It delivers signed Hermes bundles and assets, not data revisions; the data SDK is `sdk/react-native-data` above. Since P10.1 it also has store update prompts, which add `com.google.android.play:app-update:2.1.0` to its Android build and use StoreKit on iOS. `make sdk-test` runs its Kotlin and Swift cores against every update protocol vector and the engine scenarios. Verified on a physical Android phone and the iOS simulator in P6; a physical iPhone run is deferred to P12.
