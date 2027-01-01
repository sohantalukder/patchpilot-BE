# Security note: signed UI screens (ADR-0035, slice B0)

Scope: the `ui-v1` grammar, its reference parser `internal/signing/ui.go`, the CLI checks, and the rules the SDK renderers must follow in slices B1 to B3. Written 2026-12-28. Not reviewed externally yet.

## What is trusted

A screen is shown only after its data revision passes every data-protocol check: root chain, a threshold of content-key signatures, deployment step signed with the deployment key, target, generation, and the resource's SHA-256 and size against the signed manifest. A screen therefore comes from the customer's own keys. The threats below are about mistakes in what the customer signed, bugs in the parsers and renderers, and what a valid screen is still allowed to do.

## Threats and controls

| Threat | Control |
|---|---|
| A parser bug in one SDK accepts what another refuses | One reference parser and 51 shared vectors that each SDK must pass; Go fuzzing of `ParseScreen` (`FuzzParseScreen`, 1.08 million inputs, no crash, 2026-12-28) |
| Resource exhaustion: huge, deep or wide trees | 256 KiB per document (checked before decoding), 2,000 components, depth 24, 200 children, 4,096-byte strings, 16 args |
| A screen that runs code or loads web content | No scripting, expressions or web views in the grammar; unknown components and props are refused, not ignored |
| Phishing through links | `openUrl` takes only a config key, and the value must be `https` with a host and no user info. The app receives the URL and opens it itself |
| Actions the app did not expect | Routes and call names are pattern-checked; the SDK passes actions to app handlers and never acts itself. Apps must treat `call` args as untrusted input |
| Path tricks in images | `src` must be a valid data-protocol artifact path (no `..`, no absolute paths, no backslashes), not under `ui/`, and a resource of the same revision with an `image/*` type. SVG is handed to the platform's image loader, never rendered as HTML |
| Spoofed system UI, such as a fake permission or login prompt | Screens draw inside the app's own layout with the app's theme only (no raw colors, fonts or full-screen overlays). The docs tell customers that store rules on deceptive UI apply to remote screens too |
| Catalog drift: an old build meets a new component | The `catalog` number is checked first; unknown types are refused; refusal shows the built-in screen |
| A store-policy breach through UI that changes the app's purpose | Customer attestation per app before production use (IMPLEMENTATION_PLAN section 1); the docs say screens must stay within the app's listed purpose |

## Rules for the renderers (B1 to B3)

- Parse with the platform SDK's strict JSON reader and the same checks and order as the spec; pass every vector.
- Resolve bindings and images against the same snapshot the screen came from, so a refresh can't mix revisions.
- Never follow a URL, route or call without the app's handler; never load a URL into a web view.
- Treat a render failure as a refusal: show the built-in screen and report it through the existing refresh failure classes.

## Checks run (2026-12-28)

- `go test ./internal/signing`: ok, including `TestScreenVectors` (51 vectors) and `TestScreenParsesWhatItReads`.
- `go test ./internal/signing -fuzz FuzzParseScreen -fuzztime 20s`: 1,083,209 inputs, no failure.
- `go test ./internal/cli`: ok, including `TestUIValidate` and `TestResourceAddRefusesABadScreenBeforeUploading`.
- `make lint`: ok.

## Slices B1 to B3 (2027-01-01)

| Risk | Control |
|---|---|
| The Kotlin or Swift parser drifts from Go's | 59 shared vectors in all three; eight new ones pin null members, exponent integers, decode-before-check order and deep nesting. One resolved-form fixture checked byte for byte in Go, Kotlin and Swift, and read by the Flutter and console tests |
| Stack exhaustion from deep JSON on a device | The SDK readers stop at depth 64 (a `limit` failure) before the 24-deep component check, so recursion stays shallow |
| Dart or the console trusting unchecked input | Flutter receives only the native SDK's resolved JSON after verification and checks; the console receives only what customer-api resolved with the reference parser |
| A renderer acting on a tap | All three renderers hand every action to the app's `onAction`; none opens a URL, routes or calls a handler itself |
| A screen naming a component the app lacks | Checked before drawing; the whole screen falls back to the built-in one |
| A broken screen reaching devices from the console | Drafts are refused when a device would refuse a `ui/` screen, using the worker's kept copy of the document |
| Widening storage access for the check | None: the worker keeps the document while it already holds the bytes during verification; customer-api reads only the database row, under RLS with tenant and purge policies |
| An image the platform can't decode (SVG on Android) | The renderer keeps the space and the alt text; nothing is handed to a web view |

Checks (2027-01-01): `go test ./internal/signing` (59 vectors, resolved form); Kotlin `ScreenTest` and `PatchPilotScreenTest` (JVM, headless Compose); Swift `ScreenTests` and `PatchPilotScreenTests`; Flutter `screen_test.dart`; integration `TestDataScreens`; the demo apps on the Android emulator and the iOS simulator (see PROGRESS).

## Open

- External review of the grammar, the three parsers and the three renderers before any customer app renders screens.
- The Kotlin and Swift parsers have no fuzzing of their own; only Go's parser is fuzzed.
- A physical-device run of the demo screens (founder, with the A4/A5 script's phones).
