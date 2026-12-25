# PatchPilot examples

`bare-rn/` is the React Native code-update sample (see its own README). The other folders are the data demos: four small apps that read signed remote config, a feature flag and two resource files through the PatchPilot data SDKs, against the local stack.

| Folder | App | SDK |
|---|---|---|
| `android-kotlin/` | Jetpack Compose | `sdk/kotlin` from Maven Local |
| `ios-swift/` | SwiftUI (`DataDemo.xcodeproj`) | `sdk/swift` as a local Swift package |
| `kmp/` | a shared Kotlin module, a Compose Android app and a SwiftUI iOS app | `sdk/kotlin` from Maven Local |
| `flutter/` | Flutter | `sdk/flutter/patchpilot_data` by path |
| `data-demo/` | the scripts that set up and change the data | the `patchpilot` CLI |

Every app has the same screen: the title, a banner in the configured colour, an item count and ratio, the theme JSON, the `checkout.v2` flag's variant, the promo image and the catalog JSON from the resources, the active revision, and a Refresh button. Until a signed revision arrives it shows the defaults embedded in the build. It never refreshes by itself, so you see exactly when new data lands.

None of this is production setup. The keys are throwaway local test keys, the apps allow plain http to the device's own loopback, and the SDKs haven't had their security review (ADR-0005).

## What you need

- The local stack: `make dev migrate`, then `make run-customer`, `make run-delivery` and `make run-worker` in the repository root. The scripts expect customer-api on 127.0.0.1:8080, delivery-api on :8082 and the local Keycloak on :58080.
- Go, `curl` and `jq` for the scripts.
- Android: the Android SDK in `~/Library/Android/sdk` (or `ANDROID_HOME`), JDK 17, and an emulator or phone. Publish the Kotlin SDK once: `cd sdk/kotlin && ANDROID_HOME=~/Library/Android/sdk ./gradlew publishToMavenLocal`.
- iOS: Xcode 27 and a simulator. The apps target iOS 16.
- Flutter 3.47.9 for `flutter/`.

## 1. Set up the data

```sh
cd examples/data-demo
./setup.sh --embed-only
```

The script signs in to the local Keycloak as the seeded `dev-customer` user with curl, the way the console does, and creates an organization, an app and a 7-day API token. It turns off two-person approval on the app's `production` channel so the demo can deploy alone. Then it makes a root key, content key and deployment key, signs root v1 and uploads it, creates schema `demo@1`, and writes `PatchPilotData.embedded.json` into each app (`patchpilot data embed`). Everything it makes is kept in `data-demo/.local/`, which git ignores; run it again and it reuses what is there. It refuses to run against anything but 127.0.0.1 or localhost.

The schema keys are `home.title` (string), `banner.enabled` (bool), `banner.color` (string), `maxItems` (int), `ratio` (double) and `theme` (json).

## 2. Build and start an app

The embedded file holds your local app ID and root, so build after step 1.

Android (both Android apps and the Flutter app reach the Mac through `adb reverse`):

```sh
adb reverse tcp:8082 tcp:8082     # delivery API
adb reverse tcp:58333 tcp:58333   # local object store, where resource download links point
cd examples/android-kotlin && ./gradlew :app:installDebug
cd examples/kmp && ./gradlew :androidApp:installDebug
cd examples/flutter && flutter run -d emulator-5554
```

iOS (the simulator reaches 127.0.0.1 directly):

```sh
cd examples/ios-swift
xcodebuild -project DataDemo.xcodeproj -scheme DataDemo -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -derivedDataPath build build
xcrun simctl install booted build/Build/Products/Debug-iphonesimulator/DataDemo.app

cd examples/kmp/iosApp   # a build phase runs ./gradlew :shared:embedAndSignAppleFrameworkForXcode
xcodebuild -project iosApp.xcodeproj -scheme iosApp -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -derivedDataPath build build
xcrun simctl install booted build/Build/Products/Debug-iphonesimulator/iosApp.app

cd examples/flutter && flutter run -d "iPhone 18 Pro"
```

Each app opens on its embedded defaults: "Welcome (embedded default)", banner off, no flag, no image.

## 3. Publish, change, withdraw

```sh
./setup.sh      # revision "Spring sale", blue banner, both resources, checkout.v2 split 50/50; production at 100%
./change.sh     # a new revision: "Summer sale", red banner
./withdraw.sh   # withdraws the deployment; the apps go back to their defaults
```

Tap Refresh after each one. `setup.sh` and `change.sh` draft one revision per platform, sign it with the content key, create a data deployment on `production` and sign a 100% step with the deployment key. Half of the installations get `checkout.v2` = `on` and half get `off`, decided on the device from its installation ID.

To see a tampered resource refused, change a stored object in the local object store, publish, and tap Refresh: the app reports `error digest` and keeps the values it had.

## Scripted runs on the iOS simulator

The simulator has no tap command. Launching an app with `PATCHPILOT_DEMO_REFRESH=1` in its environment runs the Refresh button's action once at launch:

```sh
SIMCTL_CHILD_PATCHPILOT_DEMO_REFRESH=1 xcrun simctl launch booted dev.patchpilot.demo.swift
```

The Flutter app reads the variable on the iOS side and passes it over a method channel, because Dart's `Platform.environment` is empty on iOS.

## How the KMP demo is split

`kmp/shared` depends on the SDK and turns its values into one `DemoState` (`DemoData.state()` and `refresh()`). The Android app renders it with Compose. The iOS app is SwiftUI over the `Shared` framework, which Xcode builds with Gradle's `embedAndSignAppleFrameworkForXcode`. Compose Multiplatform would share the UI too, but it adds a plugin and a version matrix for a one-screen demo.

## Versions

Kotlin 2.3.21, Android Gradle Plugin 9.2.1 and Gradle 9.4.1 for `android-kotlin` and `kmp` (as `sdk/kotlin`), with compileSdk 36, minSdk 24, Compose BOM 2026.03.01 and activity-compose 1.12.4. Newer Compose releases need compileSdk 37.1. The Flutter app keeps the Flutter 3.47.9 template's Android build (AGP 9.1.0, Kotlin 2.4.0, Gradle 9.3.1), the same as the plugin's own example. All iOS apps target iOS 16.
