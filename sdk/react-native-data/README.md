# PatchPilot data for bare React Native

Signed remote config, feature flags and resource files (data protocol v1) for bare React Native apps. The module calls the native data SDKs in this repository: the Kotlin SDK (`sdk/kotlin`) on Android and the Swift SDK (`sdk/swift`) on iOS. Those SDKs check every signature, target and generation. The JavaScript code does no verification and no cryptography; it only carries values across a TurboModule.

It's a separate package from `@sohantalukder/patchpilot-react-native` (over-the-air updates), so an app that only wants updates doesn't need the data SDKs, and the other way round.

Status: unpublished (version 0.1.0), and the protocol has not had its independent security review yet (ADR-0005). Don't ship it in a production app.

## Support

| | Supported |
|---|---|
| React Native | 0.89.x, New Architecture (TurboModule) |
| Android | minSdk 24 |
| iOS | 16.0 and later, through CocoaPods |
| Expo | Not supported |

## Install

The package and the native SDKs aren't on npm, Maven Central or a CocoaPods trunk yet. Add them from a checkout of this repository:

```sh
npm install ../patchpilot-BE/sdk/react-native-data
```

### Android

The Kotlin SDK `io.github.sohantalukder:patchpilot-data:0.1.0` comes from your local Maven repository. Publish it once, and again after it changes:

```sh
cd patchpilot-BE/sdk/kotlin
ANDROID_HOME=~/Library/Android/sdk ./gradlew publishToMavenLocal
```

The module's `android/build.gradle` reads `mavenLocal()` for the `io.github.sohantalukder` group only. The app resolves that library too, so add the same repository for every project in `android/build.gradle`:

```groovy
allprojects {
    repositories {
        mavenLocal { content { includeGroup("io.github.sohantalukder") } }
    }
}
```

### iOS

CocoaPods can't depend on a SwiftPM package, so `sdk/swift` carries a local podspec, `PatchPilotData.podspec`, that compiles the same Swift sources. Point your `ios/Podfile` at it, inside the app target:

```ruby
pod 'PatchPilotData', :path => '../../patchpilot-BE/sdk/swift'
```

The SDK needs iOS 16, and a React Native 0.89 template sets 15.1. Raise it in the Podfile (`platform :ios, '16.0'`) and in the app target's deployment target, then run `pod install`.

## Before every store build

Write `PatchPilotData.embedded.json` with the CLI and ship it with the app: as an Android asset, and in the iOS app bundle.

```sh
patchpilot data embed --schema main@1 --platform android --delivery-url https://updates.example.com
patchpilot data embed --schema main@1 --platform ios --delivery-url https://updates.example.com
```

The app uses the defaults in that file until a signed revision is active.

## Use

```ts
import * as PatchPilotData from "@sohantalukder/patchpilot-react-native-data";

const title = (await PatchPilotData.getString("home.title")) ?? "Welcome";
const banner = await PatchPilotData.flag("new-banner", { tier: "gold" });
const logo = await PatchPilotData.resource("img/logo.png"); // a local file path, or null

const sub = PatchPilotData.addChangeListener((revisionId) => {
  // new values are active; read them again
});
await PatchPilotData.refresh();
sub.remove();
```

| Function | Returns |
|---|---|
| `getBool`, `getInt`, `getDouble`, `getString(key)` | the value of that type, or null |
| `getJson(key)` | the decoded value of a `json` key, or null |
| `flag(key, attributes?)` | `{variant, value}`, or null while no signed revision defines the flag. Attributes never leave the device. |
| `resource(path)` | the local file path of a resource of the active revision, or null. Show SVG with an image component, never a web view. |
| `revisionId()` | the active revision ID, or null while the embedded defaults are in use |
| `refresh()` | `{status, revisionId, error}`: `data_available`, `withdrawn`, `no_update`, `temporarily_unavailable` or `error`. It never rejects for network or verification failures, and a failed refresh keeps the current values. |
| `addChangeListener(fn)` | a subscription; `fn` gets the revision ID after each switch |

Each getter reads one snapshot on the native side, so a refresh between two calls can't hand you values from two revisions in one answer. Two separate calls can still straddle a switch; read again after the change event if that matters.

`getInt` returns a JavaScript number, so integers beyond 2^53 lose precision.

The first call reads the embedded file and starts the native SDK. If the file is missing or invalid, calls reject with code `patchpilot_data`.

## Tests

```sh
npm test
```

runs the JavaScript API against a fake native module with Node's test runner. The native sides are the Kotlin and Swift SDKs, tested in their own directories.
