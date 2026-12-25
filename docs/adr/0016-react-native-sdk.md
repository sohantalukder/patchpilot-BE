# ADR-0016: Bare React Native SDK and the first real update (P6)

Status: Proposed 2026-12-25, for the P6 gate review.
Date: 2026-12-25

## Context

P6 puts the protocol from ADR-0014 and ADR-0015 on devices: a bare React Native 0.89 app (ADR-0008) that checks, verifies, downloads, activates and, when an update misbehaves, falls back. ADR-0005's external review is still open. On 2026-12-25 the founder asked for all of P6 to be built and run on the founder's own test devices with local test keys before that review. No customer app may activate updates until the review is done.

## Decision

1. **Packages.** `sdk/react-native` is the npm package (`@sohantalukder/patchpilot-react-native`, unpublished): Kotlin (`android/`), Swift (`ios/`) and a TurboModule spec plus a thin TypeScript API (`src/`). `examples/bare-rn` is the sample app, created with the community CLI for React Native 0.89.1, New Architecture and Hermes only, no Expo.
2. **Native owns trust.** Verification, state, file staging, the active pointer, startup recovery and the choice of bundle all run in Kotlin and Swift, before the React instance exists. JavaScript can ask for a check, read the status and report health. It can't name a file, a URL or a key.
3. **The build embeds the trust anchor.** `patchpilot embed --platform <p> --variant <v> --channel <c> --delivery-url <url>` computes the runtime fingerprint (ADR-0012), registers the runtime idempotently (`POST /v1/apps/{appId}/runtimes`, scope `releases:write`), fetches the latest root and writes `patchpilot/<platform>/PatchPilot.embedded.json` at the project root: organization, app, platform, runtime ID and fingerprint, channel, delivery URL and the root envelope. The file sits outside `android/` and `ios/`, so writing it never changes the fingerprint. The Android app adds the folder to its assets; the iOS app copies the file into the bundle. At startup the SDK checks that the root is signed by a threshold of its own root keys and names the embedded app. Then the SDK trusts it, because the store-signed binary carries it.
4. **Hooks.** Android: the host passes `PatchPilot.bundleFile(context)` as `jsBundleFilePath` to `getDefaultReactHost` (null means the embedded bundle). iOS: the factory delegate's `bundleURL()` returns `PatchPilot.shared.bundleURL()` in release builds, or the embedded `main.jsbundle` when that returns nil. Both are the hooks found in ADR-0008. React Native isn't patched.
5. **State.** One JSON file per installation, written atomically (temp file, fsync, rename), under an exclusive file lock: installation ID (random, app-scoped), binary identity (runtime ID plus the digest of the embedded file), trusted root chain, highest accepted generation, the current update (last known good), a candidate with its launch attempts, and quarantined update IDs. On Android it lives in `filesDir/patchpilot`. On iOS it lives in Application Support, excluded from backup. A changed binary identity (store upgrade or new runtime) drops every downloaded update and resets the generation, because generations count per target and the runtime is part of the target. The installation ID survives.
6. **Startup and recovery.** Before the React instance is created, startup decides which bundle to launch:
   - With a candidate: if the candidate has already started twice without being confirmed healthy, it is quarantined and deleted. Otherwise its attempt count goes up, the state is persisted, and the candidate launches.
   - Otherwise: launch the current update if there is one, else the embedded bundle.
   - Before returning a path, startup checks the size and SHA-256 of every file of that update against its signed manifest. A mismatch quarantines the update.
   - `markHealthy()` from JavaScript (the app calls it once its first screen works) starts a 5-second stability window. If the process is still alive at the end, the candidate becomes current and older updates are deleted.
   - A swipe-away counts as a start, which is why the limit is two starts rather than one. Detection is imperfect and the docs say so.
7. **Check and download.** `check()` posts to `/v1/check`. A timeout, an error or any status other than `update_available` or `withdrawn` changes nothing. With an update offered, the SDK runs these steps in order:
   1. Verify each newer root in order and persist the chain.
   2. Verify the deployment against the device's target, stored generation and the content payload's SHA-256.
   3. Verify the content and its target.
   4. Recompute the rollout bucket.
   5. Skip quarantined updates.
   6. Check free space.
   7. Download each file over https into a temp folder, at most its signed size, and check its SHA-256.
   8. Rename the folder into place, then persist the candidate together with the new generation.

   A withdrawal that names the current update or the candidate removes it, so the next launch uses the embedded bundle. Plain http is allowed only to loopback hosts, as in the CLI, for local testing through `adb reverse` and the iOS simulator.
8. **Strict parsing.** Kotlin and Swift use their own small JSON readers: they reject duplicate keys, trailing data, unknown fields, non-integer numbers and anything outside the spec's limits. Both run every vector in `docs/spec/vectors/update-protocol-v1.json`, crypto and parse layers. Cryptography is the platform's own: `java.security` on Android, CryptoKit on iOS.
9. **Bundles.** `patchpilot bundle --platform <p>` runs React Native's own `bundle` command (production, minified) and then the `hermesc` from the project's `hermes-compiler` package (`-O -emit-binary`). It writes the Hermes bytecode and its assets laid out as React Native expects next to a file-loaded bundle (Android `drawable-*`/`raw`, iOS `assets/`). `update create` uploads them unchanged.

## Consequences

- The runtime is registered at build time, before the store build exists. `release register` later finds it again by fingerprint.
- Each store build carries one root. Rotating the root key needs a new store build, as `docs/ops/key-rotation.md` says.
- An app that never calls `markHealthy` will quarantine every update after two starts and stay on its embedded bundle. That is safe but useless, and the docs say so.
- Telemetry (plan §6.4 metrics) is P7. P6 keeps the last error and state in `getStatus()` for diagnosis.
- Physical iOS testing needs https that the phone trusts, because the delivery API runs on the Mac. Without it, iOS is proven on the simulator only, and the gate records that honestly.
