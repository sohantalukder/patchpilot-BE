# SDK versions and changelog

Last checked: 2026-12-28, against the package manifests under `sdk/`, `git tag -l 'sdk*'`, `git ls-remote --tags origin` and `git log` on each SDK folder. Commit hashes are in this repository.

PatchPilot is a working name and not a cleared trademark. Package names that contain it may have to change before a public release (risk R10).

## Current versions

| Package | Folder | Version | Registry | Published |
|---|---|---|---|---|
| `@sohantalukder/patchpilot-react-native` (OTA updates, store prompts, telemetry) | `sdk/react-native` | 0.2.0 | npm (`private: true` today) | No. Needs founder approval |
| `@sohantalukder/patchpilot-react-native-data` | `sdk/react-native-data` | 0.1.0 | npm (`private: true` today) | No. Needs founder approval |
| `io.github.sohantalukder:patchpilot-data` (Kotlin, KMP) | `sdk/kotlin` | 0.1.0 | Maven Central | No. Signed bundle built; needs the founder's Central Portal upload |
| `io.github.sohantalukder:patchpilot-store` (Kotlin, KMP) | `sdk/kotlin/store` | 0.1.0 | Maven Central | No. Unsigned bundle built; a signed one has not been made |
| `@sohantalukder/patchpilot-react-native-monitor` | `sdk/react-native-monitor` | 0.1.0 | npm | No |
| `io.github.sohantalukder:patchpilot-monitor` (Android, JVM) | `sdk/kotlin/monitor` | 0.1.0 | Maven Central | No |
| `PatchPilotMonitor` (Swift) | `sdk/swift` | 0.1.0 (podspec) | SwiftPM, CocoaPods | No |
| `patchpilot_monitor` (Flutter) | `sdk/flutter/patchpilot_monitor` | 0.1.0 | pub.dev | No |
| `io.github.sohantalukder:patchpilot-ui` (Compose and Compose Multiplatform) | `sdk/kotlin/ui` | 0.1.0 | Maven Central | No. New 2027-01-01; unsigned, not bundled |
| `PatchPilotData`, `PatchPilotStore`, `PatchPilotUI` (Swift) | `sdk/swift` | 0.1.0 (podspec; SwiftPM has no version until a tag exists) | SwiftPM from a separate tagged repository; `PatchPilotData.podspec` on CocoaPods trunk | No. Needs a separate public repository |
| `patchpilot_data` (Flutter) | `sdk/flutter/patchpilot_data` | 0.1.0 | pub.dev (`publish_to: none` today) | No. Needs the founder's pub.dev sign-in and the Kotlin and Swift SDKs published first |
| `@sohantalukder/patchpilot-rpc` (Connect RPC types for the first-party dashboards, not for app integrators) | `sdk/ts` | 0.12.0 | GitHub Packages | 0.12.0 no. Earlier versions: see below |

All app SDKs are MIT licensed (founder decision 2026-12-26). The RPC package is `UNLICENSED` and only the PatchPilot frontends use it. Publishing steps and order: `docs/sdk/publishing.md`.

## App monitoring SDKs (0.1.0, unreleased)

ADR-0036 and its amendments, ADR-0040 to ADR-0058. None is published, and a lawyer's reading is needed before a customer's real users send data.

- Logs, errors and sessions with consent, redaction, a device queue and a per-installation token (A1, A2); readable JavaScript, Dart, R8, native and iOS frames with `patchpilot symbols` (A3, B1, B2, S6).
- Masked screenshots and frames with errors (A4, A5), session replay (S10) and user feedback (S11).
- Android crashes and ANRs from `ApplicationExitInfo` (B1); iOS crashes and hangs from MetricKit (B2).
- Traces, app starts, screen loads and frames, HTTP timing (U5, S5), custom metrics (S8) and Android profiles (S13).
- Messages, extra data and app attachments (S6).

## Signed UI screens (2027-01-01, unreleased, under 0.1.0)

P13 slices B1 to B3 (ADR-0035 amendment). Rendering stays off for customer apps until the external review (ADR-0005).

- `patchpilot-data` (Kotlin) and `PatchPilotData` (Swift): `screen(id)`, `screenFailure(id)`, the `SignedScreen` model and its resolved JSON (`toJson()`, `json()`).
- New `patchpilot-ui` (Kotlin, Compose Multiplatform 1.11.1) and `PatchPilotUI` (Swift, SwiftUI): `PatchPilotScreen`.
- `patchpilot_data` (Flutter): `screen()`, `screenFailure()`, `SignedScreen`, `ScreenAction` and the `PatchPilotScreen` widget, through a new Pigeon call.
- `@sohantalukder/patchpilot-rpc` 0.44.0: `GetRevisionData.screens` (`DataScreen`).

## React Native OTA SDK (`@sohantalukder/patchpilot-react-native`)

### 0.2.0 (2026-12-27, unpublished)

- Device event batches carry the OS version cut to major.minor and the SDK version (`a6ce1e2`). Android reads `Build.VERSION.RELEASE`, iOS reads `ProcessInfo.operatingSystemVersion`. Nothing else is added: no device model, IP address or free text (ADR-0017 amendment).
- The server must accept these fields before apps ship 0.2.0. See `migration-notes.md`.
- Not compiled in a React Native host app here: the Android and iOS module wrappers that pass the two values in (PROGRESS, P12 insights slice 6).

### Unreleased changes made under 0.1.0 (2026-12-26)

These landed after 0.1.0 was set and before the bump to 0.2.0. Nothing was published, so they ship in 0.2.0.

- Store update prompts: `checkStoreUpdate`, `startStoreUpdate`, `completeStoreUpdate`, `openStore` (`8cc5348`), with the store check in the Kotlin and Swift cores (`f6834ef`). Adds `com.google.android.play:app-update:2.1.0` to the Android build and uses StoreKit on iOS. Never forces an update.
- MIT license (`d675569`).

### 0.1.0 (2026-12-25, unpublished)

- Bare React Native SDK for signed Hermes bundle updates: check, download, verify against the embedded root, activate on next launch, fall back to the embedded bundle (`d553059`).
- iOS TurboModule, startup timing and integration guide (`d724c8d`).
- Opt-in device events, off unless the build is embedded with `--telemetry` (`f82e678`).

## React Native data SDK (`@sohantalukder/patchpilot-react-native-data`)

### 0.1.0 (2026-12-26, unpublished)

- TurboModule over the Kotlin and Swift data SDKs: signed config, flags and resources, plus `storeStatus()` (`0612dd2`). JavaScript does no verification.
- Install notes: Maven Local in the app and an iOS 16 Podfile (`5c6b0d7`). These go away once the native SDKs are published.

## Kotlin and KMP (`patchpilot-data`, `patchpilot-store`)

### 0.1.0 (2026-12-26, unpublished)

- `patchpilot-data`: data protocol v1 core with the shared vectors (`6416545`), data engine, public API and platform layers (`c0975c8`).
- Fixes before release: keep data generations across embedded file changes, which closed a replay of older unexpired steps (`a103d33`); report `data_available` after a switch, like Swift (`898d015`); never follow redirects (`1f27e9b`).
- `storeStatus()` for `/v1/store/check` and an optional `appStoreId` in the embedded file (`7c86d52`).
- `patchpilot-store`: Play In-App Updates and the App Store page (`22ad879`), `openStore(activity)` for the Play listing (`1d9467a`).
- Build: Maven Central POM, javadoc jar, optional signing (`e46d258`); Maven group moved from `dev.patchpilot` to `io.github.sohantalukder` before any release (`b0faa29`); MIT license (`d675569`).

## Swift (`PatchPilotData`, `PatchPilotStore`)

### 0.1.0 (2026-12-26, unpublished)

- `PatchPilotData`: data protocol core and vectors (`4d80aff`), data engine, public API and engine tests (`9e5808b`).
- Fix before release: keep data generations across embedded file changes (`a6dedfe`).
- `storeStatus()` and an optional `appStoreId` (`355fe0c`).
- `PatchPilotStore` product with `check()` and `openStore(from:)` (`68e08b7`).
- Local `PatchPilotData.podspec` for the React Native data SDK (`0612dd2`). Its `source` points at a tag (`swift-data-sdk-v0.1.0`) that does not exist yet.
- MIT license (`d675569`).

## Flutter (`patchpilot_data`)

### 0.1.0 (2026-12-26, unpublished)

- Dart API over Pigeon (`9100b0b`), Android host over the Kotlin SDK (`a441c71`), iOS host over the Swift SDK (`ebe8aac`).
- Fix before release: Android getters read one snapshot (`334043c`).
- `PatchPilotStore` over the native store modules (`2acca8f`).
- pub.dev metadata, `meta` dependency and package CHANGELOG (`b4d4420`); MIT license (`d675569`).

## Dashboard RPC package (`@sohantalukder/patchpilot-rpc`)

The release workflow (`.github/workflows/release-sdk.yml`) publishes to GitHub Packages when a `sdk-vX.Y.Z` tag is pushed. Tags on `origin`: 0.1.0, 0.2.0, 0.3.0, 0.4.0, 0.8.0, 0.9.0, 0.10.0. PROGRESS records 0.8.0 as published. Whether the workflow runs for 0.9.0 and 0.10.0 succeeded was not checked here (no `gh` session). 0.6.0 and 0.11.0 were set in `package.json` but never tagged.

| Version | Commit | Adds |
|---|---|---|
| 0.12.0 | `c076ec5` (unpublished) | Email alert choices. Since then, still under 0.12.0: Insights delivery and versions, failed devices, usage by day and silent apps, weekly and monthly active, hourly app starts, OS and SDK version in device events |
| 0.11.0 | `4d7c3ef` (not tagged) | Activity log paging and search; then cursor paging on every list, profile and account changes through the IdP, turning the sign-in code off |
| 0.10.0 | `e902eaf` | Sign out everywhere, sign-in bound to the browser, customer two-factor |
| 0.9.0 | `c6bf438` | Billing; then support grants, incident holds, staff audit, approvals, failed jobs, debug logs, tickets, export, webhooks, data, app framework, store (tag placed after P10.1) |
| 0.8.0 | `52aa213` | Analytics, operations and the response model (ADR-0018) |
| 0.6.0 | `7f7ce1f` (not tagged) | Artifacts, roots, updates, deployments, device check |
| 0.4.0 | `6b006c0` | AppService |
| 0.3.0 | `410bb2d` | ApiTokenService |
| 0.2.0 | `59ddebd` | Customer sign-in SessionService; then staff sign-in, OrganizationService and staff types |
| 0.1.0 | `fe0fbd0` | First package and release workflow |

0.12.0 has changed six times since it was set and was never published. Publish it from the current tree, or bump to 0.13.0 first; the frontend currently builds against a local 0.12.0 tarball.

## CLI

The `patchpilot` CLI version comes from `-ldflags` at build time (`internal/cli/run.go`, default `dev`). There are no CLI release tags or published binaries yet.
