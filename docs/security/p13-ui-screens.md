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

## Open

- External review of the grammar and the renderers before any customer app renders screens.
- Server-side parsing of `ui/` resources at revision draft (ADR-0035, options not taken).
