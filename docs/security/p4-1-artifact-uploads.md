# P4.1 artifact uploads: security and test note

Applies ADR-0004, ADR-0006 and ADR-0013. No signing here: verified means "these exact bytes, of an allowed type", not "authorized to run". Signatures come in P4.2/P4.3 after the ADR-0005 review decision.

| Threat | Control | Test |
|---|---|---|
| Cross-tenant read, write or reuse of artifacts | Forced RLS on `artifacts`; API tokens act only for their own organization; object keys start with the organization ID; dedup is per organization only | Integration: another org's token gets 404 on every artifact route; the same bytes in two orgs are two rows and two objects |
| Bytes that don't match the declared digest or length | Presigned PUT is bound to the exact `Content-Length`; the worker hashes the staged bytes through a byte limit and compares digest and length | Integration: tampered byte, longer and shorter uploads end `rejected`; storage refuses a PUT with another length |
| Swapping the staged object after it was checked (TOCTOU) | The worker writes the bytes it hashed (from its own temp file) to the verified bucket; it never copies the staging object by reference | Code review; integration: verified object equals the hashed bytes |
| Overwriting a verified artifact | Verified key is the content digest; writes use `If-None-Match: *`; no delete path in code; `verified` rows are final | Integration: a second verify of the same content leaves the object unchanged; a new intent for verified content gets no upload URL |
| Unsupported or executable content (APK, IPA, ELF, Mach-O, DEX, scripts, plain JS for Hermes) | Kind allowlist and content checks in the worker (ADR-0013 §2) | Unit: every rejected magic and every accepted type; integration: plain JS declared as a bundle ends `rejected` |
| Oversize uploads, storage exhaustion, many open intents | Per-kind size limits at intent and in the worker; per-org quota (5 GiB, 200 awaiting) checked under an advisory lock; intents expire after 15 minutes and their staging objects are deleted | Unit: limits; integration: over-limit size and quota refused |
| Expired or reused upload ticket | Presigned URLs expire after 15 minutes; the expiry job marks the intent `expired`; a ticket only lets bytes in that must still hash to the declared digest | Integration: completing an expired intent is refused |
| Worker running arbitrary code | Worker only hashes and sniffs bytes; no archive extraction, no interpreter, no shell | Code review |
| Worker reaching across tenants | Job args carry only org and artifact IDs; the worker sets the tenant context and RLS applies | Integration: worker role sees nothing without the tenant context |
| Over-privileged storage credentials | customer-api: write staging only; worker: staging read/delete and verified write; no listing | Integration: customer credential can't read staging or write verified |
| Over-privileged tokens | New scope `artifacts:write` for intent and complete; status needs `apps:read` | Integration: a token without the scope gets 403, audited |
| Duplicate or lost jobs | Verify job inserted in the same transaction as the state change; handler is idempotent (only acts on `verifying`); retries capped | Integration: running the verify job twice is harmless |
| Audit | Intent, complete, verify and reject write IDs-only audit events | Integration |

Limitations: the worker credential can delete verified objects (storage grants delete with write; bucket lock is P12). Staging cleanup depends on the expiry job until an R2 lifecycle rule exists. The asset allowlist is narrow (no audio, video or Lottie archives) until a customer needs more.
