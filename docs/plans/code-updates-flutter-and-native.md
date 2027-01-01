# Plan: code and UI updates for Flutter, native Android, native iOS and Kotlin Multiplatform

Status: approved 2026-12-28. Track B slice B0 is done (ADR-0035, `docs/spec/ui-v1.md`). Track A is prepared as a spike brief (`flutter-code-push-spike.md`); who does the engine work is decided after Track B.

## Goal

Today only bare React Native apps get code updates (ADR-0030). Flutter, Kotlin, Swift and KMP apps get signed data only: config, flags and resources (ADR-0027 to ADR-0029). The founder wants those apps to receive updates that change what the app does, not only its data.

## What the stores allow

Both stores restrict downloaded code, and the rules decide what is buildable.

- **Google Play** (Device and Network Abuse policy): an app may not download executable code such as dex, JAR or `.so` files from outside Google Play, or update itself outside Play's update mechanism. Code that runs in a virtual machine or an interpreter with only indirect access to Android APIs is excepted.
- **Apple** (App Review Guideline 2.5.2 and the Developer Program License Agreement, section 3.3.1(B) in current secondary readings): downloaded code must be interpreted, and it must not change the app's primary purpose, create a store for other code, or bypass signing, the sandbox or other OS security. Native frameworks, dylibs and Mach-O code can't be downloaded.

So a downloaded update has to run in an interpreter on both stores, and it can fix or change features but not turn the app into something else. Hermes bytecode for React Native already works this way. The current wording of Apple's agreement still has to be read from the live document and checked by counsel before any track ships (see "Before any release" below).

Consequences per platform:

| Platform | Code updates possible? | Route |
|---|---|---|
| Flutter | Yes, with a modified Flutter engine that interprets changed Dart code | Track A |
| Native Android (Kotlin) | Not as compiled Kotlin: dex and `.so` downloads are banned | Track B (UI updates) |
| Native iOS (Swift) | Not as compiled Swift: native code downloads are banned | Track B (UI updates) |
| Kotlin Multiplatform | Same as native | Track B (UI updates) |

## Recommendation

Run both tracks. Start Track B now, because it is policy-safe, reuses the signed data protocol and reaches all four platforms in weeks. Start Track A with a time-boxed spike, and decide whether to build it after the spike. A Flutter engine fork is a permanent maintenance commitment, not a one-off project.

## Track A: Dart code updates for Flutter

### How it works

Shorebird ships Flutter code push this way: a fork of the Dart SDK and Flutter engine runs changed functions in an interpreter, and every unchanged function keeps running as compiled code from the store build. PatchPilot would build its own version of the same idea:

1. **Pinned Flutter line.** Like ADR-0008 for React Native, support one Flutter stable version at a time, physically tested, then add versions one by one.
2. **Release build.** `patchpilot flutter release` builds the store binary with PatchPilot's engine and records the base: the AOT snapshot hash, engine revision, Dart SDK version and the plugin list with versions.
3. **Patch build.** `patchpilot flutter patch` compiles the changed app, compares it with the recorded base, and produces a patch of interpreter bytecode for the changed functions only. The patch can't add or change plugins, native code, permissions or assets that need a new store build; the CLI refuses such changes the way it refuses native changes for React Native.
4. **Interpreter on both platforms.** Android runs patches through the interpreter too, even though it could load native code technically. That keeps one design, and it keeps Android inside Play's interpreter exception.
5. **Delivery and trust stay as they are.** The patch is a new content format, signed with the content key; rollout steps are signed with the deployment key. The two-key model, approvals, channels, generations and rollout bucketing (ADR-0005, ADR-0014, ADR-0015) don't change.

### Work by area

- **Engine and Dart VM (new, the large part).** Fork the Flutter engine and Dart SDK at the pinned version. Add the patch loader and interpreter, and keep the fork rebased on every Flutter stable release. This needs C++ and Dart VM experience the team doesn't have today.
- **Server.**
  - `apps.framework = flutter` may register runtimes and releases and draft updates. ADR-0030 point 4 is narrowed to refuse only `native` and `kotlin_multiplatform`.
  - Content format allowlist gains `flutter-dart-patch-v1` (ADR-0014 point 4).
  - Runtime fingerprint schema 2 for Flutter (ADR-0012): engine revision, Dart SDK, base snapshot hash, plugins, build flavour. The server recomputes it as it does for React Native.
- **Device.** Verification stays in the existing Kotlin and Swift code. It runs before the engine loads anything and follows ADR-0016: check roots, both signatures, target, generation and file hashes, then start the candidate. An update that hasn't been marked healthy after two starts is quarantined, and the app goes back to the last good patch or the store build. The engine only receives a path the native layer has already verified, as React Native does today.
- **CLI.** The `patchpilot flutter release`, `patchpilot flutter patch` and `patchpilot flutter embed` commands, plus symbol upload so crash reports from patched code can be read.
- **Console and site.** Updates, Releases and Runtimes appear for Flutter apps. The site's platform table marks Flutter code updates only after A3 ships.

### Phases

| Phase | Work | Exit criteria | Rough size |
|---|---|---|---|
| A0 spike | Pin a Flutter version and fork the engine. Patch one changed function on a physical iPhone and a physical Android phone through an interpreter. | Patch runs on both devices; startup, size and frame-time costs measured; fork rebase effort for one Flutter release measured | 6 to 10 weeks |
| A1 toolchain | Release and patch commands, patch format, server format and fingerprint, ADR | A real fix shipped to the sample Flutter app end to end on test keys | 3 to 5 months |
| A2 beta | Founder devices, external security review (ADR-0005 rule), store-policy review | Review findings closed; one App Store and one Play submission accepted with the engine | 1 to 2 months |
| A3 release | Docs, console pages, support for the next Flutter stable | Two consecutive Flutter stables supported | ongoing |

Sizes assume one or two engineers with engine experience. They are guesses until A0 measures the real costs.

### Risks

- **Maintenance.** Every Flutter stable release needs a rebase and a new physical-device test run. If the team falls behind, customers can't upgrade Flutter.
- **Speed.** Interpreted Dart is slower than compiled Dart. Hot paths changed by a patch run slower until the next store build.
- **Store review.** Apple decides case by case, and an engine change can draw closer review.
- **Licensing.** Flutter and Dart are BSD licensed, so forking them is allowed. Shorebird's own code may only be used under its license terms, and IMPLEMENTATION_PLAN rules out unlicensed source.
- **Attack surface.** An interpreter is new code that parses downloaded input. It runs only on verified bytes, but it still needs fuzzing and the external review.

## Track B: UI updates for native Android, native iOS, KMP and Flutter

### How it works

The app ships a fixed catalog of components in its store build. PatchPilot delivers signed screen documents that say which components to show, with what content and which actions. Nothing is executed: the document is data, so it fits both stores' rules, and its rollout uses the existing data deployments.

1. **Document.** A `ui-v1` screen (`docs/spec/ui-v1.md`) is the resource `ui/<id>.json` of an ordinary data revision, so it needs no new payload type: signing, deployments and withdrawal work as they are (ADR-0035). It holds a tree of catalog components, text, images (as signed resources), layout and bindings to string config values. Strict parsing and size limits apply.
2. **Catalog.** Catalog 1: text, image, button, column, row, stack, card, list, spacer, divider, and custom components the app registers by name. A screen that names an unknown component, or a newer catalog than the app renders, is refused and the app keeps its built-in screen.
3. **Actions.** Only `navigate` to a route, `openUrl` with an https URL from config, or `call` a named app handler with typed arguments. No scripting in `ui-v1`. Scripting on JavaScriptCore or QuickJS would fall under the interpreter rules and needs its own review, so it is left for later.
4. **Renderers.**
   - **Android and KMP:** Jetpack Compose, and Compose Multiplatform for KMP's iOS target, in a new `sdk/kotlin/ui` module.
   - **iOS:** SwiftUI in a new `PatchPilotUI` target of `sdk/swift`.
   - **Flutter:** a Dart widget fed with the document the native SDK verified and parsed. Dart still does no verification (ADR-0029 point 3). The `rfw` package was considered and dropped: its format differs from `ui-v1`, so it would add a conversion without saving work.
5. **Fallback.** Each remote screen has a built-in screen in the store build. A refused, expired or withdrawn document shows the built-in one.

### Phases

| Phase | Work | Exit criteria | Rough size |
|---|---|---|---|
| B0 design | ADR-0035, `ui-v1` spec, Go reference parser, 51 shared vectors, `patchpilot ui validate` | Done 2026-12-28; founder and security sign-off pending | done |
| B1 renderers | Kotlin and Swift parsers passing the vectors; Compose, SwiftUI and Dart renderers | Built 2027-01-01: the Kotlin, Swift and Flutter demos drew the same signed screen on the Android emulator and the iOS simulator; physical phones pending | 6 to 8 weeks |
| B2 tooling | CLI to validate and sign screens; console preview and deployments of `ui-v1` | Built 2027-01-01: drafts refuse a screen a device would refuse, and the Revisions tab previews each screen. Signing and rollout steps stay in the CLI, where the keys are (ADR-0005); the console approves and watches the rollout | 3 to 4 weeks |
| B3 release | Docs, the site's platform table gains a "UI updates" column | Docs and the column done 2027-01-01 (not React Native); shipping waits for the external review and publishing (F14) | 1 to 2 weeks |

Track B never says "code updates" on the site; it says "UI updates".

## Not planned on any platform

- Downloading dex, JAR, `.so`, Mach-O, frameworks or dylibs.
- Updates that add permissions, entitlements, native modules or plugins.
- Anything that changes an app's primary purpose, uses private APIs or claims to get around store review.

## Before any release

- Read the live Google Play policy and Apple agreement text, and get a written policy opinion for each track.
- Customers attest per app that their updates follow the store rules (IMPLEMENTATION_PLAN section 1 store policy gate).
- External security review of each track before any customer device activates an update, as ADR-0005 requires.

## Decisions for the founder

1. Approve Track B to start now, beginning with the B0 ADR.
2. Approve the A0 spike (6 to 10 weeks) and who does the engine work: hire or contract someone with Flutter engine and Dart VM experience, or train the current team.
3. After A0: build Track A, or stop at Track B for Flutter too.
4. Whether `ui-v1` should allow scripting later, which would need its own policy review.

## Sources

- Google Play, [Device and Network Abuse policy](https://support.google.com/googleplay/android-developer/answer/9888379?hl=en) and [policy summary](https://support.google.com/googleplay/android-developer/answer/16559646?hl=en).
- Apple, [App Review Guidelines](https://developer.apple.com/app-store/review/guidelines/) (2.5.2). The license agreement section was read through secondary sources only: [Capgo on Apple's interpreted-code rule](https://capgo.app/blog/apple-remote-code-execution-capgo-live-updates/), [Apple developer forum thread quoting the older 3.3.2 text](https://developer.apple.com/forums/thread/52161).
- Shorebird, [code push FAQ](https://docs.shorebird.dev/code-push/faq/) and [system architecture](https://docs.shorebird.dev/code-push/system-architecture/), for how a Flutter interpreter approach works and its limits (physical arm64 iOS only, interpreter slower than compiled code).
