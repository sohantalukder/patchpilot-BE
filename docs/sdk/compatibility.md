# SDK compatibility

Last checked: 2026-12-26, against the build files in this repository. None of the SDKs is published; apps inside this repository use them from source, local Maven or a path dependency.

## Data SDKs (P10)

All three read signed config, feature flags and resource files (data protocol v1, ADR-0027). Design: ADR-0029.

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

### Swift: `PatchPilotData` (`sdk/swift`)

For native iOS apps. No third-party dependencies; crypto is CryptoKit.

| Item | Version | Where it is set |
|---|---|---|
| Swift tools | 5.9 | `sdk/swift/Package.swift` |
| Platforms | iOS 16+, macOS 13+ (macOS for `swift test`) | `sdk/swift/Package.swift` |
| Package manager | SwiftPM only (no CocoaPods spec) | |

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
| Kotlin SDK dependency | `io.github.sohantalukder:patchpilot-data:0.1.0` from the local Maven repository (`./gradlew publishToMavenLocal` in `sdk/kotlin`) | `android/build.gradle.kts` |
| iOS | 16.0+, Swift Package Manager only, depends on `sdk/swift` by path | `ios/patchpilot_data/Package.swift` |

## What is tested where

| SDK | Where | What runs | Command |
|---|---|---|---|
| Kotlin | JVM (macOS host, JDK 17) | 95 data vectors, 34 flag cases, 10 root vectors, 7 buckets, 14 engine scenarios, and a redirect test of the real HTTP client against a local server (18 tests) | `./gradlew jvmTest` |
| Kotlin | iOS simulator (iPhone 18 Pro, iOS 27, arm64) | the 17 common tests | `./gradlew iosSimulatorArm64Test` |
| Kotlin | Android | no unit or instrumented tests on Android itself. The Android target shares its platform code with the JVM target. The native Android and KMP demo apps ran on the Android emulator (API 36, arm64) against the local stack | manual, slice 7 and the slice 8 gate run |
| Swift | macOS | vectors and engine scenarios (8 tests) | `swift test` |
| Swift | iOS simulator (iPhone 18 Pro, iOS 27) | the same 8 tests; the SwiftUI and KMP iOS demos against the local stack | `xcodebuild test`, manual demo runs |
| Flutter | Dart VM | the Dart API over a fake host (10 tests), static analysis | `flutter test`, `flutter analyze` |
| Flutter | Android emulator, iOS simulator | the Flutter demo app against the local stack; the plugin's example app builds (`flutter build apk --debug`, `flutter build ios --simulator --no-codesign`) | manual |

`make sdk-data-test` runs the Go data vectors and every automated row above except `xcodebuild test`. It needs a booted iPhone 18 Pro simulator (or `-PiosSimulator=<name>` passed to Gradle by hand).

Not tested: physical Android phones, physical iPhones, `iosArm64` device builds of the KMP SDK beyond compiling, Intel Macs, Android versions below API 36 (minSdk 24 is declared, not tried), and the native hosts of the Flutter plugin in isolation.

## Not supported

- Store release adapters: Google Play In-App Updates, App Store links and App Store Connect status. Deferred by the founder (they need store credentials).
- Server-driven UI components.
- Executable payloads of any kind: DEX, JAR, `.so`, Mach-O, frameworks, scripts, Dart or Kotlin code. Resources are limited to JSON, text, PNG, JPEG, WebP and SVG, and SVG must be shown with an image decoder, never in a web view.
- Verification in Dart. The Flutter plugin needs the native SDKs.
- CocoaPods for the Flutter plugin or the Swift SDK. SwiftPM only.
- Published packages. Nothing is on Maven Central, a Swift package registry or pub.dev yet; publishing needs accounts the founder has not approved.

## React Native SDK (P6), for completeness

`@sohantalukder/patchpilot-react-native` 0.1.0 (`sdk/react-native`, unpublished): bare React Native 0.89.x, New Architecture and Hermes only, no Expo (ADR-0008, ADR-0016). Android minSdk 24 (overridable by the app), iOS through CocoaPods at React Native's minimum, with a SwiftPM package (iOS 15+, macOS 13+) for the core's tests. It delivers signed Hermes bundles and assets, not data revisions. `make sdk-test` runs its Kotlin and Swift cores against every update protocol vector and the engine scenarios. Verified on a physical Android phone and the iOS simulator in P6; a physical iPhone run is deferred to P12.
