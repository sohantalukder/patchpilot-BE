# P12.1 security evidence review

Slice 1 of P12 (2026-12-26). What was reviewed, what changed, and what stays open.

## Reviews done

- **ASVS 5.0 L1 and L2, requirement by requirement** (`asvs-checklist.md`): 253 requirements checked against code and tests by five parallel read-only reviews, then verified by hand where a fix was made. After the fixes: 136 Met, 79 Partial, 3 Gap, 35 N/A. Most Partial rows are controls the production IdP owns (ADR-0003 now lists them as acceptance criteria).
- **Passive dynamic scan**: OWASP ZAP baseline on the four public hosts of the local deploy unit, 0 failures (`verification-matrix.md`, "Dynamic scan").
- **Live edge probes**: `infra/deploy/check.sh` grew from staff-ingress and egress checks to also cover HSTS, TRACE, plain HTTP on API hosts, TLS 1.1, request smuggling and directory listings. 0 failed.
- **Dependency scan of the frontend lockfile**: osv-scanner, no issues; now in frontend CI.
- **Client upgrade trust and key recovery**: re-read against the code. Devices trust only the root embedded at build time; a new root must be signed by the old root's threshold (`internal/signing`, vectors in `tests/crosslang`); rollback is a new higher generation; a lost or leaked root is recovered by a root rotation if the threshold survives, otherwise only by a new store release (declared in `threat-model.md` and `docs/ops/key-rotation.md`). No change. The external review of ADR-0005 and ADR-0014 (risk R2) is still outstanding and is in the pentest's first priority.

## Fixed in this slice

| Finding | Severity | Fix | Proof |
|---|---|---|---|
| Disabling a person at the IdP did not end their PatchPilot sessions; no kill switch | High | Back-channel logout on customer-api, sign out everywhere (both consoles), staff-admin ends another staff member's sessions | `tests/integration/signin_revocation_test.go`, `internal/domain/identity/logout_test.go` |
| Customers could approve production rollouts with a password only | High | Two-factor through the IdP, shown and turned on in Settings; `OIDC_STEPUP_REQUIRE_2FA` (required outside dev and test) makes every step-up action need it | `stepup_test.go`, `signin_twofactor_test.go` against Keycloak |
| Frontend CI scanned no dependencies | High | osv-scanner step | FE CI |
| Login CSRF: the callback was not bound to the browser that started it | Medium | Short-lived host-only Lax login cookie must match the state | `TestCallbackFromAnotherBrowserIsRefused` |
| A step-up left the older, lower-assurance session alive | Medium | A new sign-in revokes the session the browser held | `TestSignInEndsThePreviousSession` |
| ID token algorithms came from IdP discovery | Low | Pinned to RS256, PS256, ES256 | `oidc_tokens_test.go` |
| API hosts redirected plain HTTP, so a misconfigured CLI sent its token in clear first | Medium | Plain HTTP to api., updates., events. is dropped | `check.sh` |
| HSTS missing on API hosts, duplicated on apps; TRACE passed to the apps; TLS versions unpinned | Low | Caddy edge snippet | `check.sh`, ZAP |
| Dashboard CSP had no `default-src` or `script-src` | Medium | Production CSP restricts scripts, frames, connections, images and fonts; `unsafe-inline` scripts remain (nonces need dynamic rendering) | `next-config.test.js`, ZAP |
| Rejected API tokens and rate-limit hits left no security event | Low | `security.*` warn logs | log lines |
| Nothing stopped a server package from running commands | Low | archtest forbids `os/exec` in PatchPilot packages of server binaries (Google auth links it for external-account credentials, which the Play key parser refuses) | `archtest/exec_test.go`, mutation-checked |
| Missing documents: data classification, field rules, crypto inventory, auth pathways, heavy operations, remediation times, log inventory | Medium | Written | `data-classification.md`, `crypto-inventory.md`, `threat-model.md`, `policy-and-licensing-review.md`, `runbook.md` |
| Customers could sign in with a password alone | High | A second step on every customer sign-in: authenticator app, or an emailed 6-digit code (founder decision) | `email_code_test.go`, `signin_email_code_test.go` (real Keycloak and Mailpit), e2e 28/28 with every customer sign-in through the code |
| No sign-up, no password reset or account changes | n/a | Create an account (OIDC prompt=create), Forgot password, Settings > Account through the IdP | browser checks of each journey |
| Console lists capped silently (older rows invisible) or unbounded | Medium | Cursor pagination and search on every console list (founder requirement) | slice 1b |

## Open (accepted for the first single-host deployment)

- V5.4.3: no malware scan of ticket attachments (R17).
- V12.3.3: edge to app traffic is plain HTTP on the host's private bridge network (`deploy-single-unit.md`).
- V16.4.3: logs live in the application database (R16).
- V3.4.3: inline scripts are still allowed by the CSP.
- V7.5.2: people can end all their sessions but can't yet see each one.
- Sign-in with a password alone, for people who turn the emailed code off themselves (ADR-0003 3e, founder decision). Step-up actions still need a second factor.
- Sealing keys (`STORE_CREDENTIAL_KEY`, `WEBHOOK_SECRET_KEY`) have no key version, so rotation needs a re-seal; slice 4 adds it.
- The independent pentest (`pentest-scope.md`).
