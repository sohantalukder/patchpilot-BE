# Update protocol v1 (draft)

Status: Draft for review (ADR-0005). Field names, limits and encodings may change until P4 publishes test vectors. Nothing here is implemented.

## Envelope

Every signed document is a DSSE envelope:

```json
{
  "payloadType": "application/vnd.patchpilot.content.v1+json",
  "payload": "<base64 of the exact payload bytes>",
  "signatures": [{ "keyid": "<hex SHA-256 of the SPKI DER public key>", "sig": "<base64 DER ECDSA P-256/SHA-256 signature>" }]
}
```

The signature covers `PAE(payloadType, payload)`:
`"DSSEv1" SP LEN(type) SP type SP LEN(body) SP body`, with lengths in ASCII decimal. Verifiers check the signature over the decoded bytes first, then parse.

Payload types:

| payloadType | Signed by |
|---|---|
| `application/vnd.patchpilot.root.v1+json` | threshold of previous root keys (first root is embedded) |
| `application/vnd.patchpilot.content.v1+json` | content role key |
| `application/vnd.patchpilot.deployment.v1+json` | deployment role key |

## Parsing rules

- UTF-8 JSON, no BOM. Reject duplicate object keys, unknown fields, trailing bytes, numbers outside int64, and non-integer numbers where integers are expected.
- Limits: envelope 64 KiB, at most 4 signatures, at most 2,000 artifacts per content manifest, paths at most 512 bytes.
- Artifact paths: relative, `/`-separated, no empty, `.` or `..` segments, no backslash, no leading `/`, NFC-normalized, unique case-insensitively.
- Times: RFC 3339 UTC with `Z`.

## Root (sketch)

`{ "version": int, "appId", "expiresAt", "keys": { keyid: { "alg": "ecdsa-p256-sha256", "publicKey": "<base64 SPKI DER>" } }, "roles": { "root": {keyids, threshold}, "content": {keyids, threshold}, "deployment": {keyids, threshold, "channels": [..]} } }`

## Content manifest

| Field | Type | Notes |
|---|---|---|
| `manifestVersion` | int | `1` |
| `appId`, `platform`, `runtimeId`, `releaseId` | string | target binding; must equal the device's embedded values |
| `updateId` | string | server-assigned, immutable |
| `format` | string | allowlisted (ADR-0001) |
| `dataSchema` | `{from:int,to:int}` | app data schema compatibility |
| `artifacts[]` | `{path, sha256 (hex), sizeBytes}` | exact digests and lengths |
| `createdAt` | time | informational, not used for freshness |

## Deployment metadata

| Field | Type | Notes |
|---|---|---|
| `appId`, `platform`, `runtimeId`, `channel` | string | target binding |
| `generation` | int64 | strictly greater than the device's stored value |
| `action` | `activate` \| `withdraw` | withdraw names the content to stop and the fallback target |
| `contentDigest` | hex | SHA-256 of the content envelope's payload bytes |
| `rolloutBasisPoints` | int 0..10000 | |
| `rolloutSeed` | string | stable for the life of a rollout |
| `notBefore`, `expiresAt` | time | device tolerates 5 minutes of clock skew (to be tested) |
| `policyVersion` | int | |
| `approvalDigest` | hex | SHA-256 of the approved request (P5) |

## Check response statuses

`no_update`, `update_available`, `withdrawn`, `store_update_available`, `temporarily_unavailable`. Only signed documents can change what the device runs. An unsigned status, error or timeout means: keep running the current bundle.

## Rollout bucket

`bucket = uint64_be(SHA-256(lp(appId) || lp(channel) || lp(rolloutSeed) || lp(installationId))[0:8]) mod 10000`, `lp(x) = uint32_be(len(x)) || x`. Eligible when `bucket < rolloutBasisPoints`.

## Test vectors

P4 publishes vectors (valid, tampered byte, wrong key role, wrong target, lower generation, expired, duplicate JSON key, path traversal) that Go, Kotlin and Swift implementations must all pass.
