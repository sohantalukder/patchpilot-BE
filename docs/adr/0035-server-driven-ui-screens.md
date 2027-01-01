# ADR-0035: Signed UI screens as data resources (Track B, slice B0)

Status: Proposed 2026-12-28, for founder and security review. Amends ADR-0029 point 9, which left server-driven UI out of P10.
Date: 2026-12-28

## Context

The founder wants updates that change what Flutter, native Android, native iOS and Kotlin Multiplatform apps do (`docs/plans/code-updates-flutter-and-native.md`). Google Play bans downloading executable code such as dex or `.so` files, and Apple bans downloading native code, so compiled Kotlin or Swift updates are not possible on public stores. A screen described as data and drawn by components already in the store build is allowed by both.

The data protocol (ADR-0027) has no extension point: payload types are fixed in `internal/signing`, the CLI, delivery, the test vector kinds and database checks. Its signed resources, though, already carry JSON files of up to 10 MiB, bound by SHA-256 to a signed manifest and rolled out, paused and withdrawn by data deployments.

## Decision

1. **Screens are resources.** A screen is the resource `ui/<id>.json` (`application/json`) of an ordinary data revision. There is no new payload type, migration, delivery field or vector kind. Signing, the two keys, approvals, rollout, generations and withdrawal work unchanged.
2. **A strict grammar, `ui-v1`** (`docs/spec/ui-v1.md`): a tree of catalog components with typed props, text bindings to the revision's string config, and three kinds of action that the app handles (`navigate`, `openUrl`, `call`). No scripting, no expressions, no raw colors or fonts, no web views.
3. **Catalog versions.** Catalog 1 has eleven types. A store build declares the newest catalog it renders; a screen that needs a newer one is refused. Adding types means a new catalog version, so old builds keep refusing what they can't draw.
4. **Refusal falls back.** Any failure (verification, digest, parse, resolve, an unregistered custom component) means the app shows its built-in screen. Every remote screen needs a built-in one.
5. **One reference, shared vectors.** `internal/signing/ui.go` is the reference parser. `docs/spec/vectors/ui-v1.json` (51 vectors, no keys, so regenerating is stable) lists the first failure class for each document. The Kotlin and Swift SDKs must pass them before they render screens; the Flutter and React Native hosts get documents only from those SDKs and do no parsing of their own (as ADR-0029 point 3).
6. **The CLI checks before upload.** `patchpilot ui validate` checks screens offline, and `patchpilot data resource add` refuses a `.json` file in a `ui/` folder that does not parse or whose id does not match its file name. The server does not parse screens: it never sees a resource's path when the file is uploaded, devices check every screen anyway, and the CLI check gives the author the early error.
7. **Renderers** (later slices): Jetpack Compose and Compose Multiplatform in a new `sdk/kotlin/ui` module, so the data SDK stays free of Compose; SwiftUI in a new `PatchPilotUI` target of `sdk/swift`; a Dart widget fed by the native SDKs for Flutter. The plan's earlier mention of `rfw` is dropped: its format differs from `ui-v1`, so it would add a conversion and a dependency without saving work.

## Options not taken

- **A new payload type** (`ui.v1`). Cleaner on paper, but it touches every layer listed in the context, for the same signatures and rollout the resource route already gives.
- **Screens as `json` config values.** Config values stop at 64 KiB and depth 32, too small for real screens, and screens would mix with the schema's typed keys.
- **Server-side parsing at revision draft.** Possible later, by reading the uploaded artifact when a revision names it under `ui/`. Left out of B0 because devices must check anyway and the CLI already does.
- **Scripting (JavaScriptCore, QuickJS).** It would fall under the stores' interpreted-code rules and need its own policy review. Out of `ui-v1`.

## Consequences

- A screen can show only what the store build's catalog and registered custom components can draw. New kinds of UI still need a store release.
- Screens are tamper-proof, not secret, like all data.
- The renderers are new code that draws input from the network; `docs/security/p13-ui-screens.md` holds the threat model. Rendering stays off for customer apps until the external review ADR-0005 requires covers it.

## Amendment, 2027-01-01: slices B1 to B3

Built in the P13 run the founder asked for on 2027-01-01 ("start p13 full"). Founder and external security sign-off on this ADR are still open.

1. **SDK parsers.** `Screens.parse` and `Screens.resolve` in the Kotlin data SDK (common code, so Android, JVM and KMP's iOS targets) and `Screens.parse`/`Screens.resolve` in the Swift data SDK mirror `internal/signing/ui.go` check for check. Both pass all 59 vectors; eight were added to pin what the first ports found: a member set to null counts as absent (Go's decoder does the same), integers written with an exponent are refused, and a malformed node anywhere in the tree is a `parse` failure before any component check, because Go decodes the whole document first. JSON nested deeper than 64 is a `limit` failure in the SDKs.
2. **SDK calls.** `screen(id)` returns the screen `ui/<id>.json` of the active revision, parsed for the SDK's newest catalog (1) and resolved, or null; `screenFailure(id)` returns why (`missing` or a failure class). The model types are `SignedScreen`, `ScreenNode`, `ScreenAction`, `ScreenText` and, in Swift, `ScreenArg`; Swift can't use `UIScreen` or `UIAction`, which UIKit owns, so both SDKs use the same names.
3. **Resolved form.** `toJson()` (Kotlin) and `json()` (Swift) write a resolved screen for hosts that draw it elsewhere: ui-v1's shape with every prop filled in, texts as plain strings, an image's `file`, `openUrl` as the checked URL and args in key order. Go's `Screen.ResolvedJSON` writes the same form. `docs/spec/vectors/ui-v1-resolved.json` holds the first vector resolved, and the Go, Kotlin and Swift tests each require byte equality with it.
4. **Renderers.** `sdk/kotlin/ui` is the new artifact `patchpilot-ui`: `PatchPilotScreen` in Compose Multiplatform 1.11.1 for Android, the JVM and iOS. 1.12 would make every app compile against Android SDK 37, and 1.13 needs Kotlin 2.4 on iOS. `PatchPilotUI` in `sdk/swift` draws with SwiftUI. Flutter's `patchpilot_data` gets `PatchPilotData.screen()` through a new Pigeon call that returns the native SDK's resolved JSON, and a `PatchPilotScreen` widget with Material widgets; Dart still parses nothing a device hasn't checked. Each renderer draws with the app's theme, hands every tap to the app's `onAction`, and draws the app's fallback when there is no screen or the screen names a custom component the app didn't register. None of them scrolls: an app places a screen inside its own scroll view, whole or as a section. React Native gets no renderer in this slice.
5. **Server check at draft (replaces "options not taken: server-side parsing").** When the worker verifies a JSON resource with a top-level `ui` member of at most 256 KiB, it keeps a copy in `data_screen_docs` (migration 00076, tenant and purge policies, deleted with the artifact). When a revision is drafted, customer-api checks each `ui/<id>.json` resource against that copy the way a device does (parse for `signing.ScreenCatalog`, the id matching the file name, resolve against the revision's config and resources) and refuses the draft with the failure class. This closes the gap where a revision drafted in the console, or from a file added with a raw API call, skipped the CLI's check. No credential changes: customer-api still can't read verified objects, and the worker still can't read them either.
6. **Console preview.** `GetRevision` returns each screen's resolved form (images as their resource paths) or its failure. The Revisions tab draws a preview in the console's own styles with images as labelled frames, lists what each tap does, and names the custom components the app must register.

### Consequences of the amendment

- A JSON resource that looks like a screen is stored twice: as the verified object and, up to 256 KiB, in the database.
- Screens uploaded before migration 00076 have no kept copy, so a draft that puts one under `ui/` is refused until the file is uploaded again.
- Rendering is still off for customer apps until the external review in ADR-0005 covers the parsers and renderers; none of the new artifacts is published (go-live checklist F14).
