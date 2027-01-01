# PatchPilot examples

`bare-rn/` is the React Native code-update sample (see its own README); it also reads a config value and a flag through the React Native data SDK, shows the store banner, and sends logs and errors through the React Native monitor SDK. The other folders are the data demos: four small apps that read signed remote config, a feature flag and two resource files through the PatchPilot data SDKs, against the local stack.

| Folder | App | SDK |
|---|---|---|
| `android-kotlin/` | Jetpack Compose | `sdk/kotlin` from Maven Local |
| `ios-swift/` | SwiftUI (`DataDemo.xcodeproj`) | `sdk/swift` as a local Swift package |
| `kmp/` | a shared Kotlin module, a Compose Android app and a SwiftUI iOS app | `sdk/kotlin` from Maven Local |
| `flutter/` | Flutter | `sdk/flutter/patchpilot_data` by path |
| `data-demo/` | the scripts that set up and change the data | the `patchpilot` CLI |

Every app has the same screen: an "Update available" banner when the store has a newer build, the title, a banner in the configured colour, an item count and ratio, the theme JSON, the `checkout.v2` flag's variant, the promo image and the catalog JSON from the resources, a signed UI screen (`ui/promo.json`, ADR-0035) drawn by the SDK's renderer with the last action a tap handed the app, the active revision, and a Refresh button. The Android, iOS and Flutter demos draw the screen; the KMP and React Native demos don't yet. Until a signed revision arrives it shows the defaults embedded in the build. It never refreshes by itself, so you see exactly when new data lands.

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
./setup-all.sh                      # every demo app below, in the organization named "sohan"
DEMO_APP=kotlin ./setup.sh          # or one app: kotlin, swift, kmp, flutter or rn
ORG_NAME=Acme DEMO_APP=swift ./setup.sh --embed-only   # another organization; stop after the embedded files
```

Each demo is its own PatchPilot app in an organization you already have (`ORG_NAME`, default `sohan`): Kotlin (Android), Swift (iOS), KMP (both), Flutter (both), and `rn`, which reuses bare-rn's own app and keys. The script signs in to the local Keycloak as the seeded `dev-customer` user with curl, the way the console does. If that account has an authenticator, pass its current code as `PATCHPILOT_OTP=123456`. It creates the app and a 7-day API token, and turns off two-person approval on the app's `production` channel so the demo can deploy alone. Then it makes a root key, content key and deployment key, signs root v1 and uploads it, creates schema `demo@1`, and writes `PatchPilotData.embedded.json` into that app's project (`patchpilot data embed`). Everything it makes is kept in `data-demo/.local/<app>/`, which git ignores; run it again and it reuses what is there. It refuses to run against anything but 127.0.0.1 or localhost. The local API rate-limits bursts: if `setup-all.sh` stops with "rate limited", wait a minute and run the app it stopped on again.

Every demo app calls `reportSession()` once at launch (ADR-0039), so its installs, reach, OS, SDK, channel and app version show in the console's Insights within a minute (the worker's rollup). React Native needs telemetry embedded: `patchpilot embed --platform <p> --delivery-url http://127.0.0.1:8082 --channel staging --telemetry` in `bare-rn`, with a token that has `releases:write`.

The schema keys are `home.title` (string), `banner.enabled` (bool), `banner.color` (string), `maxItems` (int), `ratio` (double) and `theme` (json).

It also reports a completed production store release 2.0.0 for each app it sets up, the way `patchpilot store` reports one after a real store change, so `POST /v1/store/check` answers `update_available` to the installed builds (1.0.0, 1.0 and the Flutter app's 0.1.0). The iOS embedded files get `appStoreId` 1234567890 (`APP_STORE_ID=… ./setup.sh` picks another); any number works, because only the banner's button uses it. And it writes the data embedded files for `bare-rn` into `bare-rn/patchpilot/<platform>/`, next to its code-update files.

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
# the Swift demo also takes PATCHPILOT_DEMO_SCROLL=1, which scrolls to the signed screen after each refresh
```

The Flutter app reads the variable on the iOS side and passes it over a method channel, because Dart's `Platform.environment` is empty on iOS.

## The store banner

Each app asks for a newer store build at launch and shows a banner above the data.

- iOS (`ios-swift`, `kmp`, `flutter`, `bare-rn`): the banner shows version 2.0.0, and its button calls `openStore`. That presents `SKStoreProductViewController`, which can't load a product on the simulator. The SDK then dismisses it and tries the App Store app, which the simulator doesn't have either, so the sheet closes and the app carries on. Launch `ios-swift` with `SIMCTL_CHILD_PATCHPILOT_DEMO_OPEN_STORE=1` to press the button once at launch.
- Android, Kotlin and KMP: the banner shows the server's answer (`PatchPilotData.storeStatus()`, or the KMP shared module's `storeVersion()`), then what Play says. Play's in-app update only answers for an app installed from Play, so a build installed with adb gets error -6 (`ERROR_INSTALL_NOT_ALLOWED`) and the button opens the Play listing.
- Android, Flutter and bare-rn: `PatchPilotStore.check()` and `checkStoreUpdate()` only offer an update that Play also offers, and neither SDK exposes the server's answer on its own. On an adb install the banner says that no update is offered here, with Play's error code.

To see Play's real flow, upload the build to a Play internal testing track or internal app sharing and install it from there.

## Monitoring in the Flutter demo

`flutter/` also depends on `sdk/flutter/patchpilot_monitor`. `main()` calls `Monitor.start(sendDebug: true)` before `runApp`, so the debug build sends, and the app has a Monitoring section with Grant consent, Send test error, Capture an error and Throw an uncaught error (caught by `FlutterError.onError`; the app keeps running). Nothing is sent until you tap Grant consent. The monitor's embedded file isn't written by `setup.sh`. After `DEMO_APP=flutter ./setup.sh`, write it with the demo's CLI, API token and project, from `examples/flutter`:

```sh
(cd ../.. && go build -o examples/data-demo/.local/patchpilot ./cmd/patchpilot)   # a CLI with `monitor embed`
source ../data-demo/.local/flutter/state.env
for p in android ios; do
  out=$([ $p = android ] && echo android/app/src/main/assets || echo ios/Runner)/PatchPilotMonitor.embedded.json
  PATCHPILOT_API_URL=http://127.0.0.1:8080 PATCHPILOT_TOKEN="$TOKEN" ../data-demo/.local/patchpilot monitor embed \
    --platform $p --ingest-url http://127.0.0.1:8084 --channel staging --out "$out" --dir ../data-demo/.local/flutter/project
done
```

Then run `make run-ingest` next to the other services, and on Android `adb reverse tcp:8084 tcp:8084` as well. Both files are git-ignored. The iOS build fails while `ios/Runner/PatchPilotMonitor.embedded.json` is missing, because the Runner target lists it.

## How the KMP demo is split

`kmp/shared` depends on the SDK and turns its values into one `DemoState` (`DemoData.state()` and `refresh()`). The Android app renders it with Compose. The iOS app is SwiftUI over the `Shared` framework, which Xcode builds with Gradle's `embedAndSignAppleFrameworkForXcode`. Compose Multiplatform would share the UI too, but it adds a plugin and a version matrix for a one-screen demo.

## React Native data in bare-rn

`bare-rn` depends on `@sohantalukder/patchpilot-react-native-data` (`file:../../sdk/react-native-data`). Its data embedded file belongs to the data demo app, not to the sample's own app, so the config values and the `checkout.v2` flag come from `data-demo/setup.sh` and `change.sh`. The app refreshes once at launch and shows `home.title`, the flag's variant, the active revision and the refresh outcome.

The Podfile points at `sdk/swift/PatchPilotData.podspec` and raises the iOS target to 16.0, which the data SDK needs. `android/build.gradle` adds Maven Local for the `io.github.sohantalukder` group, because the app resolves the Kotlin SDK too. Build it as the sample's README says: `cd ios && pod install`, then the Release simulator build, and `./gradlew assembleRelease` for Android.

## Versions

Kotlin 2.3.21, Android Gradle Plugin 9.2.1 and Gradle 9.4.1 for `android-kotlin` and `kmp` (as `sdk/kotlin`), with compileSdk 36, minSdk 24, Compose BOM 2026.03.01 and activity-compose 1.12.4. Newer Compose releases need compileSdk 37.1. The Flutter app keeps the Flutter 3.47.9 template's Android build (AGP 9.1.0, Kotlin 2.4.0, Gradle 9.3.1), the same as the plugin's own example. All iOS apps target iOS 16.
