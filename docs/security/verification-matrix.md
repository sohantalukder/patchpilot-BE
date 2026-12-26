# Security verification matrix

Status values: NOT STARTED, IN PROGRESS, VERIFIED (only with recorded command output), N/A (with reason). Refreshed in P12 (2026-12-26). "VERIFIED (local)" means the command passed on the development machine; CI runs the same commands on every push.

Baseline: OWASP ASVS 5.0 Level 2, plus the plan's privileged-access and supply-chain controls. The requirement-level checklist is `docs/security/asvs-checklist.md` (253 requirements at L1 and L2). Mapping to ASVS is not a compliance claim, and nothing here replaces the independent pentest.

## ASVS 5.0 chapter map

Counts are from `asvs-checklist.md`. Most Partial rows in V6 and V10 are delegated to the production IdP, which is not chosen yet (ADR-0003 lists the acceptance criteria).

| ASVS chapter | Main controls | Met | Partial | Gap | N/A |
|---|---|---|---|---|---|
| V1 Encoding and Sanitization | sqlc parameters, React escaping, no shell in servers (archtest), lint bans eval | 15 | 1 | 0 | 11 |
| V2 Validation and Business Logic | strict DTOs, state machines, idempotency, approval digests | 11 | 0 | 0 | 0 |
| V3 Web Frontend Security | `__Host-` cookies, CSP, HSTS, frame-ancestors, nosniff | 16 | 2 | 0 | 1 |
| V4 API and Web Service | RFC 9457, body limits, Connect protocol checks, no plain HTTP on API hosts | 4 | 0 | 0 | 6 |
| V5 File Handling | upload allowlists, size caps, never executed, forced downloads | 7 | 1 | 1 | 0 |
| V6 Authentication | external IdP, staff MFA (acr), customer two-factor for step-up, pinned algorithms | 7 | 27 | 0 | 1 |
| V7 Session Management | opaque hashed sessions, expiry, sign out everywhere, kill switch, back-channel logout | 12 | 6 | 0 | 0 |
| V8 Authorization | deny-by-default roles, forced RLS, cross-tenant tests | 6 | 1 | 0 | 0 |
| V9 Self-contained Tokens | go-oidc verification, algorithm allowlist, signed update metadata | 7 | 0 | 0 | 0 |
| V10 OAuth and OIDC | code + PKCE, browser-bound state, nonce, exact redirects | 7 | 16 | 0 | 6 |
| V11 Cryptography | standard libraries, AES-256-GCM sealing, ECDSA P-256, inventory | 9 | 3 | 0 | 2 |
| V12 Secure Communication | TLS 1.2+ at the edge, TLS required to data stores outside dev | 2 | 5 | 1 | 1 |
| V13 Configuration | fail-closed config, hardened containers, no debug in production | 8 | 5 | 0 | 0 |
| V14 Data Protection | classification, retention jobs, redaction, Clear-Site-Data | 6 | 3 | 0 | 0 |
| V15 Secure Coding and Architecture | SCA on every lockfile, SBOM, import boundaries, remediation times | 8 | 5 | 0 | 0 |
| V16 Security Logging and Error Handling | audit events, security log events, redaction, safe errors | 11 | 4 | 1 | 0 |
| V17 WebRTC | not used | 0 | 0 | 0 | 7 |

## Plan section 12 test matrix

| # | Area | Status |
|---|---|---|
| 1 | Cross-tenant ID substitution; RLS as runtime role; tenant context reset | VERIFIED (local): every route family has foreign-ID tests (`tests/integration/*isolation*`, per-feature cross-tenant tests P2 to P10.1) |
| 2 | Customer vs admin separation; no impersonation or self-approval; session expiry and revocation; MFA, CSRF, Origin; approval races | VERIFIED (local): P2.1 to P2.4, P5 approvals, P12 session revocation, login CSRF and two-factor tests |
| 3 | Signature and target verification | VERIFIED (local): 32 cross-language vectors in Go, Kotlin, Swift (`make vectors`), P4 to P6 |
| 4 | Malformed metadata, archive attacks, unsigned artifacts, SSRF, injection, event floods | VERIFIED (local): P4 upload tests and fuzzing, P9 egress guard and webhook SSRF tests, P7 telemetry limits; no gzip-bomb test (V5.2.3 Partial) |
| 5 | SDK recovery: offline, interrupted download, corrupt file, crash at startup, health window | IN PROGRESS: Android device and iOS simulator runs (P6); physical iPhone release test still open (R4) |
| 6 | Rollout math, cohorts, pause vs withdraw, approval invalidation, cache isolation | VERIFIED (local): P5 unit and integration tests |
| 7 | Billing: duplicate and out-of-order events, bad signature, quota, grace | VERIFIED (local) against the Paddle sandbox (P8) |
| 8 | Ops: backup restore, key rotation, queue crash and retry, DB/Valkey/egress outage, retention, containment, log redaction | IN PROGRESS: P12 slices 2 and 4 (drills); Valkey outage and fairness verified in P2.4 |
| 9 | UI contract: real states, route permissions, accessibility, pagination | VERIFIED (local): Playwright suites (`pnpm e2e`); P12 adds pagination and search to every console list |
| 10 | License and store policy review, independent pentest, no open critical risks at launch | NOT STARTED for the pentest (scope in `pentest-scope.md`); policy tasks SP1 to SP8 open |

## Dynamic scan (P12)

OWASP ZAP baseline (passive, `ghcr.io/zaproxy/zaproxy:stable` pinned by digest) against the local deploy unit on 2026-12-26: app., api., www. and updates. gave 0 failures. Fixed from its warnings: a duplicate HSTS header (10035) and a CSP without `default-src` (10055). Accepted: "Application Error Disclosure" (90022) on `/openapi.yaml`, which is the public API document naming error responses; "Content-Type Header Missing" (10019) on bodiless 308 redirects; cache-control and timestamp notes (10015, 10096) on public static assets. A passive baseline is not a pentest.

## CI gates (from P1)

| Check | Command (planned) | Status |
|---|---|---|
| Format | `gofmt -l .` must print nothing | VERIFIED (local) |
| Vet / static | `go vet ./...`, `staticcheck ./...` | VERIFIED (local) |
| Tests | `go test ./...`, `go test -race ./...` | VERIFIED (local) |
| Vulnerabilities | `govulncheck ./...` | VERIFIED (local): no vulnerabilities found |
| Fuzz (bounded) | `go test -fuzz=... -fuzztime=30s` per parser | VERIFIED (local) in P4 for the upload and metadata parsers |
| Migrations | `make integration`: goose up/down/up on a fresh `patchpilot_test` | VERIFIED (local) |
| Generated code | `make check-generated` (oapi-codegen REST servers, sqlc stores, buf-generated Go RPC code and TS SDK) | VERIFIED (local): regeneration byte-identical |
| Proto lint | `make proto-lint` (buf v1.76.0, STANDARD) | VERIFIED (local) |
| RPC protocol hardening | `internal/platform/rpcx`, `internal/transport/status` tests: Connect only, POST only, protocol header required, 1 MiB cap; delivery has no RPC (archtest) | VERIFIED (local) |
| TS RPC SDK | `make sdk` (typecheck + build); release workflow checks tag/version and freshness | VERIFIED (local); first publish pending |
| OpenAPI lint | `make api-lint` (Redocly 2.98.0, recommended-strict) | VERIFIED (local) |
| Contract conformance | `internal/transport/*/contract_test.go`: served REST routes equal documented operations (RPC routes excluded; their contract is proto); JSON responses validate against the spec, YAML/HTML responses against documented status and content type | VERIFIED (local) |
| Import boundaries | `internal/archtest` (ADR-0002, ADR-0003): each binary links only its own store and RPC contract | VERIFIED (local); mutation-checked in P2.2; `make test`/`race` run uncached so `go list` results are never replayed |
| Frontend | typecheck, lint, test, build per app; osv-scanner on `pnpm-lock.yaml` (P12) | `patchpilot-FE` CI (ADR-0009) |
| Secret scan | `make security`: gitleaks v8.30.1 over full git history | VERIFIED (local): no leaks; positive control detects a planted fake token |
| Dependency scan (SCA) | `make security`: osv-scanner v2.8.1 on `go.mod` and npm lockfiles, plus govulncheck | VERIFIED (local): no issues |
| SBOM | `make sbom`: CycloneDX 1.6 per binary, uploaded by CI | VERIFIED (local): 5 SBOMs |
| Local IdP configuration | `tests/integration/idp_test.go` against Keycloak realms | VERIFIED (local); mutation-checked |
| Container image scan | `make image-scan`: osv-scanner on each image | VERIFIED (local): no issues; positive control finds a known CVE in `alpine:3.10` |
| Hardened container runtime | `make image-check`: non-root, no shell in filesystem, read-only root, no capabilities, `no-new-privileges`, health 200 | VERIFIED (local); root and shell mutants fail |
| Live edge checks | `make deploy-check`: staff ingress, egress, HSTS, TRACE, plain HTTP on API hosts, TLS 1.1 refused, request smuggling, directory listing | VERIFIED (local), 0 failed (P12) |
