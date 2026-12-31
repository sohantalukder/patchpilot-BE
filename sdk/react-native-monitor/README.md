# PatchPilot monitoring for bare React Native

Logs, handled errors and sessions (monitor-v1, ADR-0036) from bare React Native apps. The module calls the native monitor cores in this repository: the Kotlin core (`sdk/kotlin/monitor`) on Android and the Swift core (`sdk/swift`, target `PatchPilotMonitor`) on iOS. Those cores redact, cap, queue, apply consent and send. The JavaScript code only turns errors into protocol form and carries calls across a TurboModule.

It's a separate package from `@sohantalukder/patchpilot-react-native` (over-the-air updates) and `@sohantalukder/patchpilot-react-native-data`, so an app that doesn't want monitoring links no monitor code.

Status: unpublished (version 0.1.0), and the protocol has not had its independent security review yet (ADR-0005). Don't ship it in a production app.

## Support

| | Supported |
|---|---|
| React Native | 0.89.x, New Architecture (TurboModule) |
| Android | minSdk 24 |
| iOS | 16.0 and later, through CocoaPods |
| Expo | Not supported |

## Install

The package and the native cores aren't on npm, Maven Central or a CocoaPods trunk yet. Add them from a checkout of this repository:

```sh
npm install ../patchpilot-BE/sdk/react-native-monitor
```

### Android

The Kotlin core `io.github.sohantalukder:patchpilot-monitor:0.1.0` comes from your local Maven repository. Publish it once, and again after it changes:

```sh
cd patchpilot-BE/sdk/kotlin
ANDROID_HOME=~/Library/Android/sdk ./gradlew :patchpilot-monitor:publishToMavenLocal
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

CocoaPods can't depend on a SwiftPM package, so `sdk/swift` carries a local podspec, `PatchPilotMonitor.podspec`, that compiles the same Swift sources. Point your `ios/Podfile` at it, inside the app target:

```ruby
pod 'PatchPilotMonitor', :path => '../../patchpilot-BE/sdk/swift'
```

The core needs iOS 16, and a React Native 0.89 template sets 15.1. Raise it in the Podfile (`platform :ios, '16.0'`) and in the app target's deployment target, then run `pod install`.

## Before every store build

Write `PatchPilotMonitor.embedded.json` with the CLI and ship it with the app: as an Android asset, and in the iOS app bundle.

```sh
patchpilot monitor embed --platform android --ingest-url https://ingest.example.com
patchpilot monitor embed --platform ios --ingest-url https://ingest.example.com
```

Without the file, `start` returns false and every other call does nothing.

## Use

```ts
import { Monitor } from "@sohantalukder/patchpilot-react-native-monitor";

Monitor.start();                       // once, at the top of index.js
Monitor.setConsent("granted");         // or "pending" (the default) or "refused"
Monitor.log.warning("Cart was empty at checkout", { cartId });
Monitor.addStep("Tapped Pay");
Monitor.captureError(error);
Monitor.setUser("u-4821");
Monitor.sendTestError();
```

| Function | Does |
|---|---|
| `start({ sendDebug? })` | Starts the core once per process and resolves true when it runs. False when the embedded file is missing or invalid, in a debug build without `sendDebug: true`, or after three starts of this app version died during start-up. A reloaded JavaScript bundle gets the first answer again. |
| `setConsent(consent)` | `pending` keeps records on the device for at most 7 days, `granted` lets them leave, `refused` deletes them and stops collecting. Saved across starts. Any other value throws a `TypeError`. |
| `log.debug`, `log.info`, `log.warning`, `log.error(body, attributes?)` | A log record and a step. Attribute values are strings, numbers or booleans; numbers arrive as doubles. |
| `addStep(body)`, `addScreen(name)` | A step, or the current screen, in the timeline sent with the next error. |
| `captureError(error)` | A handled error. An `Error` is sent with its `cause` chain (at most 8) and its `stack` as the raw trace; any other value is sent as one `Error` with `String(value)`. |
| `setUser(id)` | Errors carry this ID (stored hashed by the server) until it is set to null. |
| `sendTestError()` | A handled `PatchPilotTestError`, sent at once, for the console's setup checklist. |
| `flush()` | Sends now. |

## Uncaught errors

After a successful `start`, the module installs two handlers once per JavaScript runtime, and each calls the handler installed before it:

- `ErrorUtils.setGlobalHandler`: an uncaught error is sent with `mechanism` `jsGlobal`, `handled` false. A fatal one, with its `crashed` session, is on disk before React Native's own handler runs, because `captureException` is a synchronous TurboModule method.
- Unhandled promise rejections (`jsPromise`, not fatal) through Hermes's rejection tracker, in release builds only: in a debug build that single slot belongs to LogBox, so rejections there aren't reported. A rejection value that isn't an `Error` is sent as one `Error` with `String(value)`.

Every exception carries frames parsed from its `stack` (Hermes, V8 and JavaScriptCore formats), failing frame first, at most 50. A frame is in the app when its file is outside `node_modules`; native frames never are. The stack text also goes along unchanged as the raw trace.

The core redacts emails, card numbers and secret-looking attribute keys before anything is written, and on Android it follows foreground and background through activity callbacks, even when JavaScript starts it after the first activity.

## Not yet

- Symbolication: frames name the bundle, and a Hermes release frame carries line 1 and the bytecode offset; source maps come in phase A3.
- The bundle digest and OTA update ID in each session's code (`setCode`), so errors aren't yet tied to the JavaScript that ran (phase A3).
- Screenshots, video and tap steps.

## Tests

```sh
npm test
```

runs the JavaScript API against a fake native module with Node's test runner. The native sides are the Kotlin and Swift cores, tested in their own directories (`make sdk-monitor-test`).
