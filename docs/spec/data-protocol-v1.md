# Data protocol v1

Status: Proposed in P10 slice 1 (ADR-0027). Go verifier in `internal/signing` (`data.go`, `dataflags.go`, `datavalue.go`, `datadeploy.go`), flag evaluation in `internal/flags`. Test vectors: `vectors/data-protocol-v1.json`. Not reviewed: ADR-0005's independent security review covers this protocol too, and anything here may change after it.

The data protocol delivers remote config, feature flags and resource files to a store build. It reuses the update protocol's envelope, keys, roots, roles, times, IDs and rollout bucket (`update-protocol-v1.md`); only the two payload types below are new. The root format does not change.

## Payload types

| payloadType | Signed by | Envelope limit |
|---|---|---|
| `application/vnd.patchpilot.data.v1+json` | a threshold of the current root's **content** keys | 1 MiB |
| `application/vnd.patchpilot.datadeploy.v1+json` | a threshold of the current root's **deployment** keys; the root's `deployment.channels` must name the channel | 16 KiB |

Signature rules, the PAE, the 1 to 4 signature limit and strict parsing (duplicate keys, unknown fields, trailing data, numbers that don't fit) are those of update protocol v1. A field this spec lists as an array or object is required and may not be `null`; it may be empty where its range starts at 0. An optional field (`split`, `variant`, `name`, `value`, `values`) is either absent (or `null`, which counts as absent) or holds a valid value: `"variant": ""` or `"values": []` counts as present and fails. In a `json` typed value, `null` is a value.

## Data manifest

The server builds it (it assigns `revisionId`) and the customer signs its exact bytes with a content key.

| Field | Type | Rules |
|---|---|---|
| `dataVersion` | int | `1` |
| `appId` | string | lowercase UUID; must equal the root's |
| `platform` | string | `android` \| `ios` |
| `revisionId` | string | lowercase UUID, server-assigned |
| `schema` | `{name, major}` | `name` matches `^[a-z0-9][a-z0-9-]{0,38}$`; `major` is an int from 1 to 1,000,000 |
| `config` | object | 0 to 500 entries, key → typed value; keys match `^[a-z][a-zA-Z0-9_.]{0,63}$` |
| `flags` | array | 0 to 200 flags, sorted by `key` (byte order), no repeats |
| `resources` | array | 0 to 200 resources, sorted by `path` (byte order), no repeats |
| `createdAt` | time | informational, not used for freshness |

### Typed values

A config entry and a flag variant are both `{"type": T, "value": V}`:

| `type` | `value` |
|---|---|
| `bool` | `true` or `false` |
| `int` | a JSON integer literal (`-?(0\|[1-9][0-9]*)`, no fraction, no exponent) from -2^63 to 2^63-1 |
| `double` | any JSON number that is finite as an IEEE 754 binary64; a number that rounds to infinity (`1e400`) fails |
| `string` | a JSON string of at most 4,096 bytes of UTF-8 after unescaping |
| `json` | any JSON value, at most 65,536 bytes (counted from its first to its last byte as it appears in the payload) and nested at most 32 deep (a scalar is depth 0, `[]` is 1) |

Duplicate object keys are refused inside `json` values too.

### Flags

| Field | Type | Rules |
|---|---|---|
| `key` | string | `^[a-z][a-zA-Z0-9_.]{0,63}$` |
| `variants` | object | 1 to 20 entries, name → typed value; names match `^[a-z][a-zA-Z0-9_-]{0,31}$`; every variant has the same `type` |
| `default` | string | a variant name |
| `seed` | string | 16 to 128 of `[A-Za-z0-9_-]` |
| `rules` | array | 0 to 20 rules, evaluated in order |

A rule is `{"conditions": [...], "variant": name}` or `{"conditions": [...], "split": [...]}`, never both and never neither.

- `conditions`: 0 to 10 conditions. An empty list matches every device.
- `variant`: a variant name.
- `split`: 1 to 20 entries `{"variant": name, "basisPoints": n}`, each naming a distinct variant, `n` from 1 to 10,000, summing to exactly 10,000.

### Conditions

| `field` | `op` | Operand | Valid operand values |
|---|---|---|---|
| `platform` | `eq` \| `in` | `value` \| `values` | `android`, `ios` |
| `channel` | `eq` \| `in` | `value` \| `values` | `^[a-z0-9][a-z0-9-]{0,38}$` |
| `appVersion` | `gte` \| `lt` | `value` | app version (below) |
| `attribute` | `eq` \| `in` | `value` \| `values` | any UTF-8 string of at most 256 bytes |

- `eq`, `gte` and `lt` take `value` (a string) and no `values`. `in` takes `values` (1 to 50 distinct strings) and no `value`.
- `attribute` conditions also carry `name`, matching `^[a-z][a-zA-Z0-9_]{0,31}$`. Other fields must not carry `name`.
- App version: `MAJOR[.MINOR[.PATCH]]`, one to three decimal integers from 0 to 999,999,999 without leading zeros (`^(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){0,2}$`). No prerelease tag, no build metadata, no `v` prefix, no fourth part. Missing parts count as 0, so `1.2` equals `1.2.0` and `7` is below `7.0.1`. Versions compare part by part as integers, so `2.10.0` is above `2.9.0`.

### Resources

| Field | Type | Rules |
|---|---|---|
| `path` | string | the artifact path rules of update protocol v1 (relative, `/`-separated, NFC, at most 512 bytes, no empty, `.` or `..` segments, no backslash, no control characters, unique ignoring case) |
| `sha256` | hex | lowercase SHA-256 of the file |
| `sizeBytes` | int | 1 to 10 MiB (10,485,760) |
| `contentType` | string | one of `application/json`, `text/plain`, `image/png`, `image/jpeg`, `image/webp`, `image/svg+xml` |

The resources of one manifest add up to at most 50 MiB. A path whose last segment ends in `.js`, `.mjs`, `.so`, `.dex`, `.dylib`, `.wasm`, `.jar`, `.apk`, `.ipa`, `.class`, `.bin`, `.exe` or `.sh`, compared ignoring case, fails with `path` whatever its content type. A bad content type fails with `parse`. SDKs hand SVG to the app as a file and never render it as HTML.

### Verifying a data envelope

Against the current root, in order:

1. payload type is `data.v1` (else `payload_type`);
2. root not expired (else `expired`);
3. threshold of the root's content keys signed the payload (else `signature` or `threshold`, as in v1);
4. parse and the rules above (else `parse`, or `path` for a path rule);
5. `appId` equals the root's (else `app`).

The device then checks the target (app, platform, schema name, schema major) equals its own (else `target`), and each downloaded resource's length and SHA-256 (else `digest`) before switching to the new revision.

## Data deployment step

Built by the server for each step of a data deployment, signed with a deployment key. The fields and rules are those of deployment v1, with `runtimeId` and `updateId` replaced:

| Field | Type | Notes |
|---|---|---|
| `deploymentVersion` | int | `1` |
| `deploymentId` | string | the deployment the step belongs to |
| `appId`, `platform` | string | target binding |
| `schema` | `{name, major}` | target binding, rules as in the manifest |
| `channel` | string | target binding |
| `generation` | int64 | the data target's next generation; 1 to 2^63-2 |
| `action` | `activate` \| `withdraw` | a withdrawal stops the named revision; the device returns to the defaults built into the app |
| `revisionId`, `contentDigest` | string, hex | the revision and the SHA-256 of its data envelope's payload bytes |
| `rolloutBasisPoints` | int | 1..10000 for `activate`; exactly 10000 for `withdraw` |
| `rolloutSeed` | string | 16..128 of `[A-Za-z0-9_-]` |
| `notBefore`, `expiresAt` | time | at most 366 days apart |
| `policyVersion` | int | at least 1 |
| `approvalDigest` | hex | SHA-256 of the deployment's canonical approval request |

A data target is (app, platform, channel, schema name, schema major). It has its own generation counter, separate from every code target, so a data step never replays or blocks a code step.

### Verifying a data deployment envelope

Against the current root, in order: payload type is `datadeploy.v1` (else `payload_type`); root not expired (`expired`); threshold of the root's deployment keys (`signature`, `threshold`); parse (`parse`); `appId` equals the root's (`app`); the root's `deployment.channels` names `channel` (`scope`); `now + 5 minutes >= notBefore` and `now < expiresAt` (`expired`). The device then checks: target equals its own (`target`), `generation` above its stored generation for that data target (`generation`), and `contentDigest` equals the SHA-256 of the data payload it was given (`digest`). It persists the new generation atomically before switching.

Eligibility for a step uses the rollout bucket of update protocol v1 unchanged: `Bucket(appId, channel, rolloutSeed, installationId) < rolloutBasisPoints`.

## Flag evaluation

Evaluation runs on the device, after the manifest verified, so attributes never leave it. Input: a flag and a context `{appId, platform, channel, appVersion, installationId, attributes}`, where `attributes` maps names to strings.

1. Walk `rules` in order. A rule matches when every one of its conditions matches.
2. The first matching rule decides. With `variant`, that variant is served. With `split`, compute `bucket = uint64_be(SHA-256(lp(appId) || lp("flag:" + key) || lp(seed) || lp(installationId))[0:8]) mod 10000` (the rollout bucket with `"flag:" + key` in the channel's place), walk the split entries in order adding up `basisPoints`, and serve the first variant whose running total is above `bucket`.
3. No rule matches: serve `default`.

A condition matches when:

- `eq`: the context value equals `value` byte for byte; `in`: it equals one of `values`.
- `attribute`: the context has an attribute named `name`, and its value matches as above. A missing attribute never matches; an empty string is a value.
- `appVersion`: the context's `appVersion` is in the app version subset, and it is `>=` (`gte`) or `<` (`lt`) `value`. A context version outside the subset (`1.2.3.4`, `2.1.0-beta`, empty) never matches, so it fails `gte` and `lt` alike.

Evaluation never fails: every input reaches a variant. The installation ID is the random app-scoped ID the update protocol uses.

## Test vectors

`vectors/data-protocol-v1.json` (test keys only), shaped like the update vectors. Each vector names `kind` (`data` or `datadeploy`), `layer`, a trusted root, a document, the time, and optionally a target (`appId`, `platform`, `schema`, plus `channel` for datadeploy), downloaded resource bytes (`resources`, path → base64), `storedGeneration` and `contentPayload` (base64 data manifest payload), with the expected outcome: `ok` or a failure class (`payload_type`, `signature`, `threshold`, `app`, `expired`, `target`, `digest`, `parse`, `path`, `scope`, `generation`). Parse the document as an envelope with the limit for its kind first.

The `flags` object holds a signed manifest (`trustedRoot`, `document`, `now`) and `cases`: a flag key, a context, the expected variant name and, for split cases, the installation's bucket. Split cases sit on bucket edges (0, 2499, 2500, 9998, 9999 and 4999, 5000).

Go runs every vector in `internal/signing` (`TestDataVectors`). Regenerate with `go test ./internal/signing -run TestDataVectors -update-data-vectors`; this makes new test keys and signatures, so the whole file changes. The Kotlin and Swift SDK cores (P10 slices 4 and 5) must pass every vector and flag case.
