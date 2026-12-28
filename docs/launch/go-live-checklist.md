# Go-live checklist

Last checked: 2026-12-28. Built from `docs/PROGRESS.md` (milestone table, risk register, "Decisions needing founder approval", the P12 section and its founder requests), IMPLEMENTATION_PLAN.md §P12 and `docs/security/p12-1-security-evidence.md`.

Nothing goes live until every row is done or the founder has accepted it in writing, and the founder has given the go-live approval (last row). "Done" needs an evidence link. A row marked open stays open until someone records the evidence.

Owner: founder means a decision, an account, money or a signature only the founder can give. Dev means work in the repositories.

## Founder items

| # | Item | Owner | Status | Covered by |
|---|---|---|---|---|
| F1 | Independent penetration test of the hosts, APIs, SDKs, CLI and supply chain; agree the test window and the tester | founder | Open | `docs/security/pentest-scope.md` |
| F2 | External review of the update and data signing design, ADR-0005 and ADR-0014 (risk R2). The pentest's first priority | founder | Open | ADR-0005, ADR-0014, `docs/security/pentest-scope.md` |
| F3 | Trademark search for "PatchPilot" before buying a domain or launching (risk R10) | founder | Open | `docs/security/policy-and-licensing-review.md` |
| F4 | Host and domain for the single unit, TLS, and how staff reach the private admin listener | founder | Open | ADR-0011, `docs/ops/deploy.md`, `docs/ops/ingress-map.md` |
| F5 | Production identity provider for the customer and staff realms; it owns most of the ASVS rows marked Partial | founder | Open | ADR-0003, `docs/security/asvs-checklist.md` |
| F6 | Cloudflare R2 account, buckets and API tokens for artifacts | founder | Open | ADR-0006, ADR-0013 |
| F7 | Backup bucket in a different account or provider, its write-and-list key, and the age key kept in two places | founder | Open | ADR-0032, `docs/ops/backup.md` |
| F8 | Paddle seller eligibility, payouts and fees for a Bangladesh-based business, then a live account (risk R6). Sandbox gate ran 2026-12-25 | founder | Open | ADR-0007, ADR-0019, `docs/ops/billing-paddle.md` |
| F9 | Review of prices and plan limits; version 1 plans are labelled pricing hypotheses | founder | Open | ADR-0019 |
| F10 | Resend account, API key and verified sending domain for sign-in codes and alert emails | founder | Open | ADR-0026 amendment, `infra/deploy/production.env.example` |
| F11 | Physical iPhone release test of the React Native SDK; needs a personal Apple Developer team (risk R4) | founder | Open | ADR-0008, `docs/security/p6-react-native-sdk.md` |
| F12 | Physical-phone telemetry run with the sample app (`embed --telemetry`, check, see it in Insights) | founder + dev | Open | PROGRESS, P7 |
| F13 | Play Console app with its first build uploaded by hand, a service account, an App Store Connect team key, then the real-store smoke test | founder + dev | Open | `docs/security/p10-1-store-adapters.md` (smoke test runbook), ADR-0031 |
| F14 | Publish the SDKs: Kotlin `patchpilot-data` and `patchpilot-store` to Maven Central (Central Portal sign-in), Swift in its own tagged repository, Flutter to pub.dev, both React Native packages to npm. React Native SDK 0.2.0 only after the server with migration 00038 is deployed | founder | Open | `docs/sdk/publishing.md`, `CHANGELOG-sdk.md`, `migration-notes.md` |
| F15 | Publish the dashboard RPC package 0.12.0 (or 0.13.0) to GitHub Packages; the frontend builds against a local tarball today | founder | Open | `CHANGELOG-sdk.md`, `.github/workflows/release-sdk.yml` |
| F16 | Legal review of the privacy notice, retention, subprocessors, terms of service and the disclosure policy's safe harbour | founder | Open | `privacy-draft.md`, `retention.md`, `subprocessors.md`, `security-disclosure.md`. No terms of service draft exists yet |
| F17 | Operator's legal entity and address for the privacy notice and Paddle | founder | Open | `privacy-draft.md` |
| F18 | `security@<domain>` mailbox; then `SECURITY_CONTACT` and `PUBLIC_SITE_ORIGIN` on the public-web service | founder + dev | Open | `security-disclosure.md` |
| F19 | Production secrets made outside the repository: `STORE_CREDENTIAL_KEY`, `WEBHOOK_SECRET_KEY`, `IDP_TOKEN_KEY`, database role passwords, OIDC client secrets | founder | Open | `infra/deploy/production.env.example`, `docs/ops/runbook.md` ("Rotating secrets") |
| F20 | Owner and incident contacts named in the on-call page | founder | Open | `docs/ops/on-call.md` |
| F21 | Accept or fix the open risks below for the pilot (R1, R15, R16, R17, R18 and the open ASVS items) | founder | Open | Risk register in `docs/PROGRESS.md` |
| F22 | Find 3 to 10 consenting pilot customers, agree small rollouts, and measure cost and reliability | founder | Open | IMPLEMENTATION_PLAN.md §P12 item 4 |
| F23 | Go-live approval, given after reviewing the evidence in this checklist | founder | Open | IMPLEMENTATION_PLAN.md §P12 gate |

## Engineering prerequisites

| # | Item | Owner | Status | Covered by |
|---|---|---|---|---|
| E1 | P12 slice 1, security evidence: ASVS 5.0 L2 checklist, ZAP baseline, edge probes, high findings fixed | dev | Done, gate review pending | `docs/security/p12-1-security-evidence.md`, `docs/security/verification-matrix.md` |
| E2 | Fix every critical and high finding from the pentest and the signing review | dev | Open (after F1, F2) | `docs/security/policy-and-licensing-review.md` (fix times) |
| E3 | P12 slice 2, backups and a restore drill | dev | Done on the dev stack (drill 2026-12-26: database matches manifest, 4,425 artifacts); first production restore check after F7 | ADR-0032, `docs/ops/backup.md` |
| E4 | P12 slice 3, metrics and alerts on a private listener, Prometheus and Alertmanager | dev | Done on the local unit: 13 targets up, 14 rules, Watchdog reaches Alertmanager, `/metrics` not public (`make deploy-check`, 2026-12-28); Slack and heartbeat delivery need F-items below | `docs/ops/monitoring.md` |
| E5 | P12 slice 4, outage drills, retention job checks, key rotation drill, hold and rollback drill, k6 load runs (risk R14) | dev | Done on a laptop VM (2026-12-28); re-run on the first real host before pilots | `docs/ops/drills.md`, `docs/ops/load.md` |
| E6 | Sealing keys rotate without a re-seal by hand (open item in the P12.1 evidence) | dev | Done: `_PREVIOUS` keys and the worker's reseal job, `TestSealingKeyRotation` | `docs/ops/key-rotation.md`, "Sealing keys" |
| E7 | P12 slice 5, host setup script, firewall, SSH hardening, backup timer, on-call checklist, drill schedule | dev | Done as far as a container can prove (`make host-check`: shellcheck, refusals, dry run); not yet run on a real VM (after F4) | `docs/ops/host-setup.md`, `docs/ops/on-call.md` |
| E8 | P12 slice 6, launch documents, `security.txt` and the disclosure page | dev | Done (drafts in `docs/launch/`, FE `/docs/security` and `/.well-known/security.txt`); gate review pending | this folder |
| E9 | Pass `SECURITY_CONTACT` and `PUBLIC_SITE_ORIGIN` to public-web in `infra/deploy/compose.yaml` and the production env example | dev | Done; the address itself is a founder item | `security-disclosure.md` |
| E10 | Decide on `X-Forwarded-For` in request logs: ADR-0022 says IP-free, the header allowlist keeps it | dev + founder | Open | `privacy-draft.md`, `internal/platform/opslog/redact.go` |
| E11 | Deploy the server with migration 00038 before React Native SDK 0.2.0 ships | dev | Open | `migration-notes.md` |
| E12 | Compile the React Native SDK 0.2.0 module wrappers in a React Native host app | dev | Open | PROGRESS, P12 insights slice 6 |
| E13 | R2 bucket lifecycle rule for staging and a lock or retention rule for verified objects | dev | Open (after F6) | ADR-0013 |
| E14 | Retention gaps: store rows, support tickets, Paddle webhook payloads; account and organization deletion | dev + founder | Open (after F16) | `retention.md` |
| E15 | Production settings: `OIDC_STEPUP_REQUIRE_2FA`, `EMAIL_CODE_REQUIRED=true`, `PADDLE_ENVIRONMENT`, egress allowlist with the exact IdP and R2 hosts | dev | Open (after F4 to F8, F10) | `infra/deploy/production.env.example`, ADR-0024 |
| E16 | Full check run on the release commit: `make lint`, `make test`, `make integration`, `make security`, `make vectors`, `make sdk-test`, `make sdk-data-test`; FE `pnpm run ci` and `pnpm e2e` | dev | Open | `docs/PROGRESS.md` |
| E17 | Rollback and containment drill schedule kept after launch | dev + founder | Schedule written; first human drill open | `docs/ops/on-call.md`, `docs/ops/drills.md` |
| E18 | Monitoring settings: `ALERT_SLACK_WEBHOOK_URL`, `ALERT_HEARTBEAT_URL` (an external heartbeat monitor), their hosts on the egress allowlist, `OPS_PASSWORD_HASH`; an external uptime check on `https://updates.<domain>/openapi.yaml` and `https://app.<domain>/` | dev + founder | Open (after F4) | `docs/ops/monitoring.md` |
| E19 | Certificates for the staff-only hosts (`admin.`, `prometheus.`, `alerts.`): public DNS records so HTTP-01 works, or a DNS challenge | dev + founder | Open (after F4) | `docs/ops/host-setup.md` |
| E20 | Re-run `make drills` and `make load` on the first real host, with the edge in front | dev | Open (after F4) | `docs/ops/drills.md`, `docs/ops/load.md` |

## Open risks and accepted items

| Item | State | Source |
|---|---|---|
| R1 Stores may reject Hermes bytecode OTA, or change policy | Open | PROGRESS risk register |
| R2 Design flaw in the custom signing protocol | Open until F2 | same |
| R3 React Native bundle hooks change between minors | Open | same |
| R4 Physical iPhone untested | Open until F11 | same |
| R6 Paddle may not onboard the seller | Open until F8 | same |
| R7 Solo founder bandwidth | Open | same |
| R8 Cross-tenant bug in a new route | Open; cross-tenant test per route | same |
| R9 Misuse of a service-held delegated deployment key | Open | same |
| R10 Trademark conflict | Open until F3 | same |
| R11 TypeScript 7 and Next.js | Open | same |
| R14 Telemetry volume in one PostgreSQL table | Open until E5 load runs | same |
| R15 Billing counts come from self-reported device events | Open; review before paid launch | same |
| R16 Logs and audit events live in the application database | Open | same |
| R17 Ticket attachments have no malware scan | Accepted | same |
| R18 Edge to app traffic is plain HTTP on the host's private network | Accepted | same |
| ASVS V3.4.3 Inline scripts allowed by the CSP | Open, accepted for the first single-host deployment | `docs/security/p12-1-security-evidence.md` |
| ASVS V7.5.2 People can end all sessions but can't list them | Same | same |
| Password-only sign-in for people who turn the emailed code off (founder decision); step-up still needs a second factor | Same | same |
| Sealing keys have no key version | Same, until E6 | same |
| No independent pentest | Same, until F1 | same |

## Known risks and limitations to tell pilot customers

Say these plainly in the pilot agreement and onboarding. Do not describe PatchPilot as secure, compliant, audited or production-ready beyond what this list supports, and offer no SLA.

- PatchPilot is a pilot service run by one person. There is no service level agreement and no on-call rota beyond the founder.
- No independent penetration test or external review of the signing design has been done yet.
- Over-the-air code updates work for bare React Native 0.89.x only. Flutter, native and KMP apps get signed config, flags and resources, not code. No native code is ever replaced, and nothing bypasses app store review.
- Stores may change their rules on interpreted code updates (risk R1). Customers stay responsible for following Apple's and Google's policies.
- iOS updates have been tested on the simulator only, not on a physical iPhone.
- The Google Play and App Store Connect integration has been tested against fakes only.
- Health detection is imperfect: an update that renders its first screen and breaks later stays installed until the customer withdraws it.
- Losing the root signing key means a new store release. PatchPilot cannot recover it.
- Billing counts depend on events from devices; a modified app can under-report or inflate them (risk R15).
- Everything runs on a single host. Backups are nightly, so up to a day of data can be lost in a host failure, and there is a restore time while the unit is rebuilt (the measured time comes from the E3 drill).
- Logs and crash reports stay in PatchPilot's own database for 14 and 90 days. Device events are kept 90 days.
- Support is by ticket in the console. There is no Discord or phone support.
- The SDKs are version 0.x; APIs may change before 1.0, with migration notes for each change.
- PatchPilot is a working name and may change.
