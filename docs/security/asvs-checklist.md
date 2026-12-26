# ASVS 5.0 requirement checklist (Level 1 and 2)

OWASP ASVS 5.0.0 requirements at levels 1 and 2 (253), each checked against the code and tests in P12 (2026-12-26). Source list: the official `OWASP_Application_Security_Verification_Standard_5.0.0_en.csv` from the OWASP/ASVS repository, tag v5.0.0. This is a self-assessment, not an audit or a compliance claim; the independent pentest is still required (`pentest-scope.md`).

Status: **Met** (control in place and a test or, for documentation requirements, the document proves it), **Partial** (control in place but untested, covers some surfaces, or delegated to the production IdP that is not chosen yet), **Gap** (missing), **N/A** (with the reason). Rows marked † changed in P12 slice 1.

## Summary

| Status | Count |
|---|---|
| Gap | 3 |
| Met | 136 |
| N/A | 35 |
| Partial | 79 |


## V1 Encoding and Sanitization

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V1.1.1 | L2 | Yes | Partial | Single decode by framework: oapi-codegen/chi params, `encoding/json`, Connect protojson; no manual unescape found | none (no double-encoding test) |
| V1.1.2 | L2 | Yes | Met | Encoding at output: `httpx/docs.go` html/template, `json.Encoder` in `httpx/problem.go`, React JSX escaping in FE | `httpx/docs_test.go` TestDocsPageEscapesTitle |
| V1.2.1 | L1 | Yes | Met | Context-aware html/template (`httpx/docs.go`); React escaping; no `dangerouslySetInnerHTML` in FE src | `httpx/docs_test.go` TestDocsPageEscapesTitle |
| V1.2.2 | L1 | Yes | Met | FE `customer/app/routes.ts` (encodeURIComponent segments), `checkout/return-path.ts`; BE `identity` SafeReturnTo; webhook URLs https-only (`webhooks/guard.go`) | `checkout/return-path.test.ts`; `domain/identity/returnto_test.go` TestSafeReturnTo; `webhooks/guard_test.go` TestCheckURL |
| V1.2.3 | L1 | Yes | Met | JSON via `encoding/json`/protojson; docs inline script via html/template JS context + CSP hash (`httpx/docs.go`) | `httpx/docs_test.go` TestDocsPageCSPAllowsOnlyItsOwnInlineScript |
| V1.2.4 | L1 | Yes | Met | sqlc-generated parameterized queries (`db/queries`, `internal/store/*`); migrations use `format('%I')`; `set_config($1)` in `platform/db/db.go` | `make check-generated`; all `tests/integration/*` run through sqlc stores (no dedicated injection-payload test) |
| V1.2.5 † | L1 | Yes | Met | No PatchPilot package in a server binary imports os/exec; CLI uses argv | `archtest/exec_test.go` (mutation-checked) |
| V1.2.6 | L2 | N/A | N/A | No LDAP | - |
| V1.2.7 | L2 | N/A | N/A | No XPath | - |
| V1.2.8 | L2 | N/A | N/A | No LaTeX processing | - |
| V1.2.9 | L2 | N/A | N/A | All regexes are compile-time literals; none built from user input | - |
| V1.3.1 | L1 | N/A | N/A | No WYSIWYG/HTML input; ticket messages are plain text rendered by React | - |
| V1.3.2 † | L1 | Yes | Met | ESLint no-eval, no-implied-eval, no-new-func, react/no-danger | FE `pnpm lint` |
| V1.3.3 | L2 | Yes | Met | Length/charset checks: `domain/tickets/tickets.go` (file names, subject/body), `artifacts.Validate`, ops log redaction | `domain/tickets/tickets_test.go` TestAttachment, TestSubjectAndBody; `artifacts_test.go` TestValidate |
| V1.3.4 | L2 | Yes | Met | `domain/artifacts/resource.go` safeSVG token allowlist (no script/foreignObject/style, fragment-only hrefs) for data resources | `domain/artifacts/resource_test.go` TestCheckResource |
| V1.3.5 | L2 | N/A | N/A | No user Markdown/CSS/XSL/BBCode rendered; SVG `<style>` banned | - |
| V1.3.6 | L2 | Yes | Met | `domain/webhooks/guard.go` (https:443, blocked ranges, dial-time check, no redirects, proxy); egress allowlist `infra/deploy/egress/squid.conf` | `webhooks/guard_test.go` TestCheckURL, TestClientRefusesPrivateAddressesAtDial, TestClientDoesNotFollowRedirects; `infra/deploy/check.sh` |
| V1.3.7 | L2 | Yes | Met | Only template is a constant in `httpx/docs.go`; data passed as fields | `httpx/docs_test.go` TestDocsPageEscapesTitle |
| V1.3.8 | L2 | N/A | N/A | Go, no JNDI | - |
| V1.3.9 | L2 | N/A | N/A | No memcache; Valkey keys are SHA-256 hashes via RESP client (`platform/ratelimit`) | - |
| V1.3.10 | L2 | Yes | Met | Constant Go format strings | `go vet ./...` printf analyzer (CI gate, verification-matrix) |
| V1.3.11 | L2 | N/A | N/A | No mail system; `platform/notify/notify.go` only logs | - |
| V1.4.1 | L2 | N/A | N/A | Go memory-safe, `CGO_ENABLED=0` (`infra/docker/Dockerfile`), no `unsafe` import | - |
| V1.4.2 | L2 | Yes | Met | Range checks before int32/int16 narrowing: `tenancy/deployments.go`, `storerelease/release.go`, `tenancy/support.go` | `deployments_threats_test.go` TestDeploymentScopeAndGenerationLimits |
| V1.4.3 | L2 | N/A | N/A | Garbage-collected Go, no manual memory | - |
| V1.5.1 | L1 | Yes | Met | Go `encoding/xml` (no external entities) plus safeSVG rejects DTD subsets/ENTITY (`artifacts/resource.go`) | `resource_test.go` TestCheckResource ("svg with an external entity") |
| V1.5.2 | L2 | Yes | Met | Typed JSON/proto only, `DisallowUnknownFields` in REST handlers; no gob/polymorphic types | `artifacts_flow_test.go` TestArtifactLimitsAndQuota ("unknown field"); `events_ingest_test.go` TestMalformedEventBatchesAreRefused |

## V2 Validation and Business Logic

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V2.1.1 | L1 | Yes | Met | `api/*.v1.yaml` patterns/maxLength; `docs/spec/rest-api-v1.md`; ADR-0013 §2 | doc requirement; contract_test.go checks spec conformance |
| V2.1.2 | L2 | Yes | Met | `docs/adr/0015-deployments-approvals-and-delivery.md` (target tuple, generation, approval digest) | doc requirement |
| V2.1.3 | L2 | Yes | Met | `docs/security/p2-4-tokens-audit-limits.md` rate-limit table; ADR-0013 quotas; ADR-0015 §8 | doc requirement |
| V2.2.1 | L1 | Yes | Met | Allowlists/ranges in domain validators (`artifacts.Validate`, `tickets.Attachment`, `storerelease`), strict DTOs | TestArtifactLimitsAndQuota; TestMalformedEventBatchesAreRefused; `tickets_test.go` TestAttachment |
| V2.2.2 | L1 | Yes | Met | Validation in Go domain/transport layer; FE only consumes API | TestArtifactLimitsAndQuota (direct REST calls) |
| V2.2.3 | L2 | Yes | Met | Target/runtime/schema compatibility checks in `domain/tenancy/deployments.go`, delivery check | `deployments_flow_test.go` TestUnprotectedChannelAndRollback; TestDeploymentScopeAndGenerationLimits |
| V2.3.1 | L1 | Yes | Met | Upload intent→verify state machine with DB triggers; approval before publish, generation+1 | TestArtifactDatabaseAndStorageGuards; TestDeploymentDatabaseGuards; `channel_approval_test.go` |
| V2.3.2 | L2 | Yes | Met | Quotas/limits in `domain/artifacts/artifacts.go`, `tickets.go`, delivery rate rules | TestArtifactLimitsAndQuota; `tickets_test.go` TestSupportTickets |
| V2.3.3 | L2 | Yes | Met | `platform/db/db.go` InTenantTx wraps each operation | `tenant_context_test.go` (forced rollback) |
| V2.3.4 | L2 | Yes | Met | Advisory locks / `FOR UPDATE` (`db/queries/data.sql`, `signing.sql`, `deployments.sql`) | `data_deployments_test.go` TestDataGenerationRace |
| V2.4.1 | L2 | Yes | Met | Valkey rate limits, fail-closed, fallback (`platform/ratelimit`, `transport/delivery/mount.go`) | `ratelimit_test.go` (4 tests); TestEventBatchesAreRateLimitedPerInstallation; `ratelimit/http_test.go` |

## V3 Web Frontend Security

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V3.2.1 | L1 | Yes | Met | BE `internal/platform/httpx/middleware.go` (CSP default-src 'none', nosniff on API); `objstore.go` PresignAttachment sets attachment disposition | `httpx/middleware_test.go` TestSecurityHeaders; `tests/integration/tickets_test.go` (download disposition prefix "attachment") |
| V3.2.2 | L1 | Yes | Met | React auto-escaping; no dangerouslySetInnerHTML/innerHTML sinks in FE src; Swagger page via html/template (`httpx/docs.go`) | `httpx/docs_test.go` TestDocsPageEscapesTitle (no FE-specific escaping test) |
| V3.3.1 † | L1 | Yes | Met | Session cookies `__Host-`; sidebar cookie SameSite=Lax and Secure on https | `cookie_test.go`; FE sidebar |
| V3.3.2 | L2 | Yes | Met | Customer cookie SameSite=Lax, staff Strict (`websession/surface.go`); sidebar UI cookie has no SameSite (browser default Lax, non-sensitive) | `cookie_test.go` TestStaffCookieIsStrictAndSeparate, TestCookiesAreHostOnlySecureHTTPOnly |
| V3.3.3 † | L2 | Yes | Met | `__Host-` session and login cookies | `cookie_test.go`, TestLoginCookieIsShortLivedLaxAndClearedOnCallback |
| V3.3.4 | L2 | Yes | Met | Session cookie HttpOnly, token only via Set-Cookie on callback (`websession/cookie.go`, `redirect.go`) | `cookie_test.go`; `tests/integration/signin_negative_test.go` TestSessionRPCRejectsMissingOrForgedCookie |
| V3.4.1 † | L1 | Yes | Met | HSTS 2 years with includeSubDomains on every host (Caddy, once) | `infra/deploy/check.sh` "api. sends HSTS"; `next-config.test.js`; ZAP baseline |
| V3.4.2 | L1 | Yes | Partial | No CORS headers emitted anywhere (same-origin /api proxy, Caddyfile, httpx) | none asserting absence of ACAO |
| V3.4.3 † | L2 | Yes | Partial | Production CSP: default-src self, script-src self + unsafe-inline + Paddle, object-src none, base-uri none, frame-ancestors none | `next-config.test.js`; ZAP; inline scripts still allowed (nonce needs dynamic rendering) |
| V3.4.4 | L2 | Yes | Met | nosniff in `httpx/middleware.go` and `src/config/next.js` | TestSecurityHeaders; next-config.test.js "sets baseline headers" |
| V3.4.5 † | L2 | Yes | Met | Referrer-Policy strict-origin-when-cross-origin | `next-config.test.js` "sends HSTS for subdomains too and a referrer policy" |
| V3.4.6 | L2 | Yes | Met | frame-ancestors 'none' in API, docs and FE CSPs | TestSecurityHeaders; TestDocsPageCSPAllowsOnlyItsOwnInlineScript; next-config.test.js |
| V3.5.1 | L1 | Yes | Met | Session RPC Origin must equal app origin (`websession/rpc.go`); Connect header required (`rpcx/rpcx.go`); SameSite | `signin_negative_test.go` TestSessionRPCRequiresTheAppOrigin; `staff_signin_test.go` TestStaffSessionRPCsRequireTheStaffOrigin |
| V3.5.2 | L1 | Yes | Met | `rpcx.go` guard: POST only, Connect JSON/proto content types, WithRequireConnectProtocolHeader | `rpcx/rpcx_test.go` TestGuardRejectsNonPost, TestGuardRejectsGRPCAndUnknownContentTypes |
| V3.5.3 | L1 | Yes | Met | All RPCs POST via `rpcx.go` guard; no GET idempotency in proto | `rpcx_test.go` TestGuardRejectsNonPost; `router_test.go` TestWrongMethodIsProblem405 |
| V3.5.4 | L2 | Yes | Met | Separate hosts app./admin./api./updates./www. (`infra/deploy/Caddyfile`, `docs/ops/ingress-map.md`) | `infra/deploy/check.sh` (staff ingress); `tests/integration/surface_isolation_test.go` TestSessionsDoNotCrossSurfaces |
| V3.5.5 | L2 | N/A | N/A | No postMessage listeners in app code; Paddle.js (`checkout/paddle-checkout.tsx`) handles its own frame messages | none |
| V3.7.1 | L2 | Yes | Met | Next.js/React only, no plugins; dependency scanning (`Makefile` security: govulncheck, osv-scanner) | `make security` in `.github/workflows/ci.yml` |
| V3.7.2 | L2 | Yes | Met | returnTo restricted (`domain/identity` SafeReturnTo); FE `checkout/return-path.ts`; external URLs only from backend (Paddle/S3) | `identity/returnto_test.go` TestSafeReturnTo; TestOpenRedirectIsNeutralised; `return-path.test.ts` |

## V4 API and Web Service

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V4.1.1 | L1 | Yes | Met | Explicit Content-Type on all writers (`problem.go`, `rest_response.go`, `docs.go` html with charset) | `transport/*/contract_test.go`; TestOpenAPIDocumentServedVerbatim |
| V4.1.2 † | L2 | Yes | Met | API hosts drop plain HTTP (no redirect) | `check.sh` "plain HTTP to api. is dropped" |
| V4.1.3 | L2 | Yes | Met | `platform/ratelimit/clientip.go` trusts XFF only from TRUSTED_PROXIES | `ratelimit/clientip_test.go` TestClientIP |
| V4.2.1 † | L2 | Yes | Met | Caddy refuses TE+CL | `check.sh` smuggling probe (400) |
| V4.3.1 | L2 | N/A | N/A | No GraphQL | - |
| V4.3.2 | L2 | N/A | N/A | No GraphQL | - |
| V4.4.1 | L1 | N/A | N/A | No WebSocket | - |
| V4.4.2 | L2 | N/A | N/A | No WebSocket | - |
| V4.4.3 | L2 | N/A | N/A | No WebSocket | - |
| V4.4.4 | L2 | N/A | N/A | No WebSocket | - |

## V5 File Handling

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V5.1.1 | L2 | Yes | Met | ADR-0013 (kinds, sizes, no unpacking, reject flow), ADR-0023 tickets, ADR-0028 §4 resources | doc requirement |
| V5.2.1 | L1 | Yes | Met | Size caps in `artifacts.go`/`tickets.go`; presigned PUT bound to exact length (`objstore.go`); 1 MiB body limit | TestArtifactLimitsAndQuota; TestSupportTickets ("over 10 MiB"); TestBodyLimit* |
| V5.2.2 | L1 | Yes | Met | Magic bytes + extension: `artifacts/content.go`, `artifacts/resource.go`, `tickets/content.go`, `tickets.Attachment` | `content_test.go` TestCheckAccepts/Rejects, FuzzCheck; `tickets_test.go` TestCheck |
| V5.2.3 | L2 | Yes | Partial | Uploaded archives never unpacked (ADR-0013 §1); gzip transport capped (Connect ReadMaxBytes, `httpx/capture.go` 16 MiB) | none |
| V5.3.1 | L1 | Yes | Met | Files in private S3 buckets, served as attachment via presigned URLs, never on app origin (`objstore.go`) | `tickets_test.go` TestSupportTickets (disposition) |
| V5.3.2 | L1 | Yes | Met | Keys from UUIDs/SHA-256 only (`artifacts.StagingKey/VerifiedKey`, `tickets.VerifiedKey`) | `artifacts_test.go` TestKeysAreTenantScoped |
| V5.4.1 | L2 | Yes | Met | File name validated (`tickets.Attachment`); `PresignAttachment` sets Content-Disposition | `tickets_test.go` TestAttachment ("../a.png"); TestSupportTickets |
| V5.4.2 | L2 | Yes | Met | `mime.FormatMediaType` (RFC 2231 encoding) in `objstore.go`; control chars rejected | TestAttachment; TestSupportTickets (prefix check only) |
| V5.4.3 | L2 | Yes | Gap | No antivirus scan; worker only checks magic bytes (`internal/worker/tickets.go`) | none |

## V6 Authentication

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V6.1.1 | L1 | Yes | Partial | docs/security/p2-4-tokens-audit-limits.md (auth rate limits, fail closed); infra/docker/keycloak/README.md (brute force, `permanentLockout: false`). Lockout/stuffing policy delegated to IdP (ADR-0003); production IdP to confirm | tests/integration/ratelimit_test.go TestSignInIsRateLimitedPerClient (docs themselves untested) |
| V6.1.2 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. No context-specific word list documented | none |
| V6.1.3 † | L2 | Yes | Met | Authentication pathways table | doc (`threat-model.md`) |
| V6.2.1 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local realms set no `passwordPolicy` | none |
| V6.2.2 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. PatchPilot has no password UI | none |
| V6.2.3 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.2.4 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local realms have no blocklist policy | none |
| V6.2.5 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local realms add no composition rules | none |
| V6.2.6 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Login form is IdP's (keycloak.v2 templates); FE has no password fields | none |
| V6.2.7 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.2.8 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.2.9 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.2.10 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local realms set no forced expiry | none |
| V6.2.11 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. No word list exists (see V6.1.2) | none |
| V6.2.12 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.3.1 | L1 | Yes | Partial | internal/platform/ratelimit (auth 20/min customer, 10/min staff, fail closed); password brute force delegated to IdP (ADR-0003); production IdP to confirm | tests/integration/ratelimit_test.go TestSignInIsRateLimitedPerClient, TestRateLimiterOutageFailsClosed |
| V6.3.2 | L1 | Yes | Met | No built-in app accounts; seeded IdP users local only; `local-dev-only` secrets refused outside dev (internal/platform/config/oidc.go); first admin via docs/ops/staff-bootstrap.sql | internal/platform/config/oidc_test.go TestLoadOIDC ("local secret in production"); tests/integration/staff_roles_test.go TestStaffRolesAreDistinctAndOnlyStaffAdminsGrantThem |
| V6.3.3 † | L2 | Yes | Met | Two-factor via IdP (amr); `OIDC_STEPUP_REQUIRE_2FA` required outside dev makes step-up actions need it; staff acr required | `stepup_test.go`, `config/oidc_test.go` TestLoadCustomerOIDCRequiresStepUpTwoFactorOutsideDevelopment, TestTwoFactorStatusFollowsWhatTheSignInProved (Keycloak) |
| V6.3.4 † | L2 | Yes | Met | Pathway inventory with strengths | doc (`threat-model.md`) |
| V6.4.1 | L1 | Yes | Partial | Initial passwords delegated to IdP (ADR-0003); production IdP to confirm. Org invitation tokens: 256-bit CSPRNG, hashed, 7-day TTL, single use (internal/domain/tenancy/invitations.go) | tests/integration/org_roles_test.go TestInvitationRules (reuse, expiry) |
| V6.4.2 | L1 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. PatchPilot has no hints or secret questions | none |
| V6.4.3 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local realms `resetPasswordAllowed: false` | none |
| V6.4.4 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. No MFA-recovery process documented | none |
| V6.5.1 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local staff realm `otpPolicyCodeReusable: false` | none |
| V6.5.2 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. PatchPilot stores no lookup secrets | none |
| V6.5.3 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.5.4 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.5.5 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. Local staff realm `otpPolicyPeriod: 30` | none |
| V6.6.1 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm. No SMS/phone OTP in local realms | none |
| V6.6.2 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.6.3 | L2 | Yes | Partial | delegated to IdP (ADR-0003); production IdP to confirm | none |
| V6.8.1 | L2 | Yes | Met | One issuer per surface; identities keyed `UNIQUE (issuer, subject)` (db/migrations/00002, 00003; db/queries/auth.sql UpsertIdentity), never email | tests/integration/idp_test.go TestRealmsHaveSeparateIssuers; surface_isolation_test.go TestSessionsDoNotCrossSurfaces |
| V6.8.2 † | L2 | Yes | Met | go-oidc signature check, algorithms pinned | `oidc_tokens_test.go` TestExchangeRejectsForgedSignature |
| V6.8.3 | L2 | N/A | N/A | OIDC only; no SAML anywhere (ADR-0003) | n/a |
| V6.8.4 | L2 | Yes | Met | `acr` required for staff; `auth_time` stored, step-up within 10 min; missing auth_time treated as stale (internal/domain/tenancy/deployments.go) | oidc_test.go TestRequiredACRIsRequestedAndEnforced, TestExchangeReadsAuthTime; signin_events_test.go TestStaffRoleChangesNeedRecentAuthentication; store_approval_test.go |

## V7 Session Management

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V7.1.1 | L2 | Yes | Partial | Limits documented: BE docs/security/p2-1-customer-signin.md (30 min/12 h), p2-2-staff-signin.md (15 min/8 h); no NIST 800-63B justification | none (doc) |
| V7.1.2 † | L2 | Yes | Met | Unlimited, individually revocable sessions (ADR-0003 amendment) | doc |
| V7.1.3 | L2 | Yes | Partial | ADR-0003 and p2-1/p2-2 notes document IdP realms; no logout or lifetime coordination with IdP documented | none |
| V7.2.1 | L1 | Yes | Met | Backend lookup per RPC: internal/transport/websession/rpc.go Interceptor -> identity.Service.Authenticate (GetActiveSession) | signin_negative_test.go TestSessionRPCRejectsMissingOrForgedCookie |
| V7.2.2 | L1 | Yes | Met | Opaque per-login token, internal/domain/identity/service.go completeLogin newSecret() | signin_flow_test.go TestEachSignInIssuesANewSession |
| V7.2.3 | L1 | Yes | Met | crypto/rand 256-bit, internal/domain/identity/secrets.go; UNIQUE token_hash in 00002_customer_auth.sql | secrets_test.go TestNewSecretIsLongAndUnique; TestOnlyHashesAreStored |
| V7.2.4 † | L1 | Yes | Met | A new sign-in or step-up revokes the session the browser held (`identity.Callback.Previous`) | TestSignInEndsThePreviousSession |
| V7.3.1 | L2 | Yes | Met | idle_expires_at checked in db/queries/auth.sql GetActiveSession; TouchSession slides; identity.go timeouts | TestExpiredOrRevokedSessionsAreRejected ("idle timeout"); staff_signin_test.go TestStaffSignInEndToEnd |
| V7.3.2 | L2 | Yes | Met | absolute_expires_at checked; TouchSession capped by LEAST(..., absolute_expires_at) | TestExpiredOrRevokedSessionsAreRejected ("absolute timeout"); TestStaffSignInEndToEnd |
| V7.4.1 | L1 | Yes | Met | Logout sets revoked_at (auth.sql RevokeSession), clears cookie; expiry checked server-side | signin_flow_test.go TestLogoutRevokesSessionAndClearsCookie; TestExpiredOrRevokedSessionsAreRejected |
| V7.4.2 † | L1 | Yes | Met | Back-channel logout (customer), staff kill switch `EndStaffSessions`, membership removal; `identity.Service.BackchannelLogout` | `signin_revocation_test.go` TestBackchannelLogoutEndsThePersonsSessions, TestStaffAdminEndsAnotherStaffMembersSessions; `logout_test.go` |
| V7.4.3 † | L2 | Yes | Met | Sign out everywhere (customer and staff RPC, Settings > Security) | TestLogoutEverywhereEndsEverySessionOfTheCaller; FE `account-security.test.tsx` |
| V7.4.4 | L2 | Yes | Partial | Sign out in FE src/customer/app/org-account-menu.tsx and src/admin/app/account-bar.tsx (admin-shell.tsx) | customer: src/customer/app/sidebar.test.tsx; admin: none |
| V7.4.5 † | L2 | Yes | Met | Staff admin ends another staff member's sessions, step-up, audited | TestStaffAdminEndsAnotherStaffMembersSessions; FE `staff-home.test.tsx` |
| V7.5.1 † | L2 | Yes | Partial | Factor and profile changes happen at the IdP; adding an authenticator reuses the live sign-in without a password (founder decision, ADR-0003 amendment) | `oidc` setup test asserts no forced sign-in |
| V7.5.2 † | L2 | Yes | Partial | Sign out everywhere ends all sessions (Settings > Security); no per-session list yet | TestLogoutEverywhereEndsEverySessionOfTheCaller |
| V7.6.1 | L2 | Yes | Partial | Staff app limits match realm; customer app absolute 12 h exceeds realm ssoSessionMaxLifespan 10 h; no RP-initiated or back-channel logout | none |
| V7.6.2 † | L2 | Yes | Met | Login state bound to the starting browser (`<cookie>_login`, Lax, 10 min) | TestCallbackFromAnotherBrowserIsRefused |

## V8 Authorization

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V8.1.1 | L1 | Yes | Met | BE `docs/security/p2-3-organizations.md`, ADR-0004, role matrix in `internal/domain/authz/authz.go` | doc; `authz_test.go` TestMatrixDeniesByDefault keeps the matrix honest |
| V8.1.2 † | L2 | Yes | Met | Field-level rules table | doc (`data-classification.md`) |
| V8.2.1 | L1 | Yes | Met | `authz.go` deny-by-default `Can`; `tenancy.Service.withMember` gate; scoped API tokens | TestMatrixDeniesByDefault; IT TestRolesLimitWhatMembersCanDo, TestDeploymentRolesScopesAndStaff, TestAPITokensAreScopedHashedExpiringAndRevocable |
| V8.2.2 | L1 | Yes | Met | Membership check, nested IDs looked up by org_id, forced RLS, composite FKs (ADR-0004) | IT TestTenantsCannotReachEachOthersResources, TestChildRowsAreIsolated, TestTenantCannotUpdateAnotherTenantByID |
| V8.2.3 | L2 | Yes | Partial | Store keys sealed and never returned; webhook secret shown as hint only; `CanAssign` guards owner role. No general field model | IT TestStoreAccessAndSavedKeys; TestOnlyOwnersAssignOwner |
| V8.3.1 | L1 | Yes | Met | Server-side gate in `internal/domain/tenancy` plus RLS; FE only hides controls | IT TestRolesLimitWhatMembersCanDo, TestSessionsDoNotCrossSurfaces, TestNoTenantContextSeesNothing |
| V8.4.1 | L2 | Yes | Met | `app.org_id` set per transaction, ENABLE+FORCE RLS on every tenant table (db/migrations), workers set context per job | IT TestEveryPublicTableForcesRLS, TestTenantContextDoesNotLeakAcrossPooledConnections, TestStoreTablesAreTenantScoped |

## V9 Self-contained Tokens

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V9.1.1 † | L1 | Yes | Met | go-oidc verifies ID and logout token signatures against JWKS | TestExchangeRejectsForgedSignature, TestVerifyLogoutTokenRejects |
| V9.1.2 † | L1 | Yes | Met | `SupportedSigningAlgs` RS256, PS256, ES256 in `identity/oidc.go` | TestExchangeRejectsHMACSignedToken |
| V9.1.3 | L1 | Yes | Met | JWKS only from https issuer discovery (config/oidc.go absoluteURL); DSSE keys only from trusted root by keyid | config/oidc_test.go TestLoadOIDC ("http issuer in production"); vectors_test.go ("verified against another tenant's root") |
| V9.2.1 † | L1 | Yes | Met | go-oidc expiry; logout tokens checked on iat window | TestExchangeRejectsExpiredToken, TestVerifyLogoutTokenRejects (old/future iat) |
| V9.2.2 | L2 | Yes | Met | DSSE `payloadType` checked per document kind; only ID token used for authn, IdP access token discarded, sessions are opaque | vectors_test.go ("root with content payload type", "content with root payload type"); oidc_test.go TestExchangeReturnsVerifiedClaimsAndSendsVerifier |
| V9.2.3 | L2 | Yes | Met | go-oidc `ClientID` audience check per surface; DSSE target/app binding | oidc_test.go TestExchangeRejectsWrongAudience; vectors_test.go ("for another app/runtime/channel") |
| V9.2.4 | L2 | Yes | Met | Separate IdP realms/clients per surface; DSSE separate root/content/deploy keys with target binding; App Store JWT carries `aud` | idp_test.go TestRealmsHaveSeparateIssuers; vectors_test.go ("signed by the deployment key"); internal/storeapi/appstore/jwt_test.go TestTokenClaimsAndSignature |

## V10 OAuth and OIDC

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V10.1.1 | L2 | Yes | Met | BFF: oidc.go Exchange keeps only id_token, drops access/refresh; browser gets HttpOnly cookie only; FE src/api/transport.ts same-origin | TestSessionCookieIsHostOnlySecureHttpOnlyLax; cookie_test.go; FE src/api/transport.test.ts |
| V10.1.2 † | L2 | Yes | Met | State bound to a host-only login cookie; callback refused without a match | TestCallbackFromAnotherBrowserIsRefused, TestLoginCookieIsShortLivedLaxAndClearedOnCallback |
| V10.2.1 † | L2 | Yes | Met | PKCE S256 + state bound to the browser | TestCallbackFromAnotherBrowserIsRefused |
| V10.2.2 | L2 | N/A | N/A | Each binary trusts exactly one issuer (config OIDC_ISSUER_URL, ADR-0003); no multi-AS client | n/a |
| V10.3.1 | L2 | N/A | N/A | Not an OAuth resource server; APIs accept opaque sessions and PatchPilot's own ppat_ tokens, not OAuth access tokens | n/a |
| V10.3.2 | L2 | N/A | N/A | Same: no OAuth access tokens accepted | n/a |
| V10.3.3 | L2 | N/A | N/A | Same: no OAuth access tokens accepted | n/a |
| V10.3.4 | L2 | N/A | N/A | Same; session step-up via auth_time is covered under V7/V6 | n/a |
| V10.4.1 | L1 | Yes | Partial | Delegated; local realm exact redirectUris (infra/docker/keycloak/*-realm.json) | idp_test.go TestForeignRedirectURIIsRefused (local Keycloak) |
| V10.4.2 | L1 | Yes | Partial | Delegated; Keycloak single-use codes, not asserted for production | none (code reuse at IdP untested) |
| V10.4.3 | L1 | Yes | Partial | Delegated; realm does not set accessCodeLifespan (Keycloak default) | none |
| V10.4.4 | L1 | Yes | Partial | Delegated; local realm implicit, direct-access, service-account grants off | idp_test.go TestPasswordGrantIsDisabled; TestAuthorizationErrorsComeBackToTheRegisteredCallback (implicit) |
| V10.4.5 | L1 | Yes | Partial | Delegated; confidential client and RP discards refresh tokens (oidc.go Exchange) | none |
| V10.4.6 | L2 | Yes | Partial | Delegated; realm pkce.code.challenge.method S256 | idp_test.go TestAuthorizationErrorsComeBackToTheRegisteredCallback (missing/plain PKCE) |
| V10.4.7 | L2 | Yes | Partial | Delegated; realm files do not configure client-registration policies | none |
| V10.4.8 | L2 | Yes | Partial | Delegated; ssoSessionMaxLifespan bounds refresh tokens locally; RP never uses them | none |
| V10.4.9 | L2 | Yes | Partial | Delegated; RP stores no refresh/access tokens to revoke | none |
| V10.4.10 | L2 | Yes | Partial | Delegated; publicClient false, client-secret sent on token request (oidc.go ready) | E2E sign-in tests (TestCustomerSignInEndToEnd) use the secret; no negative test |
| V10.4.11 | L2 | Yes | Partial | Delegated; RP requests only openid email profile (oidc.go ready) | none |
| V10.5.1 | L2 | Yes | Met | Nonce per flow, compared in oidc.go Exchange | oidc_test.go TestExchangeRejectsNonceMismatch |
| V10.5.2 | L2 | Yes | Met | Identity keyed by (issuer, subject): auth.sql UpsertIdentity, UNIQUE in 00002; subject not updatable | oidc_test.go TestExchangeReturnsVerifiedClaimsAndSendsVerifier; privileges_test.go (UPDATE subject refused) |
| V10.5.3 † | L2 | Yes | Met | go-oidc issuer check | `oidc_tokens_test.go` TestExchangeRejectsWrongIssuer |
| V10.5.4 | L2 | Yes | Met | prov.Verifier(&oidc.Config{ClientID}) checks aud | oidc_test.go TestExchangeRejectsWrongAudience |
| V10.5.5 | L2 | N/A | N/A | No back-channel logout endpoint; realms set frontchannelLogout false, no backchannel URL | n/a |
| V10.6.1 | L2 | Yes | Partial | Delegated; local realm refuses token and hybrid response types | idp_test.go TestAuthorizationErrorsComeBackToTheRegisteredCallback (implicit, hybrid) |
| V10.6.2 | L2 | Yes | Partial | Delegated; PatchPilot sends no RP-initiated logout | none |
| V10.7.1 | L2 | Yes | Partial | Delegated; first-party clients, realm consent not configured (Keycloak default off) | none |
| V10.7.2 | L2 | Yes | Partial | Delegated; no consent screen for first-party clients | none |
| V10.7.3 | L2 | Yes | Partial | Delegated; consent review at IdP account console | none |

## V11 Cryptography

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V11.1.1 | L2 | Yes | Partial | `docs/ops/key-rotation.md` (customer signing keys), `docs/ops/runbook.md` rotation table; sealing keys absent, no NIST 800-57 mapping | doc |
| V11.1.2 † | L2 | Yes | Met | Crypto inventory | doc (`crypto-inventory.md`) |
| V11.2.1 | L2 | Yes | Met | Go stdlib crypto only (`internal/signing`, `internal/platform/sealing`); SDKs use CryptoKit / java.security | `internal/signing` TestVectors, TestDataVectors; `make vectors` cross-language |
| V11.2.2 | L2 | Yes | Partial | DSSE payloadType and protocol v1 allow new algorithms; sealed values carry no key/algorithm version, no re-seal path | `webhooks/secret_test.go` TestSecretsSealedBeforeSealingMovedStillOpen (label stability only) |
| V11.2.3 | L2 | Yes | Partial | P-256, AES-256-GCM, SHA-256, HMAC-SHA256; Google Play service-account RSA-2048 (112-bit, provider-issued) accepted in `storeapi/play/credentials.go` | `signing_test.go` TestKeyPEMRoundTrip (P-256 only) |
| V11.3.1 | L1 | Yes | Met | Only AES-GCM (`sealing.go`); no ECB, no RSA encryption anywhere | `sealing_test.go` TestValuesAreBoundToRowLabelAndKey |
| V11.3.2 | L1 | Yes | Met | `cipher.NewGCMWithRandomNonce` over AES-256 in `sealing.go` | TestValuesAreBoundToRowLabelAndKey |
| V11.3.3 | L2 | Yes | Met | AES-GCM with row ID as AAD; update/data metadata in signed DSSE envelopes | TestValuesAreBoundToRowLabelAndKey, TestSecretsAreSealedPerEndpoint, TestVectors |
| V11.4.1 | L1 | Yes | Met | SHA-256 everywhere (signing, HKDF, HMAC, token hashes); no MD5/SHA-1 in non-test code | TestVectors; `webhooks/sign_test.go` TestSignatureVerifiesAndRefusesTamperingAndReplay |
| V11.4.2 | L2 | N/A | N/A | No passwords stored: sign-in is external OIDC IdP (ADR-0003) | n/a |
| V11.4.3 | L2 | Yes | Met | ECDSA P-256/SHA-256 signatures, SHA-256 artifact digests (ADR-0005) | TestVectors, TestDataVectors, FuzzParsers |
| V11.4.4 | L2 | N/A | N/A | No keys derived from passwords; sealing keys use HKDF from a 32+ char configured secret | n/a |
| V11.5.1 | L2 | Yes | Met | `crypto/rand` only (`identity/secrets.go`, `webhooks/secret.go`); no math/rand in non-test code | `identity/secrets_test.go` TestNewSecretIsLongAndUnique |
| V11.6.1 | L2 | Yes | Met | `signing/keys.go` ECDSA P-256 with crypto/rand; curve enforced on parse; DSSE PAE verify | TestKeyPEMRoundTrip, TestParseRootRejects, TestVectors |

## V12 Secure Communication

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V12.1.1 † | L1 | Yes | Met | Caddy `protocols tls1.2 tls1.3` | `check.sh` "TLS 1.1 refused" |
| V12.1.2 | L2 | Yes | Partial | Caddy default cipher suites (no explicit `tls` block) | none |
| V12.1.3 | L2 | N/A | N/A | No mTLS client-certificate authentication anywhere | none |
| V12.2.1 † | L1 | Yes | Met | HTTPS everywhere; app hosts redirect, API hosts refuse plain HTTP | `check.sh` |
| V12.2.2 | L1 | Yes | Partial | Let's Encrypt via `CADDY_GLOBAL_OPTIONS=email` in `infra/deploy/production.env.example` | none |
| V12.3.1 | L2 | Yes | Partial | Config refuses non-TLS DB/Valkey/S3 outside dev (`platform/config/config.go`, `valkey.go`, `storage.go`); compose Postgres/Valkey have no TLS; egress proxy HTTPS-only | `config_test.go` TestLoad; `valkey_test.go`; `storage_test.go`; check.sh "proxy refuses plain HTTP" |
| V12.3.2 | L2 | Yes | Partial | No InsecureSkipVerify in Go; DB sslmode=verify-full required; webhook client verifies TLS | none proving an untrusted cert is refused |
| V12.3.3 | L2 | Yes | Gap | Caddy->apps and Next->Go over plain HTTP on internal Docker networks/loopback (`infra/deploy/compose.yaml`, `Caddyfile`) | none |
| V12.3.4 | L2 | Yes | Partial | DB uses pinned `sslrootcert` CA (template only, open item); no internal HTTP TLS | none |

## V13 Configuration

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V13.1.1 | L2 | Yes | Met | `docs/adr/0024-egress-and-admin-ingress.md` outbound table, `docs/ops/ingress-map.md`, `egress-allowlist.txt`, webhook URLs documented | `infra/deploy/check.sh` (live, `make deploy-check`) |
| V13.2.1 | L2 | Yes | Partial | Per-service DB roles and S3 keys, but static passwords/keys; Valkey one shared `requirepass` (`compose.yaml`) | `tests/integration/privileges_test.go` (roles only) |
| V13.2.2 | L2 | Yes | Partial | DB roles least-privilege (db migrations, RLS); S3 scope documented in `production.env.example`; Valkey shared by all | `privileges_test.go` TestOtherRolesHaveNoTenantTableAccess, TestOnlyTheAdminRoleReachesTheStaffSchema |
| V13.2.3 | L2 | Yes | Met | Config refuses `local-dev-only` passwords outside dev (`config.go`, `valkey.go`, `storage.go`); compose `:?` required vars | `config_test.go` TestLoad; `valkey_test.go` TestLoadValkey; `storage_test.go` TestLoadStorage |
| V13.2.4 | L2 | Yes | Met | Squid allowlist `infra/deploy/egress/squid.conf` + `egress-allowlist.txt`; internal networks; webhook guard | `check.sh` egress section; `webhooks/guard_test.go` TestCheckURL, TestClientRefusesPrivateAddressesAtDial |
| V13.2.5 | L2 | Yes | Met | Same egress proxy allowlist; only edge+egress on `internet` network (`compose.yaml`) | `check.sh` "no direct route out", "proxy refuses a host off the allowlist" |
| V13.3.1 | L2 | Yes | Partial | Secrets via env file filled "from the secret store" (`production.env.example`); no vault integration; gitleaks in `make security` | `make security` (gitleaks) only |
| V13.3.2 | L2 | Yes | Partial | Each service gets only its own env secrets in `compose.yaml` (Paddle and webhook keys shared by two services) | none |
| V13.4.1 | L1 | Yes | Met | `.dockerignore` excludes `.git` in BE and FE; distroless image copies only the binary | `infra/docker/image-check.sh` (image contents/shell check) |
| V13.4.2 | L2 | Yes | Partial | FE image `NODE_ENV=production`; Go `-trimpath -s -w`; no pprof; `DEBUG_CAPTURE=full` stores bodies by default | none |
| V13.4.3 † | L2 | Yes | Met | No file server; no listing | `check.sh` "no directory listing under /_next/static/" |
| V13.4.4 † | L2 | Yes | Met | Edge answers TRACE/TRACK 405 | `check.sh` TRACE probes |
| V13.4.5 | L2 | Yes | Met | Caddy 404s /healthz /readyz; admin only on staff listener; public /docs intended for customer/delivery APIs | `check.sh` "health probe on the staff port", "admin RPC on api." |

## V14 Data Protection

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V14.1.1 † | L2 | Yes | Met | Data classification levels and tables | doc (`data-classification.md`) |
| V14.1.2 † | L2 | Yes | Met | Per-level protection rules | doc (`data-classification.md`) |
| V14.2.1 | L1 | Yes | Met | Bodies/headers only (delivery POST, bearer header); invitation token in URL fragment; query strings redacted in logs. OIDC code/state in query is protocol-inherent | `httpx` TestAccessLogOmitsQueryString; opslog TestQueryRedactsSecretParameters; FE `invitation-token.test.ts` |
| V14.2.2 | L2 | Yes | Met | `httpx/middleware.go` securityHeaders and delivery handlers set `Cache-Control: no-store` | `middleware_test.go` TestSecurityHeaders |
| V14.2.3 | L2 | Yes | Partial | No trackers in FE deps; browser errors go to own `/api/v1/client-errors` (`instrumentation-client.ts`); nothing asserts it | none |
| V14.2.4 | L2 | Yes | Partial | Sealing, RLS, log redaction, retention jobs (`internal/worker/ops.go`, `telemetry.go`, `webhooks.go`); retention jobs untested, not tied to classification | IT TestRequestsLogsAndCrashesAreKeptRedacted; opslog redact tests |
| V14.3.1 † | L1 | Yes | Met | Logout sends `Clear-Site-Data: "cache", "storage"` | `websession/rpc.go`; TestLogoutEverywhereEndsEverySessionOfTheCaller |
| V14.3.2 | L2 | Yes | Met | Every Go response `no-store`, reaching the browser through the Next /api proxy | TestSecurityHeaders |
| V14.3.3 | L2 | Yes | Partial | Invitation bearer token kept in sessionStorage until accepted/forgotten (`invitation-token.ts`); sidebar cookie is UI state | FE `invitation-token.test.ts` |

## V15 Secure Coding and Architecture

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V15.1.1 † | L1 | Yes | Met | Remediation time frames (2/7/30 days) | doc |
| V15.1.2 | L2 | Yes | Partial | BE `make sbom` CycloneDX per binary, uploaded by CI; FE (pnpm-lock) has no SBOM | CI `ci.yml` sbom step (BE only) |
| V15.1.3 † | L2 | Yes | Met | Resource-heavy operations table | doc (`threat-model.md`) |
| V15.2.1 † | L2 | Yes | Met | osv-scanner on `pnpm-lock.yaml` in FE CI; remediation time frames in `policy-and-licensing-review.md` | FE `.github/workflows/ci.yml` step; local run: no issues |
| V15.2.2 | L2 | Yes | Met | `httpx.BodyLimit`, `platform/ratelimit` per client/identity, fails closed; bounded telemetry batches | TestBodyLimit*, IT TestRPCsAreRateLimitedPerIdentity, TestRateLimiterOutageFailsClosed, TestTelemetryUnderLoad |
| V15.2.3 | L2 | Yes | Met | Distroless non-root images; health/readyz not routed by edge (`docs/ops/ingress-map.md`); test-only flags refused outside test | `config/webhooks_test.go` TestLoadWebhooks; `make image-check` |
| V15.3.1 | L2 | Yes | Partial | Explicit proto/OpenAPI response types; secrets never echoed; no systematic test that responses omit internal fields | IT TestStoreAccessAndSavedKeys |
| V15.3.2 | L2 | Yes | Partial | Webhook client refuses redirects (`webhooks/client.go`); store API, OIDC and Paddle clients follow redirects (egress allowlist limits hosts) | `guard_test.go` TestClientDoesNotFollowRedirects |
| V15.3.3 | L2 | Yes | Met | Typed proto/oapi DTOs; REST handlers use `DisallowUnknownFields` | IT events_ingest_test "unknown field", TestDeliveryIsolationAndLimits "unknown field" |
| V15.3.4 | L2 | Yes | Met | `ratelimit/clientip.go` trusts X-Forwarded-For only from TRUSTED_PROXIES, rightmost untrusted hop | `clientip_test.go` TestClientIP |
| V15.3.5 | L2 | Yes | Met | Go static types and strict decoding; FE TS `strict` + `noUncheckedIndexedAccess` (`config/tsconfig/base.json`) | IT events_ingest_test malformed cases; `signing` TestParseRootRejects |
| V15.3.6 | L2 | Yes | Partial | No deep merges; user-named keys go through `Object.fromEntries` (safe semantics) but no lint rule or test | none |
| V15.3.7 | L2 | Yes | Partial | RPC is POST bodies; few REST query params bound by oapi-codegen; duplicate-parameter behaviour untested | none |

## V16 Security Logging and Error Handling

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V16.1.1 † | L2 | Yes | Met | Log inventory in runbook | doc (`runbook.md`) |
| V16.2.1 | L2 | Yes | Met | ops.request_logs: service, request ID, path, status, actor, org, time (`platform/opslog`) | `tests/integration/opslog_test.go` TestRequestsLogsAndCrashesAreKeptRedacted |
| V16.2.2 † | L2 | Yes | Met | UTC and host time sync stated | doc (`runbook.md`) |
| V16.2.3 | L2 | Yes | Partial | Logs go to stdout + Postgres ops schema per ADR-0022 | none |
| V16.2.4 | L2 | Yes | Met | JSON slog handler (`platform/logging/logging.go`); structured ops tables | `logging_test.go` TestNewRedactsSensitiveKeys; `opslog/handler_test.go` |
| V16.2.5 | L2 | Yes | Met | Key-based redaction (`logging.go`), header allowlist and body/query masking (`opslog/redact.go`) | `opslog/redact_test.go`, `redact_store_test.go`; opslog_test.go (token, cookie not kept) |
| V16.3.1 † | L2 | Yes | Met | `security.api_token_rejected` events; sign-in events in auth.events | manual log check; signin events tests |
| V16.3.2 | L2 | Yes | Met | Denied outcomes audited (`tenancy/service.go` auditDenied, `staffroles/staffroles.go`) | `tickets_test.go` denied audit rows; `audit_views_test.go`; `support_grants_test.go` |
| V16.3.3 † | L2 | Yes | Met | `security.rate_limited` warn log per refusal | ratelimit tests (refusal path) |
| V16.3.4 | L2 | Yes | Partial | Panics/errors logged + ops.crashes (`httpx/middleware.go` recoverer); no explicit backend TLS-failure event | opslog_test.go (crash row); TestPanicReturnsGenericProblem |
| V16.4.1 | L2 | Yes | Partial | JSON encoding escapes control chars (slog JSON, jsonb columns) | none for CR/LF injection |
| V16.4.2 | L2 | Yes | Partial | Runtime roles insert-only on ops/auth tables, admin reads audited; stdout container logs unprotected; worker may delete | signin_events_test.go (DELETE auth.events denied); `privileges_test.go` TestTenancyTablesAreCustomerOnlyAndAuditIsAppendOnly |
| V16.4.3 | L2 | Yes | Gap | Logs stored in the same Postgres as the app (ADR-0022); no shipping to a separate system | none |
| V16.5.1 | L2 | Yes | Met | RFC 9457 generic problems (`httpx/problem.go`, recoverer); `rpcx` hides internal text; FE error screens do not show messages | TestPanicReturnsGenericProblem; `rpcx/envelope_test.go` TestInternalErrorsHideTheirText; TestInvalidRequestDoesNotEchoTheError |
| V16.5.2 | L2 | Yes | Met | Rate limiter fails closed; log sink drops instead of blocking; readiness hides internals | `ratelimit_test.go` TestRateLimiterOutageFailsClosed; `opslog/sink_test.go` TestSinkDropsInsteadOfBlocking; `health_test.go` |
| V16.5.3 | L2 | Yes | Met | Fail-closed on limiter/session errors (`websession/rpc.go` returns internal error, not pass) | TestRateLimiterOutageFailsClosed; `signin_negative_test.go` TestExpiredOrRevokedSessionsAreRejected |

## V17 WebRTC

| ID | L | Applies | Status | Control | Test |
|---|---|---|---|---|---|
| V17.1.1 | L2 | N/A | N/A | No WebRTC/TURN in BE or FE | none |
| V17.2.1 | L2 | N/A | N/A | No WebRTC media server | none |
| V17.2.2 | L2 | N/A | N/A | No WebRTC media server | none |
| V17.2.3 | L2 | N/A | N/A | No WebRTC media server | none |
| V17.2.4 | L2 | N/A | N/A | No WebRTC media server | none |
| V17.3.1 | L2 | N/A | N/A | No WebRTC signaling server | none |
| V17.3.2 | L2 | N/A | N/A | No WebRTC signaling server | none |

## Open gaps and partials (from the review, not yet fixed)

The three remaining gaps are accepted for the first single-host deployment and tracked as risks R16 to R18 in `docs/PROGRESS.md`: V5.4.3 (no malware scan of ticket attachments; forced downloads, 10 MiB, type allowlist), V12.3.3 (edge to app traffic is plain HTTP on a private bridge network on one host) and V16.4.3 (logs live in the application database; shipping them to a separate store waits for a log provider).

Severity is the reviewer's. Items fixed in P12 slice 1 are removed from this list.

- **V1.1.1 (Partial)**: decode-once holds because the frameworks do it, but no test shows double-encoded input stays encoded. Smallest fix: add a router test in `internal/platform/httpx/router_test.go` sending `%252e%252e` in a path param and asserting it reaches the handler still encoded.
- **V5.2.3 (Partial)**: by design the server never unpacks uploaded archives, and gzip bodies are capped, but nothing tests a gzip bomb. Smallest fix: add a test to `internal/platform/rpcx/rpcx_test.go` that sends a gzip request inflating past 1 MiB and expects ResourceExhausted.
- **V5.4.3 (Gap, medium, not high)**: customer ticket attachments (PDF, ZIP) go to staff without a malware scan. Staff accounts are privileged, so this is a phishing path to them. It is not rated high because downloads are forced as attachments, files are capped at 10 MiB and limited to an allowlist, and nothing is executed server-side. Smallest fix: add a ClamAV (clamd) scan call to `attachmentWorker.check` in `internal/worker/tickets.go` before `PutVerified`, rejecting on a detection, plus a test with the EICAR string.


There are no outright Gaps. Every Partial below says what is missing and gives the smallest fix.
- **V6.1.1**: No document covers credential stuffing defence and malicious-lockout prevention at the production IdP. Fix: add an "IdP brute force and lockout" section to docs/security/p2-1-customer-signin.md with the required IdP settings (temporary lockout, no permanent lockout), and make it an IdP selection criterion in ADR-0003.
- **V6.1.2 / V6.2.11**: No context-specific password word list exists. Fix: add the list (PatchPilot, patchpilot, product and role names) to docs/security/p2-1-customer-signin.md and require the IdP's blocklist to load it.
- **V6.2.1-V6.2.10, V6.2.12**: The password policy (length 8-64+, breached and top-3000 blocklist, no composition rules, no rotation, masking, paste allowed, no truncation) belongs to the IdP, and the local realms set no `passwordPolicy`. Fix: write the required policy into ADR-0003 as IdP acceptance criteria and set `passwordPolicy` (e.g. `length(15) and maxLength(128) and passwordBlacklist(...)`) in infra/docker/keycloak/*-realm.json.
- **V6.3.1**: PatchPilot rate-limits its own `/v1/auth/*` and that is tested, but password guessing happens at the IdP, which is not chosen yet. Fix: same as V6.1.1.
- **V6.4.1**: Invitation codes are compliant and tested. IdP-generated initial passwords have not been confirmed. Fix: add an IdP criterion in ADR-0003 (temporary passwords expire and must be changed on first use).
- **V6.4.2-V6.4.4**: Password reset, the ban on secret questions, and MFA-loss recovery all sit with the IdP, and no recovery process is documented. Fix: add a staff and customer MFA-recovery runbook to docs/ops/runbook.md (identity proofing at enrolment level, reset must not bypass MFA).
- **V6.5.1-V6.5.5**: TOTP and lookup-secret properties belong to the IdP. Only the local staff realm shows single use and a 30 s period. Fix: list these as production IdP acceptance criteria in ADR-0003.
- **V6.6.1-V6.6.3**: SMS and out-of-band codes would come from the IdP. None are configured locally, and none are ruled out for production. Fix: state in ADR-0003 that SMS/PSTN factors are disabled for staff and, if offered to customers, rate-limited and bound to the request.
- **V7.1.1 (Partial):** limits are documented but nothing justifies them against NIST 800-63B re-authentication rules. Fix: add a "Session lifetimes" paragraph with the NIST AAL mapping to BE docs/adr/0003-identity-and-staff-boundary.md.
- **V7.1.3 (Partial):** the IdP is documented, but nothing says how IdP and PatchPilot sessions are kept in step at logout or expiry. Fix: add a coordination section to docs/security/p2-1-customer-signin.md and p2-2-staff-signin.md.
- **V7.4.4 (Partial):** the staff console has a sign-out control, but no test covers it. Fix: add a sign-out assertion to FE src/admin/app/staff-home.test.tsx (or an admin-shell test).
- **V7.5.1 (Partial):** sensitive attributes can only be changed at the IdP, so the re-authentication rule belongs to the IdP. Delegated to IdP (ADR-0003); production IdP to confirm. Fix: record that requirement in the IdP selection criteria in ADR-0003.
- **V7.5.2 (Gap):** users cannot see or end their active sessions. Fix: add ListSessions and RevokeSession RPCs to the customer and admin SessionService protos, gated on recent auth_time, with a list in the account menu.
- **V7.6.1 (Partial):** the customer app's 12 h absolute limit is longer than the realm's 10 h SSO maximum, logout does not end the IdP session, and no test checks either. Fix: set customerTimeouts SessionAbsolute to at most the IdP maximum in internal/domain/identity/identity.go, and add RP-initiated logout (end_session_endpoint with id_token_hint) to websession Logout.
- **V10.4.1, V10.4.2, V10.4.3, V10.4.4, V10.4.5, V10.4.6, V10.4.7, V10.4.8, V10.4.9, V10.4.10, V10.4.11 (Partial):** these are authorization-server controls. Delegated to IdP (ADR-0003); production IdP to confirm. The local Keycloak tests cover redirect URIs, grants and PKCE only. Fix: add these items to the IdP acceptance checklist in ADR-0003. Set `accessCodeLifespan` and client-registration policies explicitly in infra/docker/keycloak/*-realm.json, and add a code-reuse test to tests/integration/idp_test.go.
- **V10.6.1, V10.6.2 (Partial):** these are OpenID Provider controls. Delegated to IdP (ADR-0003); production IdP to confirm. Fix: add them to the IdP checklist, and add RP-initiated logout with id_token_hint so the IdP can validate logout requests.
- **V10.7.1, V10.7.2, V10.7.3 (Partial):** consent belongs to the IdP. Delegated to IdP (ADR-0003); production IdP to confirm. Fix: state in ADR-0003 that consent is skipped for first-party clients and why.
- **V3.4.2 (Partial):** no CORS headers are sent, which is right, but nothing tests it. Fix: in `httpx/middleware_test.go` send a request with a foreign Origin and assert no `Access-Control-Allow-Origin`.
- **V3.4.3 (Gap):** the dashboard CSP has no `script-src`/`default-src`, and `base-uri` is 'self', not 'none'. This is the main XSS backstop for the staff console, and Paddle.js loads without SRI. Medium. Fix: in `patchpilot-FE/src/config/next.js` add `default-src 'self'; script-src 'self' https://cdn.paddle.com` (or nonces through a `proxy.ts`) and `base-uri 'none'`, and test it in `next-config.test.js`.
- **V12.1.1 / V12.1.2 (Partial):** TLS versions and ciphers come from Caddy defaults and nothing checks them. Fix: add a `testssl`/`openssl s_client -tls1_1` refusal probe to `infra/deploy/check.sh`, or pin `protocols tls1.2 tls1.3` in the Caddyfile.
- **V12.2.1 / V12.2.2 (Partial):** HTTPS redirect and publicly trusted certificates rely on Caddy defaults, untested. Fix: add a check to `check.sh` that `http://api.` gets a 308 to https, and add HSTS (above).
- **V12.3.1 (Partial):** config requires TLS to Postgres, Valkey and S3 outside dev, but the compose stack provides no Postgres or Valkey TLS, and `production.env.example` still uses `redis://`, which the config itself refuses. Fix: give Postgres and Valkey certificates in `infra/deploy/compose.yaml` and switch the template to `rediss://`.
- **V12.3.2 (Partial):** certificate validation is on by default, but no test shows an untrusted cert being refused. Fix: in `webhooks/guard_test.go` call a `httptest.NewTLSServer` without `RootCAs` and expect an x509 error.
- **V12.3.3 (Gap):** Caddy to the apps and Next to Go run over plain HTTP on internal Docker networks. Medium: a single host with internal-only networks limits the exposure. Fix: document an accepted risk in `docs/security/deploy-single-unit.md`, or enable Caddy-to-upstream TLS (`reverse_proxy https://...` with an internal CA) in `Caddyfile`.
- **V12.3.4 (Partial):** the DB CA pin is only a template value, and there is no internal HTTP TLS. Fix: same as V12.3.1/V12.3.3.
- **V13.2.1 (Partial):** backend credentials are static, and Valkey uses one password shared by every service. Fix: Valkey ACL users per service in `compose.yaml`; consider short-lived DB/S3 credentials later.
- **V13.2.2 (Partial):** the Valkey account is shared and full-privilege, and S3 scoping exists only in the docs. Fix: per-service Valkey ACLs limited to key prefixes in `compose.yaml`.
- **V13.3.1 (Partial):** secrets sit in a plain env file on the host with no vault. Fix: Docker/compose secrets or a vault-backed loader, documented in `docs/ops/deploy.md`.
- **V13.3.2 (Partial):** per-service secret scoping is untested. Fix: a `make deploy-config` check that each service only gets its own `*_S3_*`/DB vars.
- **V13.4.2 (Partial):** production builds look clean, but nothing checks it, and `DEBUG_CAPTURE` defaults to full body capture. Fix: default `DEBUG_CAPTURE=metadata` in production in the config loader and test it.
- **V16.2.3 (Partial):** log destinations are documented but not checked. Fix: covered by the inventory above.
- **V16.3.4 (Partial):** no explicit event for backend TLS failures. Fix: classify x509/TLS errors in the webhook/store clients and log them as security events.
- **V16.4.1 (Partial):** the JSON encoding covers injection, but nothing tests it. Fix: add a CR/LF injection test to `platform/logging/logging_test.go`.
- **V16.4.2 (Partial):** container stdout logs on the host are unprotected. Fix: document host log permissions and a forwarding driver in `docs/ops/deploy.md`.
- **V16.4.3 (Gap):** logs live in the application's own Postgres, so a breach of the app DB can also remove or alter the evidence (the worker can delete). Medium. Fix: ship stdout/audit logs to a separate sink (a compose logging driver to an external collector) per a new ADR amending ADR-0022.

No Critical or High gaps in this group.
- **V8.2.3 (Partial):** field restrictions exist ad hoc but nothing covers them generally. Fix: once V8.1.2 has its table, add one integration test per listed field to `tests/integration/org_roles_test.go`.
- **V11.1.1 (Partial):** `WEBHOOK_SECRET_KEY` and `STORE_CREDENTIAL_KEY` have no lifecycle or rotation steps, and the policy names no standard. Fix: add both to the rotation table in `docs/ops/runbook.md` and cite NIST SP 800-57 in `docs/ops/key-rotation.md`.
- **V11.2.2 (Partial):** sealed values carry no key version, so the sealing key can't be rotated without downtime or a manual re-seal. Fix: prefix a key-ID byte in `internal/platform/sealing/sealing.go`, accept old and new keys on Open, and add a re-seal worker job.
- **V11.2.3 (Partial):** Google Play service-account keys are RSA-2048 (about 112-bit). Google issues these, so the fix is to record this as an accepted exception in the crypto inventory.
- **V14.2.3 (Partial):** "no third-party trackers" isn't enforced. Fix: add a FE test or lint rule in `src/config/eslint.js` that bans analytics packages, and tighten CSP `connect-src` to `'self'` (plus Paddle) in `src/config/next.js`.
- **V14.2.4 (Partial):** retention deletion jobs have no tests. Fix: add integration tests for the `internal/worker/ops.go` and `telemetry.go` retention jobs (rows older than the window are deleted, newer rows stay).
- **V14.3.3 (Partial):** the invitation bearer token survives in sessionStorage until accept. Fix: call `forgetInvitationToken` on sign-out and on any accept failure in `src/customer/app/invitations/accept/accept-invitation-page.tsx`, or record this as an accepted short-lived exception.
- **V15.1.2 (Partial):** the FE has no SBOM. Fix: add a CycloneDX step for `pnpm-lock.yaml` to `patchpilot-FE/.github/workflows/ci.yml`.
- **V15.3.1 (Partial):** nothing systematically tests that responses carry only required fields. Fix: extend the contract tests (`internal/transport/*/contract_test.go`) to fail on undocumented response properties (`additionalProperties: false`).
- **V15.3.2 (Partial):** the App Store, Play, OIDC and Paddle HTTP clients follow redirects. Fix: set `CheckRedirect` to return `http.ErrUseLastResponse` in `internal/storeapi/appstore/client.go`, `internal/storeapi/play/client.go`, `internal/domain/identity/oidc.go` and `internal/domain/billing/paddle.go`.
- **V15.3.6 (Partial):** no prototype-pollution guard. Fix: add a lint rule to `src/config/eslint.js` that bans `__proto__` and `Object.assign` with parsed JSON, or use `Map` for user-keyed records in `flag-model.ts` and `revision-form.tsx`.
- **V15.3.7 (Partial):** duplicate query parameters are untested. Fix: add a test to `tests/integration/signin_negative_test.go` that sends duplicate `state`/`code` on the OIDC callback and expects a refusal.
