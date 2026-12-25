# ADR-0027: Signed data protocol (remote config, feature flags, resources)

Status: Proposed 2026-12-26, for the P10 gate review. Slice 1 of P10 builds the protocol, its Go verifier and test vectors; storage, API, console and SDKs follow in slices 2 to 5. Formats: `docs/spec/data-protocol-v1.md`.
Date: 2026-12-26

## Context

P10 brings data to every SDK: remote config values, feature flags and non-executable resource files. The native and KMP SDKs can't run downloaded code (ADR-0001), so data is all they deliver; the React Native SDK gets it next to its bundles. Data changes what an app does as much as code can (a flag can switch on an unfinished feature), so it needs the same guarantees as updates: the customer signs it, the server can't forge it, and a device can't be pushed an old revision again. The founder approved the P10 plan on 2026-12-26, including the decisions below.

## Decision

1. **Two new payload types, same envelope and root.** `application/vnd.patchpilot.data.v1+json` is the data manifest (one revision); `application/vnd.patchpilot.datadeploy.v1+json` is a data deployment step. Both use the DSSE envelope, P-256 keys, roots, strict parsing, times and IDs of update protocol v1. The v1 update payloads and the root format stay as they are, so no existing parser or stored document changes.
2. **Content keys sign data, deployment keys deploy it.** A manifest needs a threshold of the root's content keys, like an update's content. A step needs a threshold of the root's deployment keys, and the root's `deployment.channels` must name its channel. A data manifest signed by a deployment key fails with `threshold`, and a document of one type presented as another fails with `payload_type`, so a key for one role can't stand in for another.
3. **A data target is (app, platform, channel, schema name, schema major).** Data isn't tied to a runtime: one revision serves every store build that understands its schema major. Each data target has its own generation counter, separate from code targets, and steps carry the next generation as in ADR-0015 §1. The step names its manifest by the SHA-256 of the manifest payload (`contentDigest`).
4. **Typed config with hard limits.** Values are `bool`, `int` (int64), `double` (finite), `string` (4 KiB) or `json` (64 KiB, depth 32). A manifest has at most 500 config keys, 200 flags and 200 resources, and its envelope is at most 1 MiB.
5. **Flags evaluate on the device, deterministically.** Rules run in order and the first whose conditions all match wins; no match serves the default. Conditions cover platform, channel, app version (`gte`, `lt` over `MAJOR.MINOR.PATCH` integers) and custom string attributes (`eq`, `in`). A missing attribute or an app version outside the subset never matches. Splits reuse the rollout bucket with `"flag:" + key` in the channel's place and a per-flag seed, so Go, Kotlin and Swift compute the same bucket from one shared function. Attributes stay on the device.
6. **Resources are never executable.** Content types are an allowlist (JSON, plain text, PNG, JPEG, WebP, SVG). Paths follow the update artifact path rules, and executable extensions (`.js`, `.so`, `.dex`, `.wasm`, `.jar` and others) are refused whatever the declared type. At most 10 MiB per file and 50 MiB per revision. The worker checks magic bytes on upload (slice 2).
7. **Shared vectors.** `docs/spec/vectors/data-protocol-v1.json` has crypto, parse, target, generation, digest and scope cases, plus flag evaluation cases on bucket edges. Go passes all of them now; the Kotlin and Swift cores must pass all of them before an SDK ships (slices 4 and 5).

## Options not taken

- **Extending the v1 content manifest with data fields.** It would change a format devices already parse and tie data to a runtime.
- **A new root role for data keys.** It would change the root format and the key ceremony for every app. Content and deployment keys already express "who may publish" and "who may roll out".
- **Server-side flag evaluation.** It would send attributes to PatchPilot and make results depend on the network. Device evaluation keeps attributes local and works offline.
- **Full semver with prerelease ordering.** Store versions are plain `MAJOR.MINOR.PATCH` in practice, and prerelease ordering rules are where implementations disagree.

## Consequences

- Every data revision needs a CLI run with the content key, and every rollout step one with the deployment key, as for updates.
- An app whose store version is `1.2` (two parts) never matches `appVersion` conditions. The console must say so when such a version is reported (slice 3).
- Anyone who knows an app's org and app IDs can fetch its signed data, as with updates. Data is integrity-protected, not secret, and the docs must say not to put secrets in config.
- Billing for data checks is an open founder decision (P10 plan, slice 2).

## Tests (P10 gate)

`go test ./internal/signing/... ./internal/flags/...`: 95 data vectors and 26 flag cases in `TestDataVectors`, plus unit tests for typed values, manifest rules, semver and evaluation. The Kotlin and Swift runs of the same file are slice 4 and 5 gate items.
