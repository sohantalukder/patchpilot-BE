# PatchPilotData for Swift

PatchPilotData delivers remote config, feature flags and resource files to a native iOS app. Every revision is signed with your PatchPilot content key and every rollout step with your deployment key. The SDK checks both signatures, the target and the generation before it uses anything. It follows data protocol v1 (`docs/spec/data-protocol-v1.md`) and passes the shared test vectors.

It runs no downloaded code. Resources are JSON, plain text, PNG, JPEG, WebP or SVG files.

Status: unreleased, and the protocol has not had its independent security review yet (ADR-0005). Don't ship it in a production app.

## Requirements

- iOS 16 or later (macOS 13 or later, so the tests run on a Mac)
- Swift 5.9 tools or later; built and tested with Xcode 27 and Swift 6.4
- No dependencies. Signatures and hashes use CryptoKit.

## Install

The package isn't published, so add it from a local checkout.

In Xcode: File > Add Package Dependencies > Add Local, pick `sdk/swift`, and add the `PatchPilotData` library to your app target.

In a `Package.swift`:

```swift
dependencies: [.package(path: "../patchpilot-BE/sdk/swift")],
targets: [.target(name: "MyApp", dependencies: [.product(name: "PatchPilotData", package: "swift")])]
```

## The embedded file

Add `PatchPilotData.embedded.json` to your app target's resources. It tells the SDK where to ask, which app and data schema it is, which root to trust, and which values to use until signed data arrives:

```json
{
  "format": 1,
  "deliveryUrl": "https://delivery.example.com",
  "organizationId": "<organization uuid>",
  "appId": "<app uuid>",
  "platform": "ios",
  "channel": "production",
  "schema": { "name": "main", "major": 2 },
  "defaults": {
    "home.title": { "type": "string", "value": "Welcome" },
    "maxItems": { "type": "int", "value": 20 }
  },
  "root": { "payloadType": "application/vnd.patchpilot.root.v1+json", "payload": "...", "signatures": [ ... ] }
}
```

- `root` is your app's signed root envelope, the same one the React Native SDK embeds. The SDK refuses a file whose root isn't signed by its own root keys or names another app.
- `schema` picks the data this build understands. Only revisions with the same schema name and major reach it, so bump the major when a change would break older builds.
- `defaults` use the typed values of the protocol: `bool`, `int` (64-bit), `double`, `string` (up to 4 KiB) and `json` (up to 64 KiB, nested at most 32 deep). There can be up to 500 of them.
- `deliveryUrl` must be https. Plain http works only for `localhost`, `127.0.0.1` and `::1`, for testing on a simulator.
- `appStoreId` (optional) is the app's numeric App Store ID, which `PatchPilotStore` opens. `patchpilot data embed --app-store-id` writes it.

When the file changes in a store update, the SDK keeps the installation ID and the generation it stored for each data target, so an older signed step can't be replayed afterwards. It keeps the active revision if the app, platform, channel and schema are unchanged. Otherwise it drops that revision and uses the new defaults until a step for the new target arrives. Stored newer roots stay only as far as they still verify from the new embedded root.

## Use it

```swift
import PatchPilotData

// At launch
try PatchPilotData.shared.configure()
Task { await PatchPilotData.shared.refresh() }

// Anywhere
let title = PatchPilotData.shared.string("home.title") ?? "Welcome"
let max = PatchPilotData.shared.int("maxItems") ?? 20
let ratio = PatchPilotData.shared.double("ratio")
let enabled = PatchPilotData.shared.bool("enabled")
let theme = PatchPilotData.shared.json("theme").flatMap { try? JSONDecoder().decode(Theme.self, from: $0) }

// Feature flags are evaluated on the device; attributes never leave it.
let checkout = PatchPilotData.shared.flag("checkout.v2", context: FlagContext(attributes: ["tier": "gold"]))
if checkout?.variant == "new" { ... }

// Resource files of the active revision
if let url = PatchPilotData.shared.resource("strings/en.json") { ... }

// Changes: the active revision ID each time the values switch (nil means back to the defaults)
for await revision in PatchPilotData.shared.changes { reload() }
```

Getters return the value from the active signed revision. If the revision doesn't have the key, or has it with another type, they fall back to the embedded default, and then to nil. `flag` returns nil while no revision is active or when the revision has no such flag. `FlagContext.appVersion` defaults to the app's `CFBundleShortVersionString`; version conditions compare `MAJOR[.MINOR[.PATCH]]` as numbers, and any other version format never matches them.

`refresh()` returns a `RefreshResult` with a `status` (`data_available`, `withdrawn`, `no_update`, `temporarily_unavailable` or `error`), the active `revisionId`, and for errors the failure class (for example `signature`, `generation`, `digest`, `expired`, `target` or `network`). Calling it while another refresh is running waits for that one.

### SwiftUI

On iOS 17 and later, `PatchPilotDataModel` is an `@Observable` wrapper. Views that read through it redraw when new data arrives:

```swift
struct Home: View {
    @State private var data = PatchPilotDataModel()
    var body: some View {
        Text(data.string("home.title") ?? "Welcome")
            .task { await data.refresh() }
    }
}
```

## Signed UI screens

A resource at `ui/<id>.json` in a revision is a screen (ADR-0035, `docs/spec/ui-v1.md`). `screen(_:)` returns it checked and resolved, or nil; `screenFailure(_:)` says why it is nil (`missing`, or a failure class such as `binding`). Draw it with the `PatchPilotUI` library of this package (SwiftUI):

```swift
import PatchPilotUI

PatchPilotScreen(model.screen("promo"), custom: ["loyaltyBadge": { args, _, _ in AnyView(LoyaltyBadge(args)) }]) { action in
    switch action {
    case .navigate(let route): router.open(route)
    case .openURL(_, let url): openURL(URL(string: url)!)
    case .call(let name, let args): handlers[name]?(args)
    }
} fallback: {
    BuiltInPromo()
}
```

The fallback draws when there is no screen, it failed a check, or it names a custom component you didn't register. The screen uses your environment's fonts and tint and doesn't scroll: put it in your own `ScrollView`. Reading it through `PatchPilotDataModel.screen(_:)` redraws it when new data arrives. Treat `.call` args as untrusted input.

## Sessions

```swift
Task { await PatchPilotData.shared.reportSession() }   // appVersion defaults to CFBundleShortVersionString
```

Call `reportSession()` once per launch to show the app in the dashboard's Insights: installations, weekly and monthly active, best time to release, OS version, SDK version, channel, country and app version (ADR-0039). It sends one `session_start` event with the embedded IDs, the installation ID, the OS's major.minor version, this SDK's version and the app's version, and returns whether delivery-api took it. One attempt; a failed report is dropped. Nothing is sent unless you call it, so cover it in your privacy policy and store privacy labels first (the server keeps the report's country unless the app's Country setting is off, never the address). Update funnels and Native build are for React Native code updates and stay empty.

## What a refresh does

1. Posts the app, platform, channel, schema, installation ID, stored generation and root version to `POST /v1/data/check`. No flag attributes are sent.
2. Verifies any newer roots against the trusted one, then the signed data deployment step: deployment key threshold, channel delegated by the root, validity window, this device's target, a generation above the stored one, and the SHA-256 of the data manifest it names.
3. Verifies the data manifest with the content keys and checks its target and revision.
4. Checks that the installation is inside the step's rollout.
5. Downloads each resource over https, stops past its signed size and checks its SHA-256.
6. Moves the whole revision into place, then writes the new active revision and generation in one atomic file write.

A withdrawal step returns the app to its embedded defaults. Any failure, from a bad signature to a dropped connection, keeps the values the app already has.

State lives in Application Support under `PatchPilotData/<appId>/` and is excluded from backups.

## Store update prompts

The `PatchPilotStore` product in the same package tells the app when a newer App Store build is out. Apple has no API for the latest version, so it asks delivery-api's `POST /v1/store/check`, which compares `CFBundleShortVersionString` with the newest release PatchPilot knows.

```swift
import PatchPilotStore

let store = PatchPilotStore()            // uses PatchPilotData.shared; configure() it first
if let update = try await store.check() {
    // show your own banner for update.latestVersion, then:
    store.openStore(from: viewController)   // SKStoreProductViewController, falls back to the App Store app
}
```

`openStore(from:)` opens the page named by `appStoreId` in the embedded file, never one from the server, and returns false without it. Nothing here blocks the app or forces an update; when to ask is the app's call (App Store guideline 3.2.2).

## Limits

- Data is signed, not secret. Anyone who knows your organization and app IDs can read it, so never put secrets in config.
- A revision holds at most 500 config keys, 200 flags and 200 resources. A resource is at most 10 MiB, all resources together at most 50 MiB, and the data envelope at most 1 MiB.
- SVG resources come as files. Don't load them into a web view as HTML.
- Resource files are hashed when they are downloaded. At launch the SDK only checks that each file is there with its signed size.
- If a revision on disk is damaged, the SDK goes back to the defaults and keeps its stored generation, so the data returns with the next deployment step, not the current one.
- The SDK checks for data only when you call `refresh()`. It doesn't poll or run in the background.
- The URLSession client has not been run against the real `/v1/data/check` endpoint yet; the tests use a fake network.

## Tests

```sh
cd sdk/swift
swift test
xcodebuild -scheme PatchPilotData -destination 'platform=iOS Simulator,name=iPhone 18 Pro' test
```

The tests run all 95 data vectors and 34 flag cases from `docs/spec/vectors/data-protocol-v1.json`, the root and bucket vectors from `update-protocol-v1.json`, and engine scenarios with signed documents, a fake network and a temporary directory.

## PatchPilotMonitor

A separate library in this package, with no dependency on `PatchPilotData`: an app's logs, errors and sessions to PatchPilot's ingest API (ADR-0036, `docs/spec/monitor-v1.md`). It shares the engine rules and test vectors of the Kotlin `patchpilot-monitor` module. Free text is redacted before anything is written, and nothing is sent until consent is granted. Crashes and hangs come from MetricKit on iOS 14 and later and arrive at a later launch (ADR-0054); the library installs no signal or Mach exception handlers, so it sits next to other crash reporters. Upload each store build's dSYMs to read their frames (`patchpilot symbols upload --dsym`, `docs/sdk/symbols.md`).

Write the embedded file with `patchpilot monitor embed --platform ios --ingest-url https://ingest.example.com` and add `PatchPilotMonitor.embedded.json` to the app target's resources. Then, in `application(_:didFinishLaunchingWithOptions:)`:

```swift
import PatchPilotMonitor

#if DEBUG
PatchPilotMonitor.start(options: MonitorOptions(debugBuild: true))   // sends nothing unless sendDebug is also true
PatchPilotMonitor.start(options: MonitorOptions(accessibilityContext: true))   // also send accessibility settings with errors (off by default)
#else
PatchPilotMonitor.start()
#endif
PatchPilotMonitor.setConsent(.granted)
PatchPilotMonitor.log(.warning, "Cart was empty at checkout", attributes: ["cartId": id])
PatchPilotMonitor.captureError(error)
```

`PatchPilotMonitor.deleteData()` deletes the queue, timeline and session on the device at once, then asks the server to delete this installation's logs, sessions and kept errors (`POST /v1/monitor/delete`, with the installation token). It works whatever the consent or monitoring state. Until the server accepts, the request is retried at each start and nothing else is sent; once accepted, the device gets a new installation ID. Consent stays as it was.

Files live in Application Support, excluded from backup and protected until first unlock; before the device's first unlock the SDK waits. `swift test --filter PatchPilotMonitorTests` runs the vectors and the engine scenarios.


### More calls

```swift
PatchPilotMonitor.captureMessage("Checkout took the slow path", level: "warning")   // an issue without an exception
PatchPilotMonitor.setExtra("cartSize", 3)                                            // sent with later errors, up to 20 keys
PatchPilotMonitor.addAttachment(name: "cart.json", data: data, contentType: "application/json")   // up to 256 KiB, 3 per error
PatchPilotMonitor.increment("checkout.started", tags: ["plan": "pro"])              // also distribution(...) and gauge(...)
PatchPilotMonitor.captureFeedback("The pay button did nothing", email: email, errorId: PatchPilotMonitor.lastErrorId())
```

Metrics (ADR-0053) take a unit and up to 10 tags, at most 120 a minute per device. Feedback (ADR-0057) sends a name and email only if you pass what the user typed. Session replay is turned on with a sample rate in the console (ADR-0056); profiling isn't available on iOS.

### Traces

With tracing on for the app (Stability settings), the core keeps one trace per screen you pass to `PatchPilotMonitor.addScreen`, and sends spans for the share of traces the console sets (ADR-0045). Report taps with `PatchPilotMonitor.addTap("Pay")`. Make HTTP calls with `PatchPilotMonitor.data(for: request)` in place of `URLSession.shared.data(for:)`, or report them yourself with `recordHttp`. The URL's query and fragment are never sent.
