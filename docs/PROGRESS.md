# PatchPilot progress tracker

Status values: NOT STARTED, IN PROGRESS, BLOCKED, VERIFIED. VERIFIED needs recorded evidence and founder review.

## Milestones

| Milestone | Status | Depends on | Notes |
|---|---|---|---|
| P0 Discovery, architecture, policy, threat model | IN PROGRESS (documents written, awaiting founder review) | none | Gate needs review; see below |
| P1 Repository and secure local platform | NOT STARTED, BLOCKED on tooling | P0 approved | Go and a container runtime are not installed |
| P2 Identity, organizations, RBAC | NOT STARTED | P1 | Production IdP decision needed |
| P3 Apps, releases, compatibility, CLI | NOT STARTED | P2 | |
| P4 Artifact pipeline and signing | NOT STARTED | P3 | External review of ADR-0005 before implementation |
| P5 Deployments and delivery API | NOT STARTED | P4 | |
| P6 Bare React Native SDK, first real OTA | NOT STARTED | P4, P5, devices | Needs physical Android device and an online iPhone with a developer account |
| P7 Telemetry and release health | NOT STARTED | P5, P6 | |
| P8 Billing and usage metering | NOT STARTED | P2, P7, provider approval | Seller eligibility unconfirmed |
| P9 Staff app, customer workflows, integrations | NOT STARTED | P2–P8 | |
| P10 Native/KMP/Flutter data SDKs | NOT STARTED | P6 | Conditional |
| P11 Flutter code-push research | NOT STARTED | specialist + policy | Not an MVP dependency |
| P12 Hardening and launch | NOT STARTED | P1–P9 | Needs pentest and go-live approval |

## P0

Milestone: P0
Status: IN PROGRESS (all deliverables written; gate waits on founder review)
Owner: founder
Approved slice: P0 only, per the first-session prompt
Dependencies: none

Acceptance criteria:
- [x] Repository inspected: only `CLAUDE.md` and `IMPLEMENTATION_PLAN.md`, no commits, no existing code or dependencies.
- [x] Versions chosen from official sources and recorded (ADR-0002, ADR-0008, compatibility matrix).
- [x] Scope and capability matrix: no Expo, bare RN first, Flutter gated research, native/KMP data only (ADR-0001).
- [x] ADRs: modular Go backend and independent apps (0002), staff identity boundary (0003), Postgres RLS and scoped roles (0004), signing and deployment trust (0005), storage/queue/cache/analytics (0006), billing and privacy (0007), RN target line (0008).
- [x] Data flow and trust boundary diagram, threat register, declared limitations (`docs/security/threat-model.md`).
- [x] ASVS 5.0 L2 chapter map and plan section 12 test matrix (`docs/security/verification-matrix.md`).
- [x] Store policy tasks and license inventory (`docs/security/policy-and-licensing-review.md`).
- [x] Initial manifest/protocol spec and REST conventions (`docs/spec/`). OpenAPI YAML starts in P1 where it can be linted.
- [x] RN bundle-loading feasibility checked in RN 0.89.0 source; device availability recorded.
- [x] Local IdP chosen (Keycloak, two realms); production IdP left as a founder decision.
- [x] Tracker, risk register, prerequisites (this file).
- [ ] Founder architecture review of ADRs 0001–0008 and the threat model.
- [ ] Founder decisions listed below.
- [x] No paid or production infrastructure provisioned; no production code written.

Evidence/commands/results (2026-12-23):
- `ls -la`, `git status`: only two untracked files; `git log` reports no commits.
- Toolchain probe: `go`, `docker`, `psql`, `redis-server`, `sqlc`, `goose`, `govulncheck`, `staticcheck` not installed. Node 26.13.1, Xcode 27.0, JDK 17.0.17, Android SDK 35/36/37.0, Flutter 3.47.9 present.
- Devices: `adb devices` lists none; `xcrun xctrace list devices` shows three paired iPhones, all offline.
- Versions: `https://go.dev/dl/?mode=json` reports go1.27.5; `proxy.golang.org/<module>/@latest` for each Go module in ADR-0002; `npm view` for next, react, typescript, react-native, @tanstack/react-query, tailwindcss, @redocly/cli.
- RN source: fetched `DefaultReactHost.kt`, `RCTReactNativeFactory.h` and `package.json` at tag `v0.89.0` from `raw.githubusercontent.com/react/react-native`; confirmed `jsBundleFilePath` and `bundleURL` hooks and `hermes-compiler` 260318099.0.9.
- Doc checks: see "P0 verification" below.
- Git: repo-local identity set to the founder's personal account; remote `git@github.com-personal:sohantalukder/patchpilot.git` (SSH auth confirmed as `sohantalukder`).

Changed files: `README.md`, `docs/PROGRESS.md`, `docs/compatibility-matrix.md`, `docs/adr/` (ADR-0001 to ADR-0008), `docs/security/threat-model.md`, `docs/security/verification-matrix.md`, `docs/security/policy-and-licensing-review.md`, `docs/spec/update-protocol-v1.md`, `docs/spec/rest-api-v1.md`.

Security tests: none (no code in P0).

Known limitations and unresolved risks: see the risk register. ASVS mapping is chapter level only. The update protocol (ADR-0005) is a custom composition of standard primitives and needs external review. Licenses are expected values, not tool output. Mermaid diagram not rendered.

Decisions needing founder approval: see below.

Next proposed slice: P1 slice 1 (below), after review and prerequisites.

### P0 verification

| Check | Command | Result |
|---|---|---|
| Relative markdown links in docs resolve | throwaway shell script: extract relative link targets from every `docs/**/*.md`, test each path exists | Pass. One false positive (this table's own example text). |
| Backticked `docs/...` paths exist | `grep -rhoE` on backticked `docs/` paths, then `test -e` | Pass, except `docs/security/asvs-checklist.md`, which is planned for P1 |
| No prohibited claims | `grep -rniE 'unhackable\|production-ready\|is compliant\|certified' docs README.md` | Pass. Only hits are the rules that forbid those claims |
| Markdown lint, Mermaid render | not run (no linter installed) | Not verified |

## Risk register

| ID | Risk | Likelihood | Impact | Mitigation | Owner | Status |
|---|---|---|---|---|---|---|
| R1 | Stores reject apps using Hermes bytecode OTA, or policy changes | Medium | High | SP1–SP4 review before P6; attestation; no bypass claims | founder | Open |
| R2 | Custom protocol (ADR-0005) has a design flaw | Medium | Critical | Test vectors, fuzzing, external review before P6; prefer real TUF if clients exist | founder + reviewer | Open |
| R3 | RN bundle hooks change between minors | Medium | Medium | Support one pinned line; integration test per RN upgrade | founder | Open |
| R4 | No physical Android device; iPhones offline; Apple developer membership unconfirmed | High | High for P6 | Acquire devices before P6 | founder | Open |
| R5 | Go and container runtime missing locally | Certain | Blocks P1 | Install before P1 | founder | Open |
| R6 | Payment provider won't onboard a Bangladesh-based seller | Unknown | High for P8 | Confirm with Paddle early; alternatives in ADR-0007 | founder | Open |
| R7 | Solo founder bandwidth vs scope (plan estimates 4–8 months for RN MVP with a small team) | High | High | Strict milestone gates, narrow slices | founder | Open |
| R8 | Cross-tenant bug in a new route | Medium | Critical | Cross-tenant test required per route; RLS backstop | dev | Open |
| R9 | Service-held delegated deployment key misuse | Low | High | Scoped delegation, KMS logs, revocation (T13) | dev | Open |
| R10 | Trademark conflict on "PatchPilot" | Unknown | Medium | Trademark search before public launch | founder | Open |
| R11 | TypeScript 7 incompatible with Next.js 16.5 | Medium | Low | Check in P1, fall back to documented version | dev | Open |
| R12 | Local S3 emulator choice (MinIO status changed) | Medium | Low | Pick SeaweedFS or Garage in P1 | dev | Open |

## Decisions needing founder approval

1. Approve or amend ADRs 0001–0008, especially ADR-0005 (DSSE envelopes, ECDSA P-256, roles, generation rules) and ADR-0004 (PostgreSQL 18 rather than 19).
2. Production IdP (ADR-0003). Not needed until P2.
3. Container runtime for local dev: Docker Desktop (check its license terms for your situation), OrbStack, or Colima.
4. Local images: Redis 8 or Valkey; SeaweedFS or Garage for S3.
5. Payment provider path and seller eligibility (ADR-0007). Not needed until P8.
6. Test devices and Apple Developer Program membership (ADR-0008). Not needed until P6.
7. Whether an external reviewer looks at ADR-0005 before P4 starts.

## Local prerequisites for P1

- Go 1.27.5 (official installer or Homebrew).
- A container runtime with Compose (decision 3).
- Installed via `go install` after Go: sqlc v1.31.1, goose v3.30.2, govulncheck v1.11.0, staticcheck v0.8.2.
- Node 26 LTS and pnpm (present).

## P1 proposal (not started; needs approval)

Slice 1, Go platform skeleton:
- `go.mod` (go 1.27.5), `cmd/{customer-api,admin-api,delivery-api,worker,migrate}` with validated config (fail closed on missing values outside development), structured logging with redaction, request IDs, server timeouts, body limits, graceful shutdown, `/healthz` and `/readyz`.
- `infra/docker/compose.yaml`: PostgreSQL 18 and Redis-protocol server, local profile only.
- First Goose migration: roles from ADR-0004 and one tenant-scoped table (`organizations` plus a child table) with forced RLS.
- Tests: RLS isolation as `pp_customer_api` (tenant A can't see B; unset context sees nothing; context doesn't survive a pooled connection), config validation, health endpoints, import-boundary test.
- `Makefile` targets that actually run: `dev`, `migrate`, `test`, `lint`, `integration`, `security`.
- `.github/workflows/ci.yml` with pinned action SHAs running the P1 CI gates.

Slice 2: OpenAPI files with health operations, oapi-codegen 3.1 spike, Redocly lint, TS client generation. Slice 3: independent Next.js scaffolds (customer, admin, marketing, docs) with separate env schemas and same-origin `/api` proxy. Slice 4: Keycloak realms in compose, secret scanning, SCA, SBOM.

P1 gate (from the plan): reproducible local startup; Go binaries and customer/admin apps build separately; migrations succeed on a clean database; frontends never query the database; CI reports real results; no cross-surface routes.
