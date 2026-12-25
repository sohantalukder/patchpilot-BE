# Update protocol v1

Status: Roots and content implemented in P4 (ADR-0014); deployment metadata, the check and rollout buckets in P5 (ADR-0015); device verification in the React Native SDK in P6 (ADR-0016). Test vectors: `vectors/update-protocol-v1.json`. Not reviewed: ADR-0005's independent security review must happen before any device activates updates (P6), and anything here may change after it.

Remote config, feature flags and resources use the same envelope, keys and roots with two more payload types: `data-protocol-v1.md`.

## Envelope

Every signed document is a DSSE envelope:

```json
{
  "payloadType": "application/vnd.patchpilot.content.v1+json",
  "payload": "<standard base64 of the exact payload bytes>",
  "signatures": [{ "keyid": "<lowercase hex SHA-256 of the SPKI DER public key>", "sig": "<base64 DER ECDSA P-256/SHA-256 signature>" }]
}
```

The signature covers `PAE(payloadType, payload)`: `"DSSEv1" SP LEN(type) SP type SP LEN(body) SP body`, with lengths in ASCII decimal. Verifiers check signatures over the decoded bytes before parsing them. The only exception is a first root, whose keys are inside it.

| payloadType | Signed by |
|---|---|
| `application/vnd.patchpilot.root.v1+json` | a threshold of the previous root's root keys and of its own (the first root: its own) |
| `application/vnd.patchpilot.content.v1+json` | a threshold of the current root's content keys |
| `application/vnd.patchpilot.deployment.v1+json` | a threshold of the current root's deployment keys (P5) |

Signature rules: an envelope carries 1 to 4 signatures. Signatures by keys the role doesn't list are ignored. Every signature by a key the role *does* list must verify; one that doesn't means tampering and fails the document. The number of distinct listed keys with valid signatures must reach the role's threshold.

## Parsing rules

- UTF-8 JSON. Reject duplicate object keys, unknown fields, trailing data and numbers that don't fit the field (Go: `encoding/json/v2` with unknown members rejected).
- Limits: root envelope 64 KiB, content envelope 1 MiB, deployment envelope 16 KiB, at most 4 signatures, 32 keys per root, 2,000 artifacts per manifest, paths at most 512 bytes, artifacts at most 64 MiB.
- Artifact paths: relative, `/`-separated, NFC, no empty, `.` or `..` segments, no backslash, no leading `/`, no control characters, unique ignoring case. Manifests list artifacts sorted by path (byte order) without repeats.
- Times: RFC 3339 UTC with `Z` and no fraction, like `2027-01-02T03:04:05Z`.
- IDs (`appId`, `runtimeId`, `updateId`): lowercase UUIDs.

## Keys

ECDSA P-256 only (`"alg": "ecdsa-p256-sha256"`). `publicKey` is the SubjectPublicKeyInfo DER in standard base64. The key ID is the lowercase hex SHA-256 of that DER, and a root whose key ID doesn't match its key is invalid.

## Root

```json
{
  "schema": 1,
  "version": 1,
  "appId": "<uuid>",
  "expiresAt": "2027-12-24T00:00:00Z",
  "keys": { "<keyid>": { "alg": "ecdsa-p256-sha256", "publicKey": "<base64 SPKI>" } },
  "roles": {
    "root":       { "keyids": ["..."], "threshold": 1 },
    "content":    { "keyids": ["..."], "threshold": 1 },
    "deployment": { "keyids": ["..."], "threshold": 1, "channels": ["production"] }
  }
}
```

Each role lists 1 or more distinct known keys and a threshold from 1 to the number of keys. Root keys may not hold another role. `deployment.channels` names 1 to 32 distinct channels (`^[a-z0-9][a-z0-9-]{0,38}$`).

Verifying root N+1 against trusted root N, in order: payload type; threshold of N's root keys; parse; same `appId`; `version` = N.version + 1; threshold of N+1's root keys; not expired. A first root (no trusted root) must be version 1 and signed by a threshold of its own root keys. Rotation and recovery: `docs/ops/key-rotation.md`.

## Content manifest

The server builds it (it assigns `updateId`) and the customer signs its exact bytes.

| Field | Type | Notes |
|---|---|---|
| `manifestVersion` | int | `1` |
| `appId`, `platform`, `runtimeId` | string | target binding; must equal the device's embedded values. No `releaseId`: one runtime serves many store builds (ADR-0012). |
| `updateId` | string | server-assigned |
| `format` | string | `rn-hermes-bundle-v1` |
| `entry` | string | path of the Hermes bundle the update starts from; one of the artifact paths |
| `dataSchema` | `{from:int,to:int}` | 0 ≤ from ≤ to ≤ 1,000,000 |
| `artifacts[]` | `{path, sha256 (hex), sizeBytes}` | exact digests and lengths, sorted by path |
| `createdAt` | time | informational, not used for freshness |

Verifying a content envelope against the current root, in order: payload type; root not expired; threshold of the root's content keys; parse; `appId` equals the root's. A device then checks the target (app, platform, runtime) and each downloaded artifact's length and SHA-256 before activating anything.

## Deployment metadata

Built by the server for each step, signed by the customer's deployment key (`patchpilot deploy sign`).

| Field | Type | Notes |
|---|---|---|
| `deploymentVersion` | int | `1` |
| `deploymentId` | string | the deployment the step belongs to |
| `appId`, `platform`, `runtimeId`, `channel` | string | target binding |
| `generation` | int64 | the target's next generation; 1 to 2^63-2; a device accepts only values above its stored one |
| `action` | `activate` \| `withdraw` | a withdrawal stops the named content; the device returns to its embedded bundle |
| `updateId`, `contentDigest` | string, hex | the update and the SHA-256 of its content envelope's payload bytes |
| `rolloutBasisPoints` | int | 1..10000 for `activate`; exactly 10000 for `withdraw` |
| `rolloutSeed` | string | 16..128 of `[A-Za-z0-9_-]`, fixed for the life of a deployment |
| `notBefore`, `expiresAt` | time | at most 366 days apart; the server issues 90 days |
| `policyVersion` | int | currently 1 |
| `approvalDigest` | hex | SHA-256 of the deployment's canonical approval request (ADR-0015 §3) |

Verifying a deployment envelope against the current root, in order: payload type; root not expired; threshold of the root's deployment keys; parse; `appId` equals the root's; the root's `deployment.channels` names `channel` (else `scope`); `now + 5 minutes >= notBefore` and `now < expiresAt` (else `expired`). A device then checks: target equals its own (else `target`), `generation` above its stored generation (else `generation`), and `contentDigest` equals the SHA-256 of the content payload it was given (else `digest`). It persists the new generation atomically before activating.

## Check

`POST /v1/check` on the delivery API (`api/delivery.v1.yaml`). The device sends protocol 1, its organization, app, platform, runtime and channel, a random app-scoped installation ID, its highest accepted generation and its root version. Statuses:

| Status | Carries | Meaning |
|---|---|---|
| `update_available` | deployment and content envelopes, newer roots, a 15-minute download URL with SHA-256 and size per artifact | verify everything, download, check each file, then activate on next launch |
| `withdrawn` | the signed withdrawal, newer roots | verify it, then return to the embedded bundle |
| `no_update` | nothing | keep running the current bundle |
| `temporarily_unavailable` | nothing (HTTP 503) | keep running the current bundle; retry later |

`store_update_available` is reserved for store minimum versions (not implemented). Only signed documents change what a device runs; any other answer, error or timeout means "keep running what you run". Responses are `Cache-Control: no-store`.

## Rollout bucket

`bucket = uint64_be(SHA-256(lp(appId) || lp(channel) || lp(rolloutSeed) || lp(installationId))[0:8]) mod 10000`, `lp(x) = uint32_be(len(x)) || x` with UTF-8 bytes. Eligible when `bucket < rolloutBasisPoints`. With a fixed seed, raising the percentage only adds installations. Modulo bias is about 5e-16. The server applies the same function before offering an update, and the device can recompute it from the signed seed and rollout.

## Test vectors

`vectors/update-protocol-v1.json` (test keys only). Each vector names a trusted root, a document, the time, and optionally a target and downloaded artifact bytes, with the expected outcome: `ok` or a failure class (`payload_type`, `signature`, `threshold`, `version`, `app`, `expired`, `target`, `digest`, `parse`, `path`, `scope`, `generation`), plus bucket vectors (inputs and the expected bucket). Vectors in the `crypto` layer must pass in every implementation now. Go (`internal/signing`), Kotlin on `java.security` and Swift on CryptoKit (`tests/crosslang`) all pass them and the bucket vectors, via `make vectors`. Vectors in the `parse` layer (duplicate keys, unknown fields, trailing data, path traversal, signature count) pass in Go and in the Kotlin and Swift SDK cores (`make sdk-test`), which also run every crypto and bucket vector.
