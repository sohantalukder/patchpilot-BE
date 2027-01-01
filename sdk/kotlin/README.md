# PatchPilot data SDK for Kotlin and Kotlin Multiplatform

`io.github.sohantalukder:patchpilot-data` delivers signed remote config, feature flags and resource files to an Android, JVM or iOS app (data protocol v1, `docs/spec/data-protocol-v1.md`, ADR-0027). It runs no downloaded code. Your content keys sign every data revision and your deployment keys sign every rollout step, and the SDK checks both against your app's root before it uses a single value.

Targets: Android library (minSdk 24), JVM, `iosArm64`, `iosSimulatorArm64`. Built with Gradle 9.4.1, Kotlin 2.3.21, Android Gradle Plugin 9.2.1 and kotlinx-coroutines 1.11.0.

The protocol has not had its independent security review yet (ADR-0005). Don't ship it to production users before that review.

## Install

The library isn't published to a public repository. Use one of these:

- Local Maven: run `./gradlew publishToMavenLocal` in `sdk/kotlin`, add `mavenLocal()` to your repositories, then depend on `io.github.sohantalukder:patchpilot-data:0.1.0`.
- Composite build: add `includeBuild("path/to/patchpilot-BE/sdk/kotlin")` to your `settings.gradle.kts` and depend on the same coordinates. Gradle substitutes the local project.

## Embedded file

Ship `PatchPilotData.embedded.json` with the app: in `src/main/assets/` on Android, or in the main bundle on iOS. The Swift SDK reads the same file.

```json
{
  "format": 1,
  "deliveryUrl": "https://delivery.example.com",
  "organizationId": "<uuid>",
  "appId": "<uuid>",
  "platform": "android",
  "channel": "production",
  "schema": { "name": "main", "major": 2 },
  "defaults": {
    "home.title": { "type": "string", "value": "Welcome" },
    "maxItems": { "type": "int", "value": 20 }
  },
  "root": { "payloadType": "application/vnd.patchpilot.root.v1+json", "payload": "...", "signatures": [] }
}
```

`defaults` follows the rules of a data manifest's `config` (types `bool`, `int`, `double`, `string`, `json`, with the same limits). `root` is your app's current root envelope; the store build vouches for it. `patchpilot data embed` writes this file. A new store build with a changed file keeps the installation ID and every data target's generation, so it never accepts a step older than one an earlier build took. It keeps the active revision only if the target (app, platform, channel, schema name and major) is unchanged, and keeps the stored roots that still verify from the new embedded root.

`deliveryUrl` must be `https`. Plain `http` is allowed only for loopback (`127.0.0.1`, `localhost`, `[::1]`) so you can test against a local server.

An iOS build may also carry `"appStoreId": "1234567890"`, the app's numeric App Store ID (`patchpilot data embed --app-store-id`). The store module opens that page. The ID comes from the build, never from the server, so a forged answer can't send users to another app.

## Store update prompts

`io.github.sohantalukder:patchpilot-store:0.1.0` (also in `sdk/kotlin`, same local Maven step) tells the app when a newer store build is out. It asks delivery-api's `POST /v1/store/check`, which compares the running version name with the newest production release PatchPilot knows. It is a separate artifact, so `patchpilot-data` never pulls in Play libraries.

```kotlin
// Android: Play In-App Updates (com.google.android.play:app-update:2.1.0).
val store = StoreUpdates(context, data)
val update = store.check()   // StoreUpdate(latestVersion, priority, stalenessDays), or null
if (update != null && update.priority!! >= 3) {
    store.startFlexible(launcher)   // or startImmediate(launcher); overloads take an Activity instead
}
store.installState.collect { if (it.installStatus() == InstallStatus.DOWNLOADED) store.completeUpdate() }

// iOS (KMP): the App Store page named by appStoreId.
val store = StoreUpdates(data)
if (store.check() != null) store.openStore(from = viewController)
```

On Android, `check()` returns an update only when PatchPilot knows a newer release and Play also offers one to this device. A staged rollout may not have reached it yet. Priority and staleness come from Play. `openStore(activity)` opens the Play listing. Nothing here blocks the app or forces an update: the app decides whether and when to ask (App Store guideline 3.2.2). The Play flows only run end to end for an app installed from Play, for example through internal app sharing.

## Use

```kotlin
// Android
val data = PatchPilotData.create(context)
// iOS (from Kotlin)
val data = PatchPilotData.create()
// JVM, or anywhere you pick the files yourself
val data = PatchPilotData(embeddedBytes, "/private/dir/patchpilot-data", appVersion = "2.5.0")

data.string("home.title", "Welcome")
data.int("maxItems", 20)            // Long
data.bool("checkout.enabled", false)
data.double("ratio", 0.5)
data.json("theme")                  // JSON text, or null
data.config<String>("home.title")   // typed, null when absent or another type

data.flag("checkout.v2", mapOf("tier" to "gold"))  // FlagResult(variant, value), or null
data.resource("img/logo.png")       // local file path, or null

scope.launch {
    data.refresh()                  // RefreshResult(status, revisionId, error); never throws. status: data_available, withdrawn, no_update, temporarily_unavailable or error
}
data.changes.collect { snapshot -> /* a new revision arrived or was withdrawn */ }
```

Create one instance per app and keep it. `refresh()` is a suspend function that does its network and file work off the main thread. When to call it is your choice (at start, on resume, on a timer).

Where values come from: the active signed revision first, then the embedded defaults, then the default you pass in. A signed value of a different type than the getter asks for is skipped, never cast. Flags exist only in signed revisions; with none active, `flag()` returns null and your code picks its own default. Flag attributes stay on the device; the check request never carries them.

## Signed UI screens

A resource at `ui/<id>.json` in a revision is a screen (ADR-0035, `docs/spec/ui-v1.md`). `screen(id)` returns it checked and resolved, or null; `screenFailure(id)` says why it is null (`missing`, or a failure class such as `binding`). Draw it with the separate artifact `io.github.sohantalukder:patchpilot-ui` (Compose Multiplatform 1.11.1; Android, JVM and iOS):

```kotlin
val snapshot by data.changes.collectAsState()
val promo = remember(snapshot.revisionId) { data.screen("promo") }
PatchPilotScreen(promo, onAction = { action ->
    when (action) {
        is ScreenAction.Navigate -> router.open(action.route)
        is ScreenAction.OpenUrl -> openInBrowser(action.url)
        is ScreenAction.Call -> handlers[action.name]?.invoke(action.args)
    }
}, custom = mapOf("loyaltyBadge" to { node, _ -> LoyaltyBadge(node.args) })) {
    BuiltInPromo()
}
```

The fallback draws when there is no screen, it failed a check, or it names a custom component you didn't register. The screen uses your `MaterialTheme` and doesn't scroll: put it in your own scrolling layout. Treat `Call` args as untrusted input.

## Sessions

```kotlin
lifecycleScope.launch { data.reportSession() }
```

Call `reportSession()` once per launch to show the app in the dashboard's Insights: installations, weekly and monthly active, best time to release, OS version, SDK version, channel, country and app version (ADR-0039). It sends one `session_start` event with the embedded IDs, the installation ID, the OS's major.minor version, this SDK's version and the app's version, and returns whether delivery-api took it. One attempt; a failed report is dropped. Nothing is sent unless you call it, so cover it in your privacy policy and store privacy labels first (the server keeps the report's country unless the app's Country setting is off, never the address). Update funnels and Native build are for React Native code updates and stay empty.

## What a refresh does

1. POST `/v1/data/check` with the organization, app, platform, channel, schema, installation ID, the data target's generation and the trusted root version.
2. Verify any newer roots in order, then the data deployment step: deployment-key threshold, the root's channel scope, the validity window, the target (app, platform, schema name and major, channel), a generation above the stored one, and the SHA-256 of the data manifest it names.
3. Verify the data manifest: content-key threshold, strict parsing and limits, target.
4. Check the installation's rollout bucket against the step's percentage.
5. Download each resource into a temp folder, refusing more bytes than the signed size and checking SHA-256, then move the folder into place.
6. Write the new state (active revision and generation) in one atomic rename. That write is the switch.

A withdrawal step goes through the same checks, then drops the named revision and the app is back on the embedded defaults. Any failure leaves the current values as they were: a network error, a bad signature, a replayed generation, an interrupted download. On start the SDK re-checks the active revision's files, and falls back to the embedded defaults if any of them changed.

State lives in `filesDir/patchpilot-data/<appId>` on Android and in `Application Support/patchpilot-data/<appId>` on iOS, which is excluded from backup.

## Limits

- Data is signed, not secret. Anyone who knows your organization and app IDs can read it, so never put secrets in config.
- Each resource is held in memory while it downloads (at most 10 MiB, the protocol's per-file limit). On iOS, NSURLSession buffers a whole response before the size check.
- SVG resources are files. Hand them to an image decoder, never to a web view.
- One instance per directory. Two processes sharing a directory aren't coordinated.
- An app version outside `MAJOR[.MINOR[.PATCH]]` (a prerelease tag, a fourth part) never matches `appVersion` flag conditions.
- The strict JSON reader, codec and root checks started as a copy of the React Native SDK's Kotlin core. The two copies should merge later.

## Tests

```sh
./gradlew jvmTest                  # every data vector, flag case, update root and bucket vector, engine scenarios
./gradlew iosSimulatorArm64Test    # the same tests on a booted iOS simulator
./gradlew testAndroidHostTest      # patchpilot-store against Play's FakeAppUpdateManager on the JVM
./gradlew assemble                 # Android AAR, JVM jar, iOS klibs
```

Set `ANDROID_HOME` (or `sdk.dir` in `local.properties`) to your Android SDK. The tests read `docs/spec/vectors/` from this repository. The iOS tests use the booted `iPhone 18 Pro` simulator; pass `-PiosSimulator=<name or UDID>` for another one.
