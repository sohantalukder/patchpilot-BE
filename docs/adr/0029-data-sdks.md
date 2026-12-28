# ADR-0029: Data SDKs: one Kotlin Multiplatform library, a Swift package, and a Flutter plugin over both

Status: Proposed 2026-12-26, for the P10 gate review. Covers P10 slices 4 to 7 (`sdk/kotlin`, `sdk/swift`, `sdk/flutter/patchpilot_data`, the demo apps).
Date: 2026-12-26

## Context

ADR-0027 defines the signed data protocol and ADR-0028 the server side. P10 also needs device code for native Android, KMP, native iOS and Flutter apps, all reading the same `POST /v1/data/check` answer and refusing anything that does not verify. Four separate implementations of the protocol checks would mean four places for a verification bug. Zero would mean trusting PatchPilot's server, which ADR-0005 rules out.

## Decision

1. **One Kotlin Multiplatform library for native Android and KMP.** `sdk/kotlin` (`io.github.sohantalukder:patchpilot-data`) has targets `android`, `jvm`, `iosArm64` and `iosSimulatorArm64`. A native Android app uses its Android artifact like any Android library; a KMP app calls the same API from shared code and gets the iOS targets for free. Parsing, the protocol checks, flag evaluation and the engine are in `commonMain`. Only hashing, P-256 verification, NFC checks, randomness, files and HTTP are per platform: `java.security`, `java.io` and `HttpURLConnection` on Android and the JVM (one shared source folder), Security.framework, CommonCrypto and `NSURLSession` on iOS. The JVM target exists so the shared vectors and engine scenarios run without a device.
2. **A separate Swift package for native iOS.** `sdk/swift` (`PatchPilotData`, SwiftPM, no dependencies) uses CryptoKit. A Swift app should not have to embed a Kotlin/Native framework and its runtime to read config. The two implementations stay equal by running the same vector files (`docs/spec/vectors/data-protocol-v1.json`, 95 data vectors and 34 flag cases, plus the update protocol's root and bucket vectors) and by mirroring the engine scenarios.
3. **The Flutter plugin does no verification.** `patchpilot_data` is a Dart API over Pigeon 31.1.0. The Android host calls the Kotlin SDK and the iOS host calls the Swift package. Dart never parses a signed document, checks a signature or reads a resource's bytes before the native side has checked them; it gets typed values, flag answers and local file paths. A Dart verifier would be a fifth implementation, and Dart has no P-256 in its standard library.
4. **The strict JSON reader and codec are copies.** The Kotlin and Swift SDKs started from the React Native SDK's cores (`Json`, `Codec`, the root and envelope checks). They are copies, not shared modules: this is debt. A fix to one copy has to be made in the others until they merge. The shared vectors catch behaviour drift, not a bug that all copies share.
5. **Embedded file.** Every app ships `PatchPilotData.embedded.json` (written by `patchpilot data embed`): `format` 1, `deliveryUrl`, `organizationId`, `appId`, `platform`, `channel`, `schema` (`name`, `major`), `defaults` (typed values in the manifest's `config` form) and `root` (the app's root envelope). Unknown fields are refused. The store build vouches for the root and the defaults; the app uses the defaults until a signed revision is active and whenever none is.
6. **State rules.** Each SDK keeps one state file, written atomically, plus a folder per active revision.
   - Generations are kept per data target (app, platform, channel, schema name, schema major) and survive store updates. An earlier draft reset them when the embedded file changed; the review found this let an older, unexpired step replay after a store update, and both SDKs were fixed (2026-12-26).
   - The active revision is kept across a new embedded file only when it is for the same data target. A new schema major is a new target with its own generation counter, starting at 0.
   - Stored roots newer than the embedded one are re-verified from the new embedded root on every start; only the longest prefix that still verifies is kept.
   - A failed refresh of any kind (network, HTTP status, parse, signature, generation, digest, expiry) changes nothing the app reads.
7. **URL rules.** The delivery URL and every resource URL must be `https`, or plain `http` only to the device's own loopback (`127.0.0.1`, `localhost`, `[::1]`), for local testing through `adb reverse` or a simulator. User info in the authority is refused. Neither SDK follows redirects, since a redirect target never passed this check: a 3xx response ends the refresh as an error. Certificate validation is the platform's and nothing relaxes it.
8. **Refresh results.** `refresh()` never throws and returns one of `data_available` (a new or the same revision is active), `withdrawn` (back to the embedded defaults), `no_update`, `temporarily_unavailable` (HTTP 429 or 503) or `error` with a failure class (`network`, `http_<status>`, `parse`, `signature`, `threshold`, `expired`, `generation`, `target`, `digest`, `url`, and the other classes of the protocol vectors). Both native SDKs use the same strings; the Kotlin SDK said `updated` until slice 7.
9. **Not in P10.** Store release adapters (Play In-App Updates, App Store links and App Store Connect status), server-driven UI, executable payloads of any kind, a Dart-native verifier, CocoaPods for the Flutter plugin, and publishing to Maven Central, SwiftPM registries or pub.dev.

## Amendment 2026-12-26: a React Native data SDK (P10.1)

Founder decision 2026-12-26: React Native apps get the data SDK too. `sdk/react-native-data` (`@sohantalukder/patchpilot-react-native-data`) is a TurboModule over the Kotlin SDK on Android and the Swift SDK on iOS, built the same way as the Flutter plugin (point 3): JavaScript does no parsing, verification or cryptography, and each getter reads one snapshot so a refresh can't mix revisions.

- **A separate package, not part of the OTA SDK.** Putting it into `@sohantalukder/patchpilot-react-native` would make every OTA app pull the unpublished Kotlin artifact from local Maven and an extra pod. Apps install the two packages independently.
- **iOS through a local podspec.** CocoaPods can't depend on a SwiftPM package, and the Swift data SDK's types (`Json`, `Codec`, `Engine`, `Fail`) clash with the OTA SDK's Swift core, so its sources can't be compiled into the React Native pod. `sdk/swift/PatchPilotData.podspec` compiles them as their own pod; the app's Podfile points at it by path until it is published.
- **Android** depends on `io.github.sohantalukder:patchpilot-data:0.1.0` from local Maven, limited to that group, like the Flutter plugin.
- **Tests:** the JavaScript API over a fake native module (`node --test`, no npm dependencies). The native SDKs keep their own suites; the module has no device run yet.

## Options not taken

- **KMP for iOS too, no Swift package.** One implementation, but every native iOS app would embed a Kotlin/Native framework, and Swift callers would get Kotlin types through Objective-C headers.
- **Verification in Dart.** Pure Dart would make the plugin work without native hosts, but it adds an implementation, needs a third-party P-256 package and repeats work the native SDKs already do.
- **A shared Kotlin core between the React Native and data SDKs now.** The right end state, but it means restructuring the RN SDK's build in a milestone about data. Left as debt (point 4).

## Consequences

- Two native implementations to keep in step. The vectors and mirrored engine tests are the check; a protocol change needs both SDKs and the Go verifier changed together.
- An app that moves from the KMP SDK to the Swift SDK on iOS (or back) starts with fresh state: the state files differ, so generations start at 0 there. Step expiry still bounds replay.
- The Flutter plugin depends on unpublished native packages: the Kotlin SDK from local Maven (`publishToMavenLocal`) and the Swift package by path. Apps outside this repository can't use it until those are published.

## Verification

`make sdk-data-test` runs the Go data vectors, the Kotlin `jvmTest` (18 tests) and `iosSimulatorArm64Test` (17 tests), `swift test` (8 tests), and `flutter test` plus `flutter analyze`. The slice 7 demo runs used a real local stack on the Android emulator and the iOS simulator. Security analysis: `docs/security/p10-data-sdks.md`. Versions and what is tested where: `docs/sdk/compatibility.md`.

## Amendment 2026-12-28: server-driven UI (ADR-0035)

Point 9 left server-driven UI out of P10. ADR-0035 adds it as signed `ui-v1` screens carried as `ui/<id>.json` resources of ordinary data revisions. The Kotlin and Swift SDKs gain the screen parser and renderers in later slices; the Flutter and React Native hosts still do no parsing or verification.
