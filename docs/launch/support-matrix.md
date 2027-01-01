# Support matrix

Last checked: 2026-12-28. Sources: `docs/compatibility-matrix.md`, `docs/sdk/compatibility.md`, the SDK manifests, ADR-0008, ADR-0016, ADR-0029, ADR-0030 and ADR-0031, and `docs/PROGRESS.md`. When this page and a manifest disagree, the manifest wins and this page is wrong.

No SDK is published yet (`CHANGELOG-sdk.md`). Nothing here has been tested on a physical iPhone or against the real Google Play or App Store Connect APIs.

## What each framework gets

Each app records its framework at registration (ADR-0030). The API refuses runtimes, releases and updates for any app that is not React Native.

| Framework | Over-the-air code updates | Signed config, flags and resources | Store release management (CLI, console) | In-app store update prompts | Device telemetry | App monitoring |
|---|---|---|---|---|---|---|
| Bare React Native 0.89.x | Yes: signed Hermes bytecode bundle and assets, next-launch activation, embedded fallback | Yes, with `@sohantalukder/patchpilot-react-native-data` | Yes | Yes | Yes, opt-in | Yes, `@sohantalukder/patchpilot-react-native-monitor` |
| Native Android (Kotlin) | No | Yes | Yes | Yes (Play In-App Updates) | No | Yes, `patchpilot-monitor` |
| Native iOS (Swift) | No | Yes | Yes | Yes (opens the App Store page) | No | Yes, `PatchPilotMonitor` |
| Kotlin Multiplatform | No | Yes, from shared code | Yes | Yes | No | Not from shared code: the Android and iOS apps use the Kotlin and Swift monitor SDKs |
| Flutter | No | Yes, through the native SDKs | Yes | Yes | No | Yes, `patchpilot_monitor` |
| Expo (managed or with Expo modules) | No | No | No | No | No | No |
| React Native below 0.89, or the legacy architecture | No | No | No | No | No | No |

Store release management works through the customer's own Play service account or App Store Connect key, from the CLI or sealed in the console (ADR-0031). It stops at "submitted for review" on iOS.

## Platform and toolchain versions

| SDK | Version | Platforms | Toolchain |
|---|---|---|---|
| React Native OTA | 0.2.0 | React Native 0.89.x (tested on 0.89.1), New Architecture and Hermes only. Android 7.0 (API 24) and later. iOS 15.1 and later through CocoaPods | Hermes bundles must be compiled by the `hermes-compiler` of the app's React Native version |
| React Native data | 0.1.0 | React Native 0.89.x, New Architecture. Android minSdk 24. iOS 16.0 and later, CocoaPods | Node's test runner for its JS tests |
| Kotlin `patchpilot-data` | 0.1.0 | Android minSdk 24 (compileSdk 36), JVM, `iosArm64`, `iosSimulatorArm64` | Kotlin 2.3.21, AGP 9.2.1, Gradle 9.4.1, JDK 17, kotlinx-coroutines 1.11.0 |
| Kotlin `patchpilot-store` | 0.1.0 | Android minSdk 24, `iosArm64`, `iosSimulatorArm64` (no JVM) | Same as above; Play app-update 2.1.0 from Google's Maven repository |
| Swift `PatchPilotData`, `PatchPilotStore` | 0.1.0 | iOS 16 and later; macOS 13 for tests | Swift tools 5.9; built here with Xcode 27.0 and Swift 6.4; no third-party dependencies |
| Flutter `patchpilot_data` | 0.1.0 | Android minSdk 24; iOS 16 and later through Swift Package Manager | Flutter 3.47.0 or later, Dart ^3.13.0, Pigeon 31.1.0 |
| React Native monitor | 0.1.0 | React Native 0.89.x, New Architecture. Android minSdk 24. iOS 16.0 and later, CocoaPods | The Kotlin and Swift monitor cores |
| Kotlin `patchpilot-monitor` | 0.1.0 | Android minSdk 24 (compileSdk 36), JVM 17; no iOS targets | Same as `patchpilot-data`; no dependencies |
| Swift `PatchPilotMonitor` | 0.1.0 | iOS 16 and later (crashes and hangs need MetricKit, iOS 14 and later); macOS 13 for tests | Swift tools 5.9; links zlib |
| Flutter `patchpilot_monitor` | 0.1.0 | Android minSdk 24; iOS 16 and later through Swift Package Manager | Flutter 3.47 or later, Dart 3.13 or later, Pigeon 31.1.0 |

React Native ships a minor version about every two months. Each one needs a new SDK release after release builds pass on both platforms; until then the CLI refuses the new version (`sdk/react-native/README.md`).

## Not supported

- Replacing native code. No APK, AAB, IPA, DEX, JAR, `.so`, Mach-O, framework, script or Dart/Kotlin code is delivered over the air. A change to native code, native dependencies, React Native, Hermes, the build variant or the ABIs needs a new store build.
- Flutter Dart code updates. That is P11 research and is not started.
- Expo, in any form. The CLI refuses Expo projects.
- React Native below 0.89 and the legacy architecture.
- Forced store updates. The prompts only tell the app an update exists.
- An in-app update flow on iOS. Apple has none, so the SDK opens the App Store page.
- Server-driven UI.
- Verification in Dart or JavaScript. The Flutter plugin and the React Native data SDK rely on the native SDKs.
- CocoaPods for the Flutter plugin.
- Intel Mac simulators for the KMP SDK (no `iosX64` target).
- Resource files other than JSON, text, PNG, JPEG, WebP and SVG. SVG must be shown with an image decoder, never in a web view.
- Telemetry from the data SDKs. Only the React Native OTA SDK sends events.
- Any way around app store review. PatchPilot does not offer one.

## Tested where

| Area | Tested on | Not tested |
|---|---|---|
| React Native OTA updates | A physical Android phone (Samsung Galaxy A34, Android 16, release build) and the iOS simulator (iPhone 18 Pro, iOS 27, release build) in P6 | A physical iPhone (risk R4; deferred to before any iOS customer launch). The 0.2.0 module wrappers in a React Native host app |
| Data SDKs | JVM, macOS, the iOS 27 simulator, the Android emulator (API 36), the Dart VM | Physical Android phones, physical iPhones, Android versions below API 36 (minSdk 24 is declared, not tried), `iosArm64` device builds beyond compiling, the Flutter plugin's native hosts in isolation |
| React Native data SDK | Node (fake native module); Android module compiles in `examples/bare-rn`; iOS bridge compiles for the simulator | Any run on a device |
| Store adapters | Fakes of the Play and App Store Connect APIs (`internal/storeapi/storetest`) and a whole-flow integration test through the CLI | The real Google Play and App Store Connect APIs. The smoke test waits for founder credentials (`docs/security/p10-1-store-adapters.md`) |
| Store update prompts | Play's `FakeAppUpdateManager`, answer mapping on the iOS simulator, demo banners on emulators and simulators | Play's accepted in-app update flow (needs an install from Play), `SKStoreProductViewController` on a device |
| Device telemetry | Integration tests ingest the events the Kotlin and Swift engine scenarios send (P7); Insights checked in a browser against seeded device reports | An end-to-end run with the sample app on any physical phone (PROGRESS, P7) |

## Server and protocol versions

| Item | Version | Source |
|---|---|---|
| Update protocol | v1 (`manifestVersion` 1, `deploymentVersion` 1) | `docs/spec/update-protocol-v1.md` |
| Data protocol | v1 (`dataVersion` 1) | `docs/spec/data-protocol-v1.md` |
| Device REST API | `api/delivery.v1.yaml` | ADR-0010 |
| CLI REST API | `api/customer.v1.yaml` | ADR-0010 |

Compatibility rules between SDK versions and the server are in `migration-notes.md`.
