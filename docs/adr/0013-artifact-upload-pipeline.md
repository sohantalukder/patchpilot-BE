# ADR-0013: Artifact upload and verification pipeline (P4.1)

Status: Proposed 2026-12-25, for the P4 gate review. Refines ADR-0006 (storage) and the archive wording in ADR-0001.
Date: 2026-12-25

## Context

P4 item 1 asks for a storage interface, a bounded upload intent, a finalize worker, hash/length/format validation, immutable tenant-scoped objects, and cleanup and quotas. The founder chose on 2026-12-25 to build this before the signing slices, because the external review of ADR-0005 is still open. Nothing in this ADR depends on the signing design: an artifact here is a verified blob, and the signed content manifest that lists artifacts comes in P4.2/P4.3.

## Decision

1. **Unit of upload: one file per artifact, addressed by SHA-256.** An `rn-hermes-bundle-v1` update is a Hermes bundle plus asset files. Each file is uploaded and verified on its own, and the signed content manifest (P4.2) lists `{path, sha256, sizeBytes}` for each. The server never unpacks an archive, so there is no zip parsing, zip-slip, symlink, duplicate-entry or zip-bomb surface on the server. Path rules (no `..`, no backslash, NFC, case-insensitive uniqueness) move to manifest validation in P4.2, where the paths actually live. Unchanged assets are not uploaded again (dedup per organization, ADR-0006).
2. **Kinds and content checks (allowlist).** The client declares a kind; the worker checks the bytes against it:
   - `hermes_bundle`: starts with the Hermes bytecode magic `0x1F1903C103BC1FC6` (little-endian) followed by a bytecode version, which is recorded. At most 64 MiB. Plain JavaScript, delta-prepped bytecode and everything else are rejected.
   - `asset`: PNG, JPEG, GIF, WebP, TrueType/OpenType, WOFF/WOFF2, or UTF-8 text without control characters other than tab, newline, carriage return and form feed (JSON, SVG, plain text). At most 16 MiB. Anything else is rejected, including ZIP (APK, AAB, IPA, JAR), ELF, Mach-O, PE, DEX, WebAssembly, Hermes bytecode and `#!` scripts.
   Passing these checks proves type and integrity, not that the content is safe.
3. **Flow.**
   1. `POST /v1/apps/{appId}/artifacts` with `{kind, sha256, sizeBytes}` (API token, scope `artifacts:write`). The server checks the limits and the organization quota under a per-organization advisory lock, then creates or reuses the artifact row for `(org, app, sha256)`. If that content is already verified, the answer has no upload. Otherwise it returns a presigned PUT to the staging bucket, bound to the exact `Content-Length`, valid for 15 minutes, and schedules an expiry job for the same transaction.
   2. The client PUTs the bytes, then calls `POST /v1/apps/{appId}/artifacts/{artifactId}/complete`. The row moves to `verifying`, and a verify job is inserted in the same transaction (River `InsertTx`, ADR-0006).
   3. The worker streams the staging object to a private temp file through a byte limit and SHA-256, checks length, digest and kind, then writes those exact bytes to the verified bucket at `org/{orgId}/sha256/{digest}` with `If-None-Match: *`. A 412 means that content is already there. Then it marks the row `verified` (or `rejected` with a reason) and deletes the staging object.
   4. `GET /v1/apps/{appId}/artifacts/{artifactId}` (scope `apps:read`) shows the status.
4. **States:** `awaiting_upload` → `verifying` → `verified` | `rejected`; `awaiting_upload` → `expired` when the intent passes its expiry. A new intent for rejected or expired content starts again at `awaiting_upload`. `verified` is final: the row is never changed again and the object is never overwritten.
5. **Credentials (local SeaweedFS identities; R2 API tokens later):** customer-api can only write to staging (presigning needs no other right). The worker reads and deletes staging and writes verified. delivery-api will only read verified (P5). Nobody lists buckets. The worker job carries only `orgId` and `artifactId`; the worker sets the tenant context from them, so row-level security still applies to it.
6. **Jobs:** River v0.51.3 in its own `river` schema. Its SQL comes from `river migrate-get` and is applied by goose migration 00007, so there is still one migration tool and River's tables are outside the `public` RLS checks. customer-api only inserts jobs; the worker runs them. A later River upgrade adds a goose migration with the new River SQL.
7. **Quotas (fixed until plans exist in P8):** per organization, at most 200 artifacts awaiting upload and 5 GiB of artifacts that are not rejected or expired.

## Consequences

- Many small requests for an update with many assets; acceptable for the pilot. A batch intent can come later if measurements need it.
- The worker credential can delete verified objects (SeaweedFS and R2 grant delete with write). Immutability rests on the code (conditional writes, no delete path) until a bucket lock or retention rule is configured on R2 (P12).
- Staging objects of expired intents are deleted by the expiry job; a bucket lifecycle rule on R2 is the backstop (P12).
- A presigned URL is a bearer credential for 15 minutes. It can only write bytes that must still hash to the declared digest.
