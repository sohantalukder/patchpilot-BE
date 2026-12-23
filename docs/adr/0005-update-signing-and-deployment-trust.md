# ADR-0005: Update signing, deployment authorization and client verification

Status: Accepted 2026-12-23 (P0 gate). Requires independent security review before P4 implementation and again before P6 activation.
Date: 2026-12-23

## Context

A compromised CDN, database, worker or staff account must not be able to make a device run content the customer did not sign and authorize for that target. The plan asks for a design modeled on The Update Framework (TUF), a vetted implementation where possible, and no homemade cryptography. Clients are Kotlin and Swift (later Dart). go-tuf v2.6.0 exists for Go. We know of no maintained TUF client for Swift and are unsure whether a Java one (for example the TUF client inside sigstore-java) is suitable on Android; P4 starts with a spike to confirm.

## Decision (proposed)

1. Primitives: ECDSA P-256 with SHA-256, signatures DER-encoded, hashing SHA-256. P-256 verification is built into Android (all API levels RN supports), Apple CryptoKit and Security.framework, Go's standard library, and all major cloud KMS and HSM products, so customers can keep keys in their own KMS. Ed25519 is a candidate for a later protocol version.
2. Envelope: every signed document is a DSSE envelope (Dead Simple Signing Envelope, the format used by in-toto and Sigstore). The signature covers `PAE(payloadType, payloadBytes)`, so the verifier checks the exact bytes before parsing and we never re-serialize JSON for signing. Payloads are JSON parsed with a strict decoder that rejects duplicate keys, unknown fields, trailing data and oversize input.
3. Roles, modeled on TUF:

   | Role | Holder | Signs | Where trusted |
   |---|---|---|---|
   | root | customer, offline | the role/key list: content keys, deployment keys and their scopes, expiry, version | public key embedded in the store binary |
   | content | customer CI, keychain or KMS | content manifest (ADR-0001 formats; see `docs/spec/update-protocol-v1.md`) | keys listed in current root |
   | deployment | customer, or a per-app service KMS key that root explicitly delegates with scope (channels, expiry) | deployment metadata: content digest, target, generation, rollout, validity window, policy version, approval digest | keys listed in current root |

   The SaaS never receives a customer root or content private key. A delegated deployment key can only sign deployment metadata for the scope root granted, can be revoked by a new root version, and cannot change content.
4. Server checks during staged publish: signature, key role and scope, key validity and revocation, artifact digests and lengths, allowed format, runtime compatibility. Passing these proves authenticity, not that the content is safe.
5. Device checks before activation, in this order: root chain to the embedded root, role and key scope, both signatures, target binding (app, platform, runtime, release, channel), deployment validity window and freshness, generation greater than the stored highest generation, artifact SHA-256 and length, format allowlist. Any failure keeps the current bundle and quarantines the candidate.
6. Replay and downgrade: the SDK persists the highest accepted generation per app/runtime/channel atomically. Rollback and withdraw are new, higher-generation deployment documents. Newly downloaded content activates only with unexpired deployment metadata; an offline device keeps running its last known good bundle.
7. Root rotation: a new root must be signed by a threshold of the previous root's keys (TUF style). MVP threshold is 1; the docs recommend 2 for production. Losing the root key, or a compromised embedded root, may need a new store release; P4 writes the recovery runbook.
8. Rollout bucketing: `bucket = uint64_be(SHA-256(lp(appId) || lp(channel) || lp(rolloutSeed) || lp(installationId))[0:8]) mod 10000`, where `lp(x)` is a 4-byte big-endian length followed by the UTF-8 bytes. An install is eligible when `bucket < rolloutBasisPoints` (0 to 10000). Modulo bias is about 5e-16, which is negligible. The same seed keeps cohorts stable when the percentage grows.

## Why not full TUF on the client

TUF's snapshot and timestamp roles exist to keep a whole repository of targets consistent. Each device needs one target per app/runtime/channel, and we have no maintained Swift client. This design covers the TUF attack list (arbitrary content, rollback, freeze, mix-and-match, endless data, wrong target, key compromise through rotation) with fewer moving parts. It is still a custom protocol built from standard parts. It needs written cross-language test vectors (P4), fuzzing, and an external review. If the P4 spike finds usable TUF clients for Kotlin and Swift, adopting real TUF metadata is the preferred change.

## Consequences

- Deployment metadata expires, so for active deployments a worker re-signs fresh metadata before expiry with the delegated key. Customers who keep the deployment key themselves must re-sign in CI, or devices stop activating new content (running content is unaffected).
- Revocation is not instant for offline devices. This is a declared limitation.
- On a rooted or jailbroken device an attacker can change the app and its trust root. Signing protects the delivery path, not a compromised device.
