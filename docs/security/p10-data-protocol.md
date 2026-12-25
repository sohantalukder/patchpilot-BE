# P10 security and test note: signed data protocol

Scope: the data manifest and data deployment payloads, their Go verifier (`internal/signing`), flag evaluation (`internal/flags`) and the test vectors. Design: ADR-0027. Formats: `docs/spec/data-protocol-v1.md`. Storage, API, console and SDKs come in later P10 slices and get their own notes. The protocol is not independently reviewed yet (ADR-0005); no device may act on data until it is.

## Threats and controls

| Threat | Control | Evidence |
|---|---|---|
| Server or storage compromise changes config, flags or resources | A threshold of the customer's content keys signs the exact manifest bytes; PatchPilot holds no key; every resource's length and SHA-256 is in the signed manifest | Vectors "data one payload byte altered", "signature bit flipped", "downloaded resource with one byte altered" and "with an extra byte" |
| A key signs outside its role | Manifests need content keys, steps need deployment keys, and the payload type is checked before any signature | Vectors "data signed by the deployment key", "by the root key", "datadeploy signed by the content key", "with content payload type", "update content manifest presented as data", "update deployment presented as datadeploy" |
| Cross-tenant data | Signatures checked against the app's own root; the manifest and step `appId` must equal the root's | Vectors "another tenant's content key", "verified against another tenant's root", "data for another app", "datadeploy for another app" |
| Data for another build or channel | Target (app, platform, schema name, schema major, channel) checked against the device's own | Vectors "data for another schema major / schema name / platform", "datadeploy for another schema major / schema name / channel / platform" |
| Replay of an old step or an old revision | Data targets carry their own generation counter; the device accepts only a generation above its stored one and stores it atomically | Vectors "datadeploy replayed at the stored generation", "older than the stored generation" |
| A step that names other data | `contentDigest` must equal the SHA-256 of the manifest payload the device got | Vectors "datadeploy naming other data", "given an update manifest" |
| Deployment key used for an undelegated channel | The root's `deployment.channels` must name the step's channel | Vector "datadeploy on a channel the root does not delegate" |
| Old or not-yet-valid step, expired root | Validity window with 5 minutes of skew; root expiry checked first | Vectors "datadeploy expired", "not yet valid", "within clock skew", "after the root expired", "data after the root expired" |
| Executable code delivered as data | Content type allowlist; executable extensions refused in any case; no JavaScript or native type allowed | Vectors ".js", ".DEX as an image", ".wasm", "text/html", "application/javascript" |
| Path tricks in resource names | Update artifact path rules: no traversal, no absolute paths, NFC, unique ignoring case | Vectors "path traversal", "absolute path", "paths equal ignoring case" |
| Parser confusion between implementations | Strict JSON: duplicate keys (also inside `json` values), unknown fields, trailing data, `null` for required fields, integers outside int64, doubles that overflow, non-integer ints all fail; optional fields are absent or valid | 48 parse-layer data vectors and 6 datadeploy parse vectors |
| Resource exhaustion on the device | 1 MiB manifest envelope, 16 KiB step envelope, 500 keys, 200 flags, 20 rules, 10 conditions, 20 variants, 4 KiB strings, 64 KiB and depth 32 for `json`, 10 MiB per resource, 50 MiB per revision | Vectors "21 rules", "11 conditions", "string over 4096 bytes", "json value over 64 KiB", "nested 33 deep", "resource over 10 MiB", "over 50 MiB in total", "five signatures"; `TestTypedValueLimits` |
| Flags give different answers on different platforms | One written evaluation order; splits reuse the cross-language rollout bucket; vectors pin the result at bucket edges and semver bounds | 34 flag cases (first match, all conditions, missing attribute, semver edges, short versions such as `1.2` = `1.2.0` and `7` < `7.0.1`, four-part and prerelease versions, split edges 0/2499/2500/9998/9999 and 4999/5000); `TestEvaluateRules`, `TestEvaluateSplitEdges` |
| Targeting attributes leak | Flags evaluate on the device; attributes are never part of a request in this protocol | Design (ADR-0027 §5); the slice 2 check request must not carry attributes |

## Known limits

- SVG is allowed. SDKs must hand it to the app as a file, never render it in a web view as HTML. The SDK slices must test this.
- Magic-byte checks of resource files happen in the worker (slice 2). A device trusts the signed type and digest, not the file's contents.
- An app version outside `MAJOR[.MINOR[.PATCH]]` (a prerelease tag, a fourth part) never matches `appVersion` conditions, so such builds can't be targeted by version.
- Data is integrity-protected, not secret. Anyone with an app's org and app IDs can read its config once slice 2 serves it.
- The vector file is regenerated with new random test keys each time, so a regeneration rewrites the whole file. Only regenerate on purpose.
- Only Go runs the vectors in this slice. Kotlin and Swift come in slices 4 and 5.
