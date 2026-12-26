# Framework and toolchain compatibility matrix

Last checked: 2026-12-23. Nothing in this file is verified on a device yet. "Planned" means designed, not built or tested.

The P10 rows were updated on 2026-12-26 for the data SDKs (ADR-0029). Exact versions, test coverage and what is not supported: `docs/sdk/compatibility.md`.

Each app records its framework when it is registered (ADR-0030). The API refuses runtimes, releases and updates for any app that is not `react_native`; Flutter, native and KMP apps use Data only.

## Capability by framework

| Framework / platform | Delivery capability | Milestone | Status | Hard limits |
|---|---|---|---|---|
| Bare React Native 0.89.x, Android | Signed Hermes bytecode bundle + assets, next-launch activation, embedded fallback | P6 | Planned; bundle hook found in source (ADR-0008) | No native code, modules, permissions or ABI changes |
| Bare React Native 0.89.x, iOS | Same | P6 (after Android) | Planned; bundle hook found in source | Same |
| React Native < 0.89 or legacy architecture | None | n/a | Unsupported | Legacy architecture removed in RN 0.82 |
| Expo (managed or prebuild with Expo modules) | None | n/a | Out of scope | No Expo dependency or protocol |
| Flutter | Signed config, flags and resources through `patchpilot_data` (Dart API over the Kotlin and Swift SDKs, no Dart verification). No telemetry | P10 | Built, unpublished; tested in the Dart VM, demo on the Android emulator and iOS simulator | No Dart code OTA (P11 research only); SwiftPM only, no CocoaPods |
| Flutter Dart code OTA | Research only, disabled | P11 | Not started | Needs engine/compiler work, license audit, policy review |
| KMP | Signed config, flags and resources from shared code (`io.github.sohantalukder:patchpilot-data`, targets android, jvm, iosArm64, iosSimulatorArm64). No telemetry | P10 | Built, unpublished; tested on the JVM and the iOS simulator, demo on the Android emulator and iOS simulator | No compiled Kotlin/native replacement; no `iosX64` |
| Native Android | Signed config, flags and resources (the KMP library's Android artifact, minSdk 24). Play In-App Updates deferred | P10 | Built, unpublished; JVM tests share its platform code, demo on the Android emulator only | No APK/DEX/JAR/`.so` downloads; no physical phone tested |
| Native iOS | Signed config, flags and resources (`PatchPilotData` Swift package, iOS 16+). App Store links and App Store Connect status deferred | P10 | Built, unpublished; tested on macOS and the iOS simulator, demo on the simulator | No Mach-O/framework downloads; no physical iPhone tested |

## Artifact formats

| Format id | Contents | Accepted for | Milestone |
|---|---|---|---|
| `rn-hermes-bundle-v1` | One Hermes bytecode bundle compiled by the runtime's exact `hermes-compiler` version, plus asset manifest and asset files | Bare RN runtimes | P4/P6 |
| `data-json-v1` | Typed config or flag revision | All SDKs | P4 (server), P10 (non-RN SDKs) |

Rejected everywhere: APK, AAB, IPA, DEX, JAR, ELF, Mach-O, `.so`, `.dylib`, frameworks, scripts, plain JS bundles for Hermes runtimes, archives with symlinks, traversal, duplicates or oversized expansion.

## React Native 0.89 facts (source-checked)

| Item | Value | Source |
|---|---|---|
| Latest stable | 0.89.1 | npm `react-native` |
| Architecture | New Architecture only (since 0.82) | RN 0.82 release post |
| JS engine | Hermes V1 default (since 0.84); `hermes-compiler` 260318099.0.9 at v0.89.0 | RN 0.84 post; `package.json` at v0.89.0 |
| Node | `^22.13.0 \|\| ^24.3.0 \|\| >= 26.0.0` | `package.json` engines at v0.89.0 |
| Android bundle override | `DefaultReactHost.getDefaultReactHost(..., jsBundleFilePath)` | `DefaultReactHost.kt` at v0.89.0 |
| iOS bundle override | `bundleURL` on the `RCTReactNativeFactory` delegate | `RCTReactNativeFactory.h` at v0.89.0 |
| JDK / AGP / min SDK / min iOS | Not yet verified | P6 |

## Server toolchain

See the version table in ADR-0002. P1 pins exact versions and re-checks for security patches.

## Local development machine (observed 2026-12-23)

| Tool | State | Needed for |
|---|---|---|
| macOS 26.6.2, arm64 | present | all |
| Go | **missing** (target go1.27.5) | P1 |
| Docker or compatible runtime | **missing** | P1 (Postgres, Redis, Keycloak, S3 emulator) |
| PostgreSQL client, sqlc, goose, govulncheck, staticcheck | **missing** (installable via `go install` once Go is present) | P1 |
| Node.js | 26.13.1 | frontends, RN tooling |
| npm, pnpm | present | frontends |
| Xcode | 27.0 (27A266a) | P6 iOS |
| Android SDK | platforms 35, 36, 37.0 | P6 Android |
| JDK | OpenJDK 17.0.17 | P6 Android (requirement unverified) |
| Flutter | 3.47.9 on a non-standard channel | P10/P11 only |
| GitHub CLI | 2.106.0, not logged in | optional |

## Test devices (observed 2026-12-23)

| Platform | State | Gap |
|---|---|---|
| Android physical | none attached | Need at least one current and one low-end device before P6 |
| iOS physical | three paired (iOS 26.6, 27.0.1, 27.2.1), all offline | Need one online plus Apple Developer Program membership for release builds |
| iOS simulators | iOS 27.0 | Not sufficient for gate evidence |
