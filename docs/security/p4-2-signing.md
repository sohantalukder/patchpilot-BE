# P4.2 to P4.4 trust roots, content signing and update drafts: security and test note

Applies ADR-0005 and ADR-0014. ADR-0005's independent security review has not happened. The founder chose on 2026-12-25 to build all of P4 first; the review stays required before any device activates updates (P6).

| Threat (threat model ID) | Control | Test |
|---|---|---|
| Content the customer didn't sign reaches devices (T09) | Server checks a threshold of the latest root's content keys over the exact stored manifest bytes; devices check the same, then the target and every artifact's digest | Vectors in Go, Kotlin and Swift; integration: tampered payload, wrong role, other tenant's key, other draft's manifest all refused |
| One altered byte in a signed document or downloaded file | DSSE signs the exact bytes; manifests carry each artifact's SHA-256 and size | Vectors `content one payload byte altered`, `root rotation with one payload byte altered`, `downloaded artifact with one byte altered`; integration tamper cases |
| Signing key of the wrong role or tenant (T12, T13) | Thresholds count only keys the role lists in this app's root; root keys may not hold other roles | Vectors and integration: root key, deployment key and another tenant's content key refused for content |
| Root replaced by someone without the root keys (T14) | Root N+1 needs a threshold of N's root keys (checked before parsing) and of its own; version must be N+1; same app; unexpired | Vectors; integration: skipped version, missing old or new signature, other app, expired, altered payload |
| Private keys reaching the server | CLI generates keys locally (0600), signs locally and sends envelopes only; API refuses bodies containing a PEM private key; no endpoint takes a private key | CLI unit test inspects every request body; integration: PEM body refused on both endpoints |
| Signing something other than what was uploaded | CLI rebuilds expectations from local files and refuses a draft whose target, paths, sizes or digests differ; refuses manifests for another app or update | CLI unit tests |
| Signed update or root changed afterwards | `updates`: column grants exclude payload and target, trigger blocks any change once signed; `app_roots`: no UPDATE or DELETE grant | Integration DB guards; mutation check (trigger dropped, test fails) |
| Update referencing another app's or tenant's artifact or runtime (T01) | Composite foreign keys `(org_id, app_id, ...)` to runtimes and artifacts; forced RLS; token org binding | Integration: other app's runtime and artifact refused by API and by the database |
| Unsupported format or runtime | Only `rn-hermes-bundle-v1`; runtime must belong to the app and platform and its recorded inputs must still pass `fingerprint.Inputs.Validate` | Integration rejections |
| Hostile manifest content (T07): traversal, absolute or case-colliding paths, oversize | Path rules, 2,000-artifact and 1 MiB envelope limits, strict JSON (duplicate keys, unknown fields, trailing data) | Vectors (parse layer); integration; 30-second fuzz run over envelope, root and manifest parsers |
| Expired trust | Server refuses signatures when the latest root has expired; devices refuse new content | Integration: root expires between upload and signing |
| Unaudited high-risk actions | `root.upload`, `update.draft`, `update.sign` audited on success; refused roots and signatures audited as failures in their own transaction | Integration audit checks |

Limitations:
- The protocol is a custom composition of standard parts and is unreviewed (R2).
- The first root on the server is trust on first use; devices trust only the embedded root.
- Kotlin and Swift verifiers check the crypto-layer vectors only; their SDKs must also pass the parse layer (P6). These checks run locally (`make vectors`), not in CI.
- Deployment metadata, freshness and replay protection (T10, T11) are P5.
