# ADR-0014: Trust roots, content signing and update drafts (P4.2, P4.3)

Status: Proposed 2026-12-25, for the P4 gate review. Implements ADR-0005 for roots and content; deployment metadata stays in P5.
Date: 2026-12-25

## Context

ADR-0005 fixed the primitives (ECDSA P-256 with SHA-256, DSSE envelopes, TUF-style roles) and asked for an independent review before P4. On 2026-12-25 the founder asked for all of P4 to be built before review. The review is still required before any device activates updates (P4 gate: "security review prior to SDK activation"), and anything here may change after it. `docs/spec/update-protocol-v1.md` holds the exact formats.

## Decision

1. **One signing package, shared by server and CLI** (`internal/signing`): PAE, envelope parsing, key IDs, root and content documents, verification. Standard library only (`crypto/ecdsa`, `crypto/x509`, `encoding/json/v2`, which rejects duplicate object names). No custom cryptography.
2. **Keys.** P-256 only. A key ID is the lowercase hex SHA-256 of the key's SubjectPublicKeyInfo DER. The CLI generates keys locally (PKCS#8 PEM, file mode 0600) and only ever sends public keys and signatures. The server has no endpoint that accepts private keys and refuses any request body containing a PEM private key block.
3. **Root documents are the key registry.** Each app has an append-only chain of root versions. A root lists keys and three roles (`root`, `content`, `deployment`), each with key IDs and a threshold; root keys may not hold another role. Version 1 must be signed by a threshold of its own root keys. Version N+1 must be signed by a threshold of version N's root keys *and* of its own root keys (as in TUF, so a rotation proves control of both key sets). Every version must name the same app, increase by exactly one, and not be expired when uploaded. The first root is trust-on-first-use on the server; devices trust only the root embedded in the store binary (P6), so a wrong first root makes devices reject everything rather than accept attacker content.
4. **Content manifests are built by the server and signed by the customer.** A draft fixes the target (app, platform, runtime), a server-assigned update ID, the format (`rn-hermes-bundle-v1` only), the entry bundle and every artifact's path, SHA-256 and size. The server serializes the manifest once and stores those exact bytes; the CLI checks them against what it uploaded, signs them locally, and returns a DSSE envelope. The server accepts the signature only if the envelope carries exactly the stored bytes and a threshold of the latest root's content keys signed them, with that root unexpired. A signed update never changes.
5. **Draft checks** (also offered as a dry run): runtime belongs to the app and platform; 1 to 2,000 artifacts, all verified and of this app; exactly one `hermes_bundle`, which becomes the entry; paths are relative, `/`-separated, NFC, at most 512 bytes, without empty, `.` or `..` segments, backslashes or control characters, and unique ignoring case.
6. **Endpoints** (API tokens): `POST /v1/apps/{appId}/roots` and `GET .../roots/latest` (scope `roots:write` to upload); `POST /v1/apps/{appId}/updates/validate`, `POST .../updates`, `GET .../updates`, `GET .../updates/{id}`, `POST .../updates/{id}/signature` (scope `updates:write` to write). The dashboard reads updates through `AppService` RPCs. Roots, drafts and signatures are audited, including refused signatures.
7. **Cross-language test vectors** (`docs/spec/vectors/update-protocol-v1.json`): Go verifies every vector. Kotlin (JVM `java.security`, the Android API) and Swift (CryptoKit) verifiers check the cryptographic vectors: tampering, wrong key, wrong role, threshold, cross-tenant key, expiry, payload type and target. Parsing vectors (duplicate keys, unknown fields, path traversal) are checked by Go now and become required for the Kotlin and Swift SDKs in P6.

## Consequences

- Limits differ from the draft spec: content envelopes may be 1 MiB (2,000 artifacts don't fit in 64 KiB); root envelopes stay at 64 KiB.
- The manifest drops `releaseId`: one runtime serves many store builds (ADR-0012), so binding to one build would be wrong.
- Root key loss or compromise of the embedded root needs a new store release; `docs/ops/key-rotation.md` is the runbook.
- Kotlin and Swift vector checks run locally (`make vectors`), not in CI yet (needs macOS for CryptoKit and a Kotlin toolchain in CI).
