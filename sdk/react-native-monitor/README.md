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
| `start({ sendDebug?, accessibilityContext? })` | `accessibilityContext: true` also sends the device's accessibility settings with each error (off by default; screen-reader use can reveal a disability). Starts the core once per process and resolves true when it runs, after naming the session's bundle (see "Which bundle ran"). False when the embedded file is missing or invalid, in a debug build without `sendDebug: true`, or after three starts of this app version died during start-up. A reloaded JavaScript bundle gets the first answer again. |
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

## Which bundle ran

Each session names the JavaScript it ran (`code.updateId` and `code.bundleDigest`), so the server can find the source map for its frames. A first successful `start` works this out off the main thread, saves it in the session header through the core's `setCode`, and only then resolves:

- When `@sohantalukder/patchpilot-react-native` started an update in this process, the update's ID and the SHA-256 of its entry bundle, which that SDK verified before launch. The module reads it at run time (`PatchPilot.launchedUpdate()`), so an app without the OTA package links nothing extra.
- Otherwise, the SHA-256 of the bundle built into the app: the `index.android.bundle` asset on Android, `main.jsbundle` on iOS. That's the same file and the same value `patchpilot` computes over the built bundle. The first start of a new binary reads the whole file; the result is saved (SharedPreferences, UserDefaults) under the app's version, build and install time on Android, or version, build and the bundle file's size and date on iOS, so later starts don't read it again.
- A debug build loads its JavaScript from Metro, so its sessions carry no digest.

A crash before the first `start` of a new binary has resolved can still lack the digest. Errors in that window aren't tied to a source map.

## Traces

With tracing on for the app (Stability settings), the core keeps one trace per screen you pass to `Monitor.addScreen`, and sends spans for the share of traces the console sets (ADR-0045). Report taps with `Monitor.addTap("Pay")`, and make HTTP calls with `Monitor.fetch` (same arguments as `fetch`) or report them with `Monitor.recordHttp(method, url, { status, startMs, durationMs })`. The URL's query and fragment are never sent.

## More calls

```ts
Monitor.captureMessage("Checkout took the slow path", "warning");   // an issue without an exception
Monitor.setExtra("cartSize", 3);                                     // sent with later errors, up to 20 keys
Monitor.addAttachment("cart.json", base64, "application/json");     // up to 256 KiB, 3 per error
Monitor.increment("checkout.started", 1, { plan: "pro" });          // also distribution(...) and gauge(...)
Monitor.captureFeedback("The pay button did nothing", { email, errorId: Monitor.lastErrorId() });
```

Metrics (ADR-0053) take a unit (`none`, `ms`, `s`, `byte`, `kb`, `mb`, `percent`, `count`) and up to 10 tags, at most 120 a minute per device. Feedback (ADR-0057) sends a name and email only if you pass what the user typed.

## Not yet

- Masking or unmasking a single view: React Native has no per-view `mask` or `unmask` (screenshots, frames and replay mask text, inputs and images by default).
- Custom spans: the trace format has them, the API doesn't.

Stack traces are read with the bundle's source map (`docs/sdk/symbols.md`). Screenshots and frames are covered below; session replay is turned on with a sample rate in the console (ADR-0056).

## Tests

```sh
npm test
```

runs the JavaScript API against a fake native module with Node's test runner. The native sides are the Kotlin and Swift cores, tested in their own directories (`make sdk-monitor-test`).

## Screenshots

With screenshots allowed in the embedded file (`patchpilot monitor embed --allow-screenshot`) and turned on in the console, call `Monitor.startCapture()` to send the masked screen with each error, and `Monitor.stopCapture()` to stop. Nothing is captured before consent is granted. Text, inputs and images are masked on the device; secure fields, web views and video always. Show your users that the screen may be captured.

With frames turned on in the console (and `--allow-video` in the embedded file), the same call also keeps up to one masked frame a second from the last 30 seconds, in memory, and sends them with the next error.

## Android crashes and ANRs

On Android 11 and later the module also reports what killed the app last time: an ANR, a native crash (Android 12 and later, with the OS tombstone) or a Java crash nothing else caught. A fatal JavaScript error the module already reported isn't reported twice. They arrive at the next start, under the session that died. Nothing to call. Java and Kotlin frames from a minified build need the R8 mapping, and native frames the line table of the library (`patchpilot symbols upload --r8` and `--native`, `docs/sdk/symbols.md`).
