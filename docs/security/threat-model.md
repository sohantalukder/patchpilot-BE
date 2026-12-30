# Threat model

Status: Draft v0.1 (P0). Revisit at every milestone gate. No control below is implemented yet; the Evidence column names the milestone and test that must prove it. A passing unit test is not a penetration test.

## Scope and assets

Assets: customer and staff identities and sessions; update content and deployment metadata; customer trust roots and signing keys (customer-held); the delegated deployment KMS keys (service-held); API tokens; uploaded artifacts; usage and billing records; integration secrets; telemetry; delivery availability.

## Data flow and trust boundaries

```mermaid
flowchart LR
  subgraph Internet
    Dev[Customer browser]
    CLI[CLI / customer CI]
    Device[Mobile app + SDK]
    Staff[Staff browser]
    PSP[Payment provider]
  end
  subgraph Edge[Edge / WAF]
    CDash[customer dashboard<br/>Next.js]
    ADash[admin dashboard<br/>Next.js]
    IAP[identity-aware proxy]
  end
  subgraph Private[Private network]
    CAPI[customer-api]
    AAPI[admin-api]
    DAPI[delivery-api]
    W[worker]
    PG[(PostgreSQL)]
    RD[(Redis)]
    KMS[(KMS)]
  end
  R2[(R2 staging / verified)]
  IdPc[Customer IdP realm]
  IdPs[Staff IdP realm]

  Dev -- B1 --> CDash -- /api proxy --> CAPI
  CLI -- B1 --> CAPI
  Staff -- B2 --> IAP --> ADash -- /api proxy --> AAPI
  Device -- B3 --> DAPI
  Device -- B3 presigned GET --> R2
  CLI -- B4 presigned PUT --> R2
  PSP -- B5 webhook --> CAPI
  CAPI --> PG
  AAPI --> PG
  DAPI --> PG
  W --> PG
  W --> R2
  W --> KMS
  CAPI --> RD
  DAPI --> RD
  CAPI -.OIDC.-> IdPc
  AAPI -.OIDC.-> IdPs
```

| Boundary | Crossing | Main concern |
|---|---|---|
| B1 | customer browser/CLI → customer-api | authn, CSRF, tenant authorization (BOLA), input limits |
| B2 | staff → admin-api | staff compromise, privilege escalation, impersonation |
| B3 | device → delivery-api and R2 | untrusted clients, abuse, cache leaks, content tampering |
| B4 | CLI → R2 staging | malicious uploads, overwrite, oversized content |
| B5 | payment provider → webhook | forged or replayed events |
| B6 | service → PostgreSQL/Redis/KMS/R2 | over-privileged workload identities, lateral movement |
| B7 | service-held key → device trust | delegated deployment key misuse |

## Authentication pathways

Every way in, and how strong it is (ASVS V6.1.3, V6.3.4):

| Pathway | Who | Strength | Where |
|---|---|---|---|
| Customer console sign-in | customers | OIDC code + PKCE at the customer IdP, then a second factor on every sign-in: an authenticator app at the IdP, or a 6-digit code PatchPilot emails (10 min, 5 tries) | customer-api `/v1/auth/*`, `/v1/auth/email-code`, session cookie `__Host-pp_session` |
| Staff console sign-in | staff | OIDC code + PKCE at the staff IdP; required `acr` (MFA) on every sign-in; staff host only on a private listener | admin-api `/v1/auth/*`, cookie `__Host-pp_staff_session` |
| API tokens | customer CLI and CI | `ppat_` bearer tokens, scoped, expiring, hashed | customer-api REST under `/v1/organizations`, `/v1/apps`, `/v1/token`, `/v1/store` |
| Back-channel logout | the customer IdP | signed logout token verified against the IdP's keys | customer-api `/v1/auth/backchannel-logout` |
| Paddle webhooks | Paddle | HMAC-SHA256 over the raw body, 5-minute window | customer-api `/v1/billing/paddle/webhook` |
| Device delivery and telemetry | any app install | none by design; content is trusted only through customer signatures checked on the device | delivery-api, `updates.` and `events.` |
| Service to service | binaries | per-binary database roles, S3 keys and a Valkey password from the operator env file | private networks only |

## Resource-heavy operations

Operations that cost more than a normal request, and what bounds them (ASVS V15.1.3):

| Operation | Bound |
|---|---|
| Organization export | one at a time per organization, owners and admins after step-up, run by the worker |
| Artifact verification | per file size caps from ADR-0013, streamed hashing, worker queue |
| Store upload and sync | runs on the customer's CLI, not on PatchPilot; sync every 30 minutes per connection |
| Telemetry ingest | 600 requests a minute per address, 10 batches a minute per installation, bounded batch size (ADR-0017) |
| Monitoring ingest (planned, ADR-0036) | its own container, pool and concurrency limit; limits per address and installation before the body is read; 256 KiB per batch and 128 KiB per record; daily record caps per app; a cap on new issues per hour |
| Update check | per-address rate limit with an in-process fallback when Valkey is down |
| Debug log capture | bounded in-process queue, records dropped and counted when full (ADR-0022) |
| Ticket attachments | 10 MiB each, type allowlist |
| Request bodies | 1 MiB on every API, 32 KiB on client error reports |

## Threat register

| ID | Threat | Boundary | Control (ADR / plan section) | Evidence required | Residual risk |
|---|---|---|---|---|---|
| T01 | Tenant A reads or changes tenant B's object by ID substitution, including nested, list and export routes | B1 | Service authorization + `org_id` in every query + forced RLS + composite FKs (ADR-0004) | P1 RLS tests as runtime role; P2+ cross-tenant test per route; worker tenant tests | Logic bugs in new routes until each has a cross-tenant test |
| T02 | Customer credential used on admin API | B1/B2 | Separate issuers, audiences, cookies, hosts, session tables (ADR-0003) | P2 negative tests both directions | Low |
| T03 | Stolen staff session or phishing | B2 | Passkey MFA, IAP, short sessions, step-up, `amr` check | P2 tests; P9 Playwright | Insider with valid MFA remains a risk; audit and dual control limit it |
| T04 | Staff impersonates customer or publishes content | B2 | No impersonation; consented support grants; staff can't sign or publish | P2/P9 tests | Low |
| T05 | Session fixation, CSRF, XSS in dashboards | B1/B2 | Opaque rotated sessions, `__Host-` cookies, CSRF token + Origin check, CSP, React escaping | P2 tests; P9 Playwright + CSP review | XSS in third-party UI deps |
| T06 | Stolen CI token or API token | B1 | Scoped, expiring, hashed tokens; workload OIDC; one-time reveal; revoke | P2/P3 tests | Window until revocation |
| T07 | Malicious upload (executable, traversal, zip bomb, symlink, duplicate entries) | B4 | Format allowlist, bounded streaming hash, archive validation, never execute (ADR-0001, ADR-0006) | P4 unit + fuzz tests | Parser bugs; fuzzing reduces, doesn't remove |
| T08 | Upload overwrites another object or reuses an expired ticket | B4 | Presigned PUT bound to key and length, 15 min expiry; staging/verified split; verified never overwritten | P4 tests against emulator and R2 | Depends on R2 presign semantics (verify) |
| T09 | Compromised CDN, R2, database or worker serves modified content | B3/B6 | Device verifies content + deployment signatures and hashes before activation (ADR-0005) | P4 test vectors; P6 device tamper tests | None for content integrity if root and keys are safe |
| T10 | Replay of old deployment metadata or downgrade to older content | B3 | Monotonic generation persisted on device; rollback = new higher generation | P4 vectors; P5 server tests; P6 device tests | Device storage wipe resets generation to the embedded floor |
| T11 | Freeze attack (withholding new metadata) | B3 | Deployment `expiresAt`; new content needs fresh metadata | P4/P6 tests | Device keeps running last good content (intended) |
| T12 | Mix-and-match: valid content for another app, runtime or channel | B3 | Target binding in both documents | P4 vectors | Low |
| T13 | Delegated deployment key misuse by a compromised service | B7 | Root-scoped delegation (channels, expiry); key can't change content; KMS access logs; customer can revoke via new root | P4/P5 tests; P12 review | Attacker can roll out already-signed content to the delegated scope until revoked |
| T14 | Customer root or content key stolen | customer side | Customer-held keys, KMS support, threshold root (recommended 2), rotation runbook | P4 runbook + drill | Compromised embedded root may need a store release |
| T15 | Approval bypass or race (self-approve, approve then change) | B1 | Approval binds exact digest; distinct approver; material change invalidates; optimistic concurrency | P5 tests | Low |
| T16 | Rollout cohort or tenant data leaks through shared cache | B3 | Cache key covers tenant/app/platform/runtime/channel/generation; per-install eligibility not shared-cached | P5 tests | Misconfigured edge cache rules |
| T17 | Event flood, fake telemetry, metric poisoning | B3 | Per-install and per-app rate limits, bounded batches, dedup, events treated as untrusted | P7 load tests | Telemetry is never proof; dashboards label it |
| T18 | Billing fraud: fake activations, replayed or forged webhooks | B3/B5 | Unique ledger key; raw-body signature + timestamp + event-ID dedup; reconcile with provider | P8 tests | Inflated activations from a malicious tenant's own devices |
| T19 | SSRF via webhook or integration URLs | B6 | Outbound allowlist, block private/link-local/metadata ranges, no redirects, DNS rebinding checks, timeouts | P9 tests | Low after tests |
| T20 | SQL injection | B1/B6 | sqlc parameterized queries only; no string-built SQL | P1+ static check (grep gate) + tests | Low |
| T21 | Resource exhaustion (large bodies, slow clients, unbounded goroutines, queue floods) | all | Body limits, server timeouts, bounded worker pools, River retry caps, fair per-tenant budgets | P1 server config tests; P7/P12 load tests | DDoS beyond edge capacity |
| T22 | Over-privileged workload identity or DB role | B6 | Per-binary DB roles, NOBYPASSRLS, per-binary R2/KMS credentials (ADR-0004, ADR-0006) | P1 role grant tests | Cloud IAM misconfiguration (P12 review) |
| T23 | Secrets leaked in source, images, logs, mobile binaries | all | Secret scanning in CI, redacting logger, no secrets in `NEXT_PUBLIC_*` or SDK | P1 CI secret scan + log redaction tests | Human error; scanning catches known patterns only |
| T24 | Supply-chain compromise (Go/npm/GitHub Actions dependencies) | build | Pinned versions and action SHAs, govulncheck, SCA, SBOM, signed provenance, review | P1 CI | Zero-day in a pinned dependency |
| T25 | Bad update bricks app at startup (boot loop) | device | Attempt counter before load, health confirmation window, quarantine, embedded fallback (plan 6.4) | P6 device crash tests | Irreversible data migrations can't auto-revert |
| T26 | Audit log tampering by a compromised writer | B6 | Append-only table, no UPDATE/DELETE grants, separate retention store | P2 grant tests | Compromised DB owner can still alter it |
| T27 | Redis outage grants extra access or disables limits | B6 | Redis never authoritative; fail closed on writes and login | P1/P2 outage tests | Delivery degrades to lower local limits |
| T28 | Monitoring records carry end users' personal data or secrets, or reach staff, backups or logs | B3 | Off by default with a switch per option, redaction on device and server, masked capture, tenant RLS, `monitoring.sensitive`, no staff grant, bodies kept out of the request log, no backup (ADR-0036) | P14 A1, A2, A4 tests in `p14-app-monitoring.md` | Plain-text personal data a customer logs; masking is best effort |
| T29 | Fake or flooding monitoring records | B3 | A separate ingest service, rate limits, caps, installation tokens, only verified records steer alerts and guardrails, optional attestation | P14 A1 flood test, B3 and C3 forgery tests | Installations registered in advance by an attacker |
| T30 | Symbol files or attachments leak, are poisoned or are abused for hosting | B1/B3/B4 | `symbols:write`, first upload wins, ID checks, a separate bucket, token-bound uploads, re-encoding | P14 A3, A4 tests | Parser bugs in symbol formats; fuzzing reduces them |

## Declared limitations

- Rooted or jailbroken devices: an attacker controls the app process and can bypass verification. Signing protects the delivery path only.
- Delivered content is not confidential once on a device; authenticity is not confidentiality.
- Revocation does not reach offline devices until they come online.
- Telemetry comes from devices we do not control; it is never proof of a real user or a real crash.
- A compromised embedded trust root may require a new store release.
- PatchPilot cannot make an update policy-compliant; customers attest and stores decide.
- Monitoring (planned, ADR-0036) can't tell a real error from a forged one, and can't keep a customer from logging personal data in plain text.

## Review log

| Date | Change | Reviewer |
|---|---|---|
| 2026-12-23 | Initial draft (P0) | pending founder review; external review required before P6 production use |
| 2026-12-26 | P12 review: ASVS 5.0 L1/L2 requirement checklist (`asvs-checklist.md`), authentication pathways, resource-heavy operations; fixes for session revocation, login CSRF, customer step-up MFA, edge headers | self-review only; the independent pentest is still required |
| 2026-12-28 | P14 M0: app monitoring added as planned scope (T28 to T30, ADR-0036); nothing built | self-review only |
| 2026-12-29 | P14 A0: app monitoring redesigned after a review of 35 faults (ADR-0036 third version); T28 to T30 rewritten; nothing built | self-review only |
