# ADR-0008: React Native target line for the MVP

Status: Accepted 2026-12-23 (P0 gate). Exact patch version pinned in P6 after physical-device release builds pass.
Date: 2026-12-23

## Context

The MVP supports exactly one React Native, Hermes and architecture line. The SDK must choose a verified bundle path before the React instance is created, without patching React Native.

## Findings (checked 2026-12-23)

- Latest stable React Native is 0.89 (`react-native@0.89.1` on npm). The repository now lives at `github.com/react/react-native`.
- 0.82 made the New Architecture the only architecture. 0.84 made Hermes V1 the default engine on both platforms. RN 0.89.0 pins `hermes-compiler` 260318099.0.9.
- `react-native@0.89.0` `engines.node`: `^22.13.0 || ^24.3.0 || >= 26.0.0`.
- Android hook: `DefaultReactHost.getDefaultReactHost(..., jsBundleAssetPath = "index.android.bundle", jsBundleFilePath: String? = null, ...)` in `ReactAndroid/.../defaults/DefaultReactHost.kt` at tag v0.89.0. A non-null file path uses `JSBundleLoader.createFileLoader`. The host app can pass the verified bundle path here.
- iOS hook: `RCTReactNativeFactory.h` at v0.89.0 declares `- (NSURL *__nullable)bundleURL;` on the factory delegate. The host app's delegate can return the verified bundle URL.

These are source-level findings. No bundle has been loaded from a downloaded file on a device yet.

## Decision

Target React Native 0.89.x, New Architecture only, Hermes V1 only, bundles compiled with the `hermes-compiler` version that ships with the pinned RN patch. The SDK computes the runtime fingerprint from the RN version, Hermes compiler version, native dependency lockfiles (Gradle and CocoaPods), build flavor, ABI set and SDK protocol version (P3 defines exact inputs). A mismatch means no update.

## Consequences

- Apps on older RN lines are unsupported in the MVP.
- React Native ships a new minor roughly every two months; the support policy and upgrade cadence get written in P6.
- JDK and Android Gradle Plugin requirements for 0.89 are not yet verified (JDK 17 is installed locally).

## Open items

- Physical Android test device: none attached on 2026-12-23. Needed before P6.
- Physical iOS devices: three paired (iOS 26.6, 27.0.1, 27.2.1), offline on 2026-12-23. Release builds on device need an Apple Developer Program membership; confirm availability.
