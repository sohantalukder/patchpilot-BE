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
