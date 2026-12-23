# Security verification matrix

Status values: NOT STARTED, IN PROGRESS, VERIFIED (only with recorded command output), N/A (with reason). Status as of P1 slice 1 (2026-12-23). "VERIFIED (local)" means the command passed on the development machine; the first GitHub Actions run is still pending.

Baseline: OWASP ASVS 5.0 Level 2, plus the plan's privileged-access and supply-chain controls. This is a chapter-level map; P1 adds a requirement-level checklist (requirement ID, applies?, control, test, status) as `docs/security/asvs-checklist.md`. Mapping to ASVS is not a compliance claim.

## ASVS 5.0 chapter map

| ASVS chapter | Applies to | Main controls | First milestone | Status |
|---|---|---|---|---|
| V1 Encoding and Sanitization | APIs, dashboards | sqlc parameters, React escaping, no shell | P1 | NOT STARTED |
| V2 Validation and Business Logic | APIs, state machines | strict DTOs, state transitions, idempotency | P1 | NOT STARTED |
| V3 Web Frontend Security | dashboards | CSP, cookie flags, frame-ancestors, nosniff | P2 | NOT STARTED |
| V4 API and Web Service | all APIs | RFC 9457, limits, method/content-type checks | P1 | IN PROGRESS (body limits, problem responses) |
| V5 File Handling | uploads | allowlist, size limits, archive checks, no execution | P4 | NOT STARTED |
| V6 Authentication | customer, staff | external IdP, MFA for staff | P2 | IN PROGRESS (customer OIDC P2.1; staff OIDC with required `acr` P2.2; phishing-resistant factor depends on production IdP) |
| V7 Session Management | dashboards, admin | opaque hashed sessions, rotation, expiry, revoke | P2 | IN PROGRESS (customer P2.1, staff P2.2: separate cookie, schema, shorter limits) |
| V8 Authorization | all | deny by default, tenant checks, RLS | P1 (RLS), P2 | IN PROGRESS (P2.3: one membership gate, deny-by-default role matrix, identity/invite/token-scoped RLS; P2.4: scoped API tokens) |
| V9 Self-contained Tokens | ID tokens, signed metadata | signature, alg allowlist, audience, expiry | P2, P4 | NOT STARTED |
| V10 OAuth and OIDC | login flows | code + PKCE, state, nonce, exact redirects | P2 | IN PROGRESS (code+PKCE, state, nonce P2.1; `acr_values` and `acr` check P2.2) |
| V11 Cryptography | signing, tokens, encryption | standard libraries, KMS, no custom algorithms | P4 | NOT STARTED |
| V12 Secure Communication | all traffic | TLS 1.2+ (prefer 1.3), verified certs | P1 (local), P12 | NOT STARTED |
| V13 Configuration | all binaries, CI | fail-closed config, secrets management, hardened containers | P1 | IN PROGRESS (fail-closed config) |
| V14 Data Protection | telemetry, billing, logs | minimization, retention, redaction | P7, P8 | NOT STARTED |
| V15 Secure Coding and Architecture | all | dependency management, layering, concurrency | P1 | NOT STARTED |
| V16 Security Logging and Error Handling | all | audit events, redaction, safe errors | P1, P2 | IN PROGRESS (redaction, RFC 9457, request IDs; P2.3/P2.4 append-only audit of org, member, invitation, token, staff role and sign-in events, IDs only, denials included) |
| V17 WebRTC | none | not used | n/a | N/A (no WebRTC) |

## Plan section 12 test matrix

| # | Area | Milestone | Test location (planned) | Status |
|---|---|---|---|---|
| 1 | Cross-tenant ID substitution on every route and job; RLS as runtime role; tenant context reset on pooled connections | P1 (RLS), P2 onward | `tests/integration`, `tests/security` | IN PROGRESS: RLS as runtime roles, context reset, role privileges VERIFIED (local); every P2 route (OrganizationService, ApiTokenService, token REST) tested with foreign and nested IDs VERIFIED (local) |
| 2 | Customer vs admin separation; no staff signing, impersonation or self-approval; expired/revoked sessions and tokens; MFA, CSRF, Origin; approval digest races | P2, P5, P9 | `tests/integration/signin_*`, Playwright | IN PROGRESS: customer sessions (expiry, revocation, Origin/CSRF, cookie attributes) VERIFIED (local) in P2.1; staff sessions, required `acr` and customer/staff session isolation both ways VERIFIED (local) in P2.2; no impersonation path and staff role/step-up rules VERIFIED (local) in P2.3/P2.4; approvals with P5 |
| 3 | Signature and target verification: bad signature, wrong key/role/root/app/platform/runtime/channel/schema, modified bytes, hash/length, lower generation, expired metadata, revocation, rotation, authorized rollback | P4, P5, P6 | `tests/protocol` vectors in Go, Kotlin, Swift | NOT STARTED |
| 4 | Malformed/oversized metadata, archive attacks, unsigned artifact, expired upload, cross-tenant ticket, overwrite, SSRF, injection, event flood | P4, P7, P9 | `tests/security`, Go fuzz | NOT STARTED |
| 5 | SDK recovery: offline launch, interrupted download, corrupt file, disk full, kill/crash, concurrent start, bad bundle at startup, health signal, store upgrade, data migration | P6 | physical Android and iOS release builds | NOT STARTED |
| 6 | Rollout math at 0/1/5/10/50/100%, monotonic cohorts, pause vs withdraw, promotion expiry, approval invalidation, cache isolation | P5 | unit + integration | NOT STARTED |
| 7 | Billing: duplicate/out-of-order events, bad signature, quota, grace/cancel keeps app working, unique usage, refunds, invoice access | P8 | provider sandbox integration | NOT STARTED |
| 8 | Ops: backup restore, KMS rotation, queue crash/retry, DB/Redis/CDN outage, rate-limit fairness, retention, containment, log redaction | P1 (partial), P12 | runbook drills, integration | IN PROGRESS: Valkey outage fails closed, per-identity RPC fairness and window recovery VERIFIED (local, P2.4) |
| 9 | UI contract: real loading/error/empty states, route permissions, no mocked success, accessibility, pagination, chart denominators and time zones | P2 onward, P9 | Playwright | NOT STARTED |
| 10 | License and store policy review, independent pentest, no open critical risks at launch | P0 (start), P12 | `docs/security/policy-and-licensing-review.md`, external report | NOT STARTED |

## CI gates (from P1)

| Check | Command (planned) | Status |
|---|---|---|
| Format | `gofmt -l .` must print nothing | VERIFIED (local) |
| Vet / static | `go vet ./...`, `staticcheck ./...` | VERIFIED (local) |
| Tests | `go test ./...`, `go test -race ./...` | VERIFIED (local) |
| Vulnerabilities | `govulncheck ./...` | VERIFIED (local): no vulnerabilities found |
| Fuzz (bounded) | `go test -fuzz=... -fuzztime=30s` per parser | NOT STARTED (from P4) |
| Migrations | `make integration`: goose up/down/up on a fresh `patchpilot_test` | VERIFIED (local) |
| Generated code | `make check-generated` (oapi-codegen REST servers, sqlc stores, buf-generated Go RPC code and TS SDK) | VERIFIED (local): regeneration byte-identical |
| Proto lint | `make proto-lint` (buf v1.76.0, STANDARD) | VERIFIED (local) |
| RPC protocol hardening | `internal/platform/rpcx`, `internal/transport/status` tests: Connect only, POST only, protocol header required, 1 MiB cap; delivery has no RPC (archtest) | VERIFIED (local) |
| TS RPC SDK | `make sdk` (typecheck + build); release workflow checks tag/version and freshness | VERIFIED (local); first publish pending |
| OpenAPI lint | `make api-lint` (Redocly 2.98.0, recommended-strict) | VERIFIED (local) |
| Contract conformance | `internal/transport/*/contract_test.go`: served REST routes equal documented operations (RPC routes excluded; their contract is proto); JSON responses validate against the spec, YAML/HTML responses against documented status and content type | VERIFIED (local) |
| Import boundaries | `internal/archtest` (ADR-0002, ADR-0003): each binary links only its own store and RPC contract | VERIFIED (local); mutation-checked in P2.2; `make test`/`race` run uncached so `go list` results are never replayed |
| Frontend | typecheck, lint, test, build per app | moved to `patchpilot-FE` CI (ADR-0009) |
| Secret scan | `make security`: gitleaks v8.30.1 over full git history | VERIFIED (local): no leaks; positive control detects a planted fake token |
| Dependency scan (SCA) | `make security`: osv-scanner v2.8.1 on `go.mod` and npm lockfiles, plus govulncheck | VERIFIED (local): no issues |
| SBOM | `make sbom`: CycloneDX 1.6 per binary, uploaded by CI | VERIFIED (local): 5 SBOMs |
| Local IdP configuration | `tests/integration/idp_test.go` against Keycloak realms | VERIFIED (local); mutation-checked |
| Container image scan | `make image-scan`: osv-scanner on each image | VERIFIED (local): no issues; positive control finds a known CVE in `alpine:3.10` |
| Hardened container runtime | `make image-check`: non-root, no shell in filesystem, read-only root, no capabilities, `no-new-privileges`, health 200 | VERIFIED (local); root and shell mutants fail |
