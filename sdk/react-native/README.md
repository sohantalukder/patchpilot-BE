# PatchPilot for bare React Native

Signed over-the-air updates for the JavaScript and assets of a bare React Native app. The SDK checks two signatures from keys that stay on your machine, downloads and hashes every file, starts the update on the next cold start, and goes back to the last good bundle when an update fails to report health. It never replaces native code. ADR-0016 has the design.

Status: unpublished (version 0.1.0). The signing design (ADR-0005, ADR-0014, ADR-0015) still needs its independent security review, so don't turn updates on in a customer app yet.

## Support

| | Supported |
|---|---|
| React Native | 0.89.x only (tested on 0.89.1) |
| Architecture | New Architecture (TurboModule) |
| Engine | Hermes, compiled with the `hermes-compiler` that ships with your React Native version |
| Android | 7.0 (API 24) and later; tested on Android 16 (Samsung Galaxy A34, release build) |
| iOS | 15.1 and later; tested on the iOS simulator (iPhone 18 Pro, release build). Not yet tested on a physical iPhone. |
| Expo | Not supported, and Expo projects are refused by the CLI |

React Native ships a new minor about every two months. Each one needs a new SDK release after release builds pass on both platforms; until then the CLI refuses the new version.

## Install

```sh
npm install @sohantalukder/patchpilot-react-native
cd ios && pod install
```

## Before every store build

The store build carries a small file with your app's IDs, its native runtime, the channel it follows, the delivery URL and your trust root. Write it from the same checkout you build from, after `npm install` and `pod install`:

```sh
patchpilot embed --platform android --delivery-url https://updates.example.com --channel production --telemetry
patchpilot embed --platform ios --delivery-url https://updates.example.com --channel production --telemetry
```

Leave out `--telemetry` to send no events at all (see Telemetry below).

This writes `patchpilot/<platform>/PatchPilot.embedded.json` and registers the build's native runtime. Any change to native code, native dependencies, React Native, Hermes, the build variant or the ABIs gives a new runtime, so run it again before each store build.

## Android

Add the embedded file to the app's assets in `android/app/build.gradle`:

```gradle
android {
    sourceSets.main.assets.srcDirs += "../../patchpilot/android"
}
```

Pass the SDK's choice to the React host in `MainApplication.kt`. In debug builds keep Metro:

```kotlin
import dev.patchpilot.rn.PatchPilot

override val reactHost: ReactHost by lazy {
  getDefaultReactHost(
    context = applicationContext,
    packageList = PackageList(this).packages,
    jsBundleFilePath = if (BuildConfig.DEBUG) null else PatchPilot.bundleFile(applicationContext),
  )
}
```

## iOS

Add `patchpilot/ios/PatchPilot.embedded.json` to the app target's resources in Xcode (it is outside `ios/`, so add it by reference). Then return the SDK's choice from your React Native factory delegate:

```swift
import PatchPilotReactNative

override func bundleURL() -> URL? {
  #if DEBUG
  RCTBundleURLProvider.sharedSettings().jsBundleURL(forBundleRoot: "index")
  #else
  PatchPilot.shared.bundleURL() ?? Bundle.main.url(forResource: "main", withExtension: "jsbundle")
  #endif
}
```

## JavaScript

```ts
import { checkForUpdate, getStatus, markHealthy, setTelemetryEnabled } from "@sohantalukder/patchpilot-react-native";

// Once your first screen works:
markHealthy();

// When it suits your app, for example at launch:
const result = await checkForUpdate(); // { status, updateId, error }
```

`markHealthy()` is required. An update that starts twice without calling it is set aside, and the app goes back to the last good bundle. Call it once your first screen renders and the app can do its main job. If the app keeps running for 5 seconds after the call, the update becomes the one to keep.

`checkForUpdate()` never rejects. `status` is `update_available` (downloaded and waiting for the next cold start), `withdrawn` (the next start uses the store bundle), `no_update`, `quarantined` (an update was offered but failed on this device before), `temporarily_unavailable`, `error` or `disabled` (no valid embedded file). The running app never changes under the user.

`getStatus()` returns what runs now, what waits, the generation, the last check, the last problem and whether telemetry is on, for a diagnostics screen or a support ticket.

## Store update prompts

These tell the app when a newer store build (not an OTA update) is out. They ask delivery-api's `POST /v1/store/check` with the build's version name.

```ts
import { checkStoreUpdate, completeStoreUpdate, openStore, startStoreUpdate } from "@sohantalukder/patchpilot-react-native";

const update = await checkStoreUpdate(); // { latestVersion, priority, stalenessDays } or null; rejects if the check fails
if (update) {
  // Android: Play In-App Updates. Resolves false on iOS.
  if (await startStoreUpdate("flexible")) { /* once Play has downloaded it: */ await completeStoreUpdate(); }
  // iOS: the App Store page for your app's numeric App Store ID. On Android this opens the Play listing.
  await openStore("1234567890");
}
```

On Android, `checkStoreUpdate()` returns an update only when Play also offers one to this device, and the SDK depends on `com.google.android.play:app-update:2.1.0`. The SDK doesn't report Play's download progress, so call `completeStoreUpdate()` when it suits the app, for example on the next resume. Pass your own App Store ID to `openStore()`: the server's answer never names a store page. Nothing here blocks the app or forces an update; the app decides whether and when to ask.

Config, flags and resource files are a separate package: `sdk/react-native-data`.

## Telemetry

Events are off unless you embed the build with `--telemetry`. With it on, the SDK records a session at each cold start and, for each update, when it was downloaded (or failed to, with a short code), first started, confirmed healthy or set aside. Each event carries a random ID, its type, a time in seconds and the update ID. A batch adds the app's IDs, the platform, runtime, channel and the installation ID from `getStatus()`, which is random and changes when the app is reinstalled. Since 0.2.0 it also carries the OS version, cut to major and minor (for example Android 14 or iOS 18.2), and the SDK version, so the dashboard can tell whether failures follow one OS or an old SDK. There is no device model, advertising ID, IP address, user data, log or stack trace.

The server also records the country each batch came from: it looks the connection's address up in a local country file, keeps the two-letter code and drops the address. Owners and admins can turn this off per app in the console (app Settings, "Record country"). While it is on, declare approximate location in your privacy labels: "Coarse Location" on the App Store and "Approximate location" on Google Play.

Events wait in a file of at most 200 (the oldest go first) and leave after an update check, in the same background call. They feed the dashboard's charts and, if you set one, a deployment's guardrail, which can pause a rollout but never roll it back.

If your app asks users for consent, call `setTelemetryEnabled(false)` until they agree. Turning it off deletes events not yet sent, and the choice survives restarts. `DeleteInstallationData` in the dashboard API removes one installation's stored events.

## Shipping an update

```sh
patchpilot bundle --platform android
patchpilot update create --platform android --bundle build/patchpilot/android/bundle/index.android.bundle \
  --assets build/patchpilot/android/assets --key content.pem
patchpilot deploy create --update <update id> --channel staging --max-percent 100
patchpilot deploy step <deployment id> --percent 10 --key deployment.pem
```

## What the SDK guarantees, and what it doesn't

It only runs bundles whose content and rollout step verify against the root in the store build, for this app, platform, native runtime and channel, at a generation above the last one it accepted. It re-checks every file's SHA-256 before each start. With no network, or any error, it keeps running what it has.

Health detection is imperfect. A crash inside the first 5 seconds after `markHealthy()` counts as a failed start, but an update that renders its first screen and breaks later stays. A user swiping the app away also counts as a start, which is why the limit is two. With telemetry on, set-aside updates show up in the dashboard as rolled back.

The trust root in a store build can't change without a new store build. Losing the root key means a new app root and a store release (`docs/ops/key-rotation.md`).

## Local testing

Plain http is allowed only to `127.0.0.1` and `localhost`, so a local delivery API works through `adb reverse tcp:8082 tcp:8082` on Android and directly from the iOS simulator. Android also needs a network security config that allows cleartext to those two hosts; the sample app has one. A physical iPhone needs https it trusts.

## Tests

`make sdk-test` runs all 50 protocol vectors and 7 bucket vectors against the Kotlin and Swift code that ships, plus the engine scenarios on both: staging, promotion, crash quarantine, tampering, replay, bad downloads, withdrawal, store upgrades and outages.
