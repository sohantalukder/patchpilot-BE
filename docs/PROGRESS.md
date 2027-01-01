# PatchPilot progress tracker

Status values: NOT STARTED, IN PROGRESS, BLOCKED, VERIFIED. VERIFIED needs recorded evidence and founder review.

## Milestones

| Milestone | Status | Depends on | Notes |
|---|---|---|---|
| P0 Discovery, architecture, policy, threat model | VERIFIED (founder approved gate 2026-12-23) | none | ADRs 0001–0008 accepted |
| P1 Repository and secure local platform | VERIFIED (founder approved gate 2026-12-25) | P0 approved | FE CI never ran its checks before 2026-12-24 (`pnpm ci` bug, fixed) |
| P2 Identity, organizations, RBAC | VERIFIED (founder approved gate 2026-12-25) | P1 (founder decision) | Production IdP decision still open; local work uses Keycloak |
| P3 Apps, releases, compatibility, CLI | VERIFIED (founder approved gate 2026-12-25) | P2 (founder decision: started with P1/P2 gates open) | ADR-0012 |
| P4 Artifact pipeline and signing | VERIFIED (founder approved gate 2026-12-25) | P3 | ADR-0005 external review still required before P6 activation |
| P5 Deployments and delivery API | VERIFIED (founder approved gate 2026-12-25) | P4 | Customer-held deployment keys (CLI); no client is usable before P6 |
| P6 Bare React Native SDK, first real OTA | VERIFIED (founder approved gate 2026-12-25, physical iOS deferred) | P4, P5, devices | Physical iPhone test deferred to before any iOS customer launch (P12); needs a personal Apple team |
| P7 Telemetry and release health | VERIFIED (founder approved gate 2026-12-25) | P5, P6 | ADR-0017, ADR-0018; RPC 0.8.0 published; RN SDK 0.1.0 unpublished; physical-phone telemetry run still to do |
| P8 Billing and usage metering | VERIFIED (founder approved gate 2026-12-25) | P2, P7, provider approval | ADR-0019; Paddle sandbox gate run 2026-12-25; seller eligibility and payouts (R6) still open before any paid launch |
| P9 Staff app, customer workflows, integrations | VERIFIED (founder approved gate 2026-12-26) | P2–P8 | Slice plan below; email/Slack alert delivery needs a provider decision |
| P10 Native/KMP/Flutter data SDKs | VERIFIED (founder approved gate 2026-12-26) | P6 | Founder scope 2026-12-26: Kotlin, Swift, KMP, Flutter; config, flags, resources; store adapters deferred |
| P10.1 Store release adapters | VERIFIED (founder approved gate 2026-12-26; real-store smoke test pending credentials) | P10; a Google Play service account and an App Store Connect API key | Founder 2026-12-26: next phase. Deferred from P10: CLI uploads an .aab/.ipa to Google Play / App Store Connect, Android in-app updates, the Swift store link |
| P11 Flutter code updates (engine fork) | IN PROGRESS: P11.0 (founder started it 2026-12-30 and chose the engine-fork route) | specialist + policy | ADR-0037, `docs/plans/p11-flutter-engine-fork.md`; gate G0 waits on budgets, counsel, staffing and disk. Not an MVP dependency |
| P12 Hardening and launch | VERIFIED (founder approved gate 2026-12-30; external go-live items open) | P1–P9 | Pentest, legal reading, real-host drills and the physical iPhone test stay open in `docs/launch/go-live-checklist.md` |
| P13 Signed UI screens (Track B) | B0 VERIFIED (founder approved 2026-12-30); B1 to B3 DONE 2027-01-01 on emulators and simulators, awaiting review | P10 | ADR-0035 and its amendment: Kotlin and Swift parsers, Compose, SwiftUI and Flutter renderers, draft-time checks and the console preview, docs and the site's UI updates column. Open: founder and external security sign-off, physical phones, publishing (F14) |
| P14 App monitoring | A0 VERIFIED; A1 to A5, B1, U1 to U8, S1, S2, S5 to S11, S13 and B2 DONE by 2027-01-01 and pushed; S12 skipped (founder) | P7, P12 | Releases 1 and 2 plus the Sentry-parity phases (`docs/plans/sentry-parity.md`, `sentry-ui-parity.md`). Open: the phone scripts (A4, A5, S5, B2), caps vs disk, OAuth tracker integrations, iOS and Dart profiling, and the lawyer's reading before real users send data |

## P0

Milestone: P0
Status: VERIFIED. Founder approved the gate on 2026-12-23 and chose Colima, Homebrew install by Claude, Valkey and SeaweedFS.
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
- [x] Founder architecture review of ADRs 0001–0008 and the threat model (approved 2026-12-23).
- [x] Founder decisions needed for P1 (container runtime, install, local images). Later decisions remain open below.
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

## P1

Milestone: P1
Status: VERIFIED. All slices verified locally and in GitHub Actions; founder approved the gate on 2026-12-25.
Owner: founder
Approved slice: slice 1 from the P1 proposal (approved with the P0 gate)
Dependencies: P0 (VERIFIED)

Acceptance criteria (plan P1 gate and items):
- [x] Go module, five binaries (`customer-api`, `admin-api`, `delivery-api`, `worker`, `migrate`) with validated fail-closed config and `/healthz`, `/readyz`.
- [x] Compose: Postgres 18.7 and Valkey 9.2.2, images pinned by digest, loopback-only ports. Migration owner role and four runtime roles.
- [x] Structured redacted logs, server-generated request IDs, server timeouts, body limits, graceful shutdown.
- [x] Basic RLS tenant isolation schema and tests run as the real runtime roles.
- [x] Health probe tests; no default secrets accepted outside development/test.
- [x] Reproducible local startup for the Go side (`make dev`, `make migrate`, `make build`).
- [x] Migrations succeed on a clean database, including up/down/up.
- [x] Makefile targets run real commands: `dev`, `down`, `migrate`, `test`, `race`, `lint`, `security`, `build`, `integration`, `ci`.
- [x] CI workflow with pinned action SHAs, passes actionlint; GitHub Actions observed green in both repos on 2026-12-24 (see P2 gate status).
- [x] No cross-surface routes: `internal/archtest` `TestBinariesDoNotLinkOtherSurfaces` bars each binary from the other surfaces' transport, store and generated packages (passes 2026-12-24); live checks show a staff cookie is not a customer session and customer RPC paths are 404 on admin-api (P2.2).
- [x] Slice 2: OpenAPI contracts, lint, generated Go servers, contract tests, TS clients (now in `patchpilot-FE`). Evidence below.
- [x] Slice 3 (patchpilot-FE): pnpm + Turborepo workspace under `src/` with customer, admin and public Next.js apps and shared `api`, `ui`, `config` packages. Verified locally 2026-12-24 on branch `feat/p1-slice3-frontend` (not merged to `main` yet). Evidence below.
- [x] Slice 4a: local Keycloak realms, secret scanning, dependency scanning, SBOM. Evidence below.
- [x] Slice 4b: production container images (multi-stage, distroless, non-root), image scanning, hardened-runtime check and the per-service ingress map. Evidence below.

Evidence/commands/results (2026-12-23, macOS arm64, Go 1.27.5, Colima with Docker 29.5.2):
- Installed with Homebrew: go 1.27.5, colima 0.10.3, docker 29.10.2 CLI, docker-compose 5.8.1. With `go install`: sqlc v1.31.1, goose v3.30.2, govulncheck v1.11.0, staticcheck v0.8.2 (2026.2.2).
- `make lint`: gofmt clean, `go vet` clean, staticcheck no findings.
- `make race`: all packages pass (`cmd/migrate`, `internal/archtest`, `internal/platform/{config,httpx,logging}`).
- `make security`: "No vulnerabilities found."
- `make integration`: fresh `patchpilot_test`, migrations up, down, up all OK; 9 integration tests pass with `-race`.
- `make ci`: exit 0.
- Mutation check (each change applied to the scratch DB, suite re-run, change reverted):
  - customer role given BYPASSRLS: 5 tests fail, including all isolation subtests.
  - `organizations` set to NO FORCE RLS: `TestEveryPublicTableForcesRLS` fails.
  - DELETE granted on `audit_events`: `TestCustomerRoleCannotRewriteHistoryOrIDs` fails.
  - SELECT on `organizations` granted to admin role: `TestOtherRolesHaveNoTenantTableAccess` fails.
  - After revert: suite passes.
- Binary smoke test (bash script in session scratchpad): all four services return 200 on `/healthz` and `/readyz` under their own roles. Unknown route gives an RFC 9457 404 with a request ID. A 1 MiB + 1 byte POST gets 413. `nosniff`, `no-store` and CSP headers are present. SIGTERM gives a clean shutdown for all four. Logs contain no `local-dev-only` strings.
- Fail-closed: `APP_ENV=production` with a local URL exits 1 (`sslmode must be verify-full`); `migrate down` in production exits 1.
- actionlint v1.7.12 on `.github/workflows/ci.yml`: no findings.

Changed files: `go.mod`, `go.sum`, `cmd/{customer-api,admin-api,delivery-api,worker,migrate}/`, `internal/platform/{config,logging,httpx,db,service}/`, `internal/archtest/`, `db/migrations/`, `tests/integration/rls_test.go`, `infra/docker/compose.yaml`, `infra/docker/postgres/init.sql`, `Makefile`, `.env.example`, `.gitignore`, `.github/workflows/ci.yml`, `README.md`, `docs/security/p1-platform-baseline.md`, `docs/security/verification-matrix.md`, `docs/adr/*` (status Accepted; ADR-0006 records Valkey, SeaweedFS, Colima), this file.

Security tests: see `docs/security/p1-platform-baseline.md` for the control-to-test map.

Known limitations and unresolved risks:
- No authentication or authorization exists yet. Every endpoint is health only (P2).
- `organizations` and `audit_events` are minimal; P2 adds memberships, identities and actor columns. Composite tenant FKs start with the first non-org parent table (P3).
- Local Postgres runs without TLS on loopback. Non-development config refuses anything below `verify-full`, but that path is unit-tested only, never run against a TLS server.
- The worker serves health only; River and jobs come in a later slice.
- `/readyz` is unauthenticated (only reports ready/not ready). Before deployment it should be reachable only from the platform's health checker.
- Database pool size and timeouts (10 conns, 5 s statements) are guesses, not measurements.
- CI has not run on GitHub yet.

Decisions needing founder approval: none for slice 2. Production IdP is still needed before P2.

### P1 slice 2: REST contracts and generated code (2026-12-23)

Founder decisions during this slice: keep code and tests split by responsibility (no single large files); move all frontends to a separate repository, `patchpilot-FE`, and rename this one `patchpilot-BE` (ADR-0009).

Delivered:
- `api/customer.v1.yaml`, `api/admin.v1.yaml`, `api/delivery.v1.yaml`: OpenAPI 3.1.0, health operations, RFC 9457 `Problem` schema, explicit `security: []`.
- OpenAPI 3.1 spike: oapi-codegen v2.9.0 parses 3.1 and its output compiles. It maps `const` to `any`, so contracts use one-value `enum`s. Decision: stay on 3.1.0.
- `internal/transport/{customer,admin,delivery}`: generated chi servers (`go tool oapi-codegen`, pinned in `go.mod`); each binary mounts only its own surface. `httpx.Health` implements every surface's generated interface.
- `internal/contracttest`: per surface, served routes must equal documented operations, and real responses (dependency up and down) must validate against the contract with kin-openapi.
- `httpx` split into `router.go`, `middleware.go`, `problem.go`, `requestid.go`, `health.go`, `server.go`, with one test file each plus `helpers_test.go`. Integration tests split into `setup_test.go`, `roles_test.go`, `privileges_test.go`, `rls_test.go`, `tenant_context_test.go`.
- Makefile: `node-deps`, `generate`, `check-generated`, `api-lint`; CI runs them.
- TypeScript clients (openapi-typescript 7.13.0, openapi-fetch 0.17.0, TypeScript 5.9.3) moved to `patchpilot-FE` with a contract sync script.

Evidence (local):
- `make api-lint`: clean under recommended-strict; 6 health-probe `operation-4xx-response` findings ignored in `api/.redocly.lint-ignore.yaml` with the reason. A contract missing `operationId` and `security` fails with exit 2.
- `make lint race security build integration`: all exit 0. govulncheck: no vulnerabilities (now including kin-openapi v0.153.0).
- `make generate` run twice gives byte-identical generated files.
- Mutation checks, each reverted:
  - Liveness returns an undocumented status value: contract test fails.
  - Error `code` violates the documented pattern: contract test fails.
  - Undocumented route mounted: contract test fails (served vs documented differ).
  - `customer-api` imports admin transport: archtest fails.
  - TS client: an undocumented path made valid in the generated types makes `@ts-expect-error` unused, so typecheck fails.
- Binary smoke test: all four services 200 on `/healthz` and `/readyz` with routes now served from generated code; 404/413/headers unchanged.
- actionlint v1.7.12: no findings.

Limitations: `contracttest` only exercises parameterless GET operations (marked `shortcut:` in code; extend in P2). The three contracts duplicate the `Problem`, `Liveness` and `Readiness` schemas; contract tests check each against behaviour, but nothing checks they stay identical to each other. `check-generated` reads `git status`, so it only means something on a clean checkout (CI). kin-openapi resolves to v0.153.0 (oapi-codegen's requirement), one minor behind latest.

### P1 slice 2b: hybrid REST + Connect RPC (2026-12-23)

Founder decisions: no contract copying between repos; hybrid API with Connect RPC for the dashboards and REST with Swagger for the CLI/CI, devices and webhooks; the TS RPC client ships as a GitHub Packages npm package (ADR-0010). CLAUDE.md's API line was updated to match.

Delivered:
- `proto/patchpilot/common/v1/status.proto` (`StatusService.GetStatus`), `buf.yaml` (STANDARD lint), `buf.gen.yaml` with local plugins only: `protoc-gen-go` v1.36.12 and `protoc-gen-connect-go` v1.21.1 pinned as `tool` lines in `go.mod`; `protoc-gen-es` 2.17.0 pinned in `sdk/ts`. buf CLI v1.76.0.
- `internal/platform/rpcx`: Connect handler options (1 MiB read cap, `Connect-Protocol-Version` required) and a guard admitting only Connect unary over POST (gRPC and gRPC-Web get 415, other methods 405).
- `internal/transport/status`: `StatusService` on customer-api and admin-api; returns `ready=false`, never internal error text, when the database is down. The delivery API never mounts RPC, and archtest enforces it (no `connectrpc.com`, `internal/gen`, `rpcx` or `transport/status` in its dependency graph).
- Each REST surface serves `/openapi.yaml` (verbatim from `api/`, embedded) and Swagger UI at `/docs`. Swagger UI 5.36.0 loads from jsDelivr with SRI and a page CSP that allows only the hashed init script.
- Each transport package has a `Mount` used by both the binary and its contract test, so tests cover exactly what ships.
- `sdk/ts`: `@sohantalukder/patchpilot-rpc` 0.1.0, ESM plus `.d.ts`, one subpath export per proto package (`/common/v1`); `.github/workflows/release-sdk.yml` publishes to GitHub Packages on `sdk-vX.Y.Z` tags after checking that the tag matches the version and the generated code is fresh.
- Makefile: `proto-lint`, `sdk`; `generate` also runs `buf generate`; `check-generated` covers `internal/gen` and `sdk/ts/src/gen`.

Evidence (local):
- `make node-deps lint race security build api-lint proto-lint sdk integration`: all exit 0. govulncheck: no vulnerabilities.
- `make generate` twice: 6 generated files byte-identical.
- actionlint v1.7.12 on `ci.yml` and `release-sdk.yml`: no findings.
- End to end against the running binaries, using the SDK packed by `npm pack` and installed with `@connectrpc/connect-web` 2.4.2 in a throwaway Node consumer:
  - consumer typechecks;
  - customer-api and admin-api answer `ready=true`;
  - delivery-api answers `unimplemented`;
  - gRPC content type gets 415;
  - all three serve `/openapi.yaml` (`application/yaml`) and `/docs` (200, page CSP present on GET).
- Mutation checks, each reverted:
  - dropping the `Connect-Protocol-Version` requirement fails `TestRequestWithoutConnectProtocolHeaderIsRefused`;
  - removing the protocol guard fails `TestGRPCProtocolIsRefused`;
  - mounting RPC on delivery fails archtest.

Limitations:
- The SDK is not published yet. That needs a pushed `sdk-v0.1.0` tag, and installs in patchpilot-FE need a `read:packages` token.
- Swagger UI has not been opened in a real browser; SRI hashes and the CSP script hash are checked by tests and by computing them from the CDN files.
- `/docs` and `/openapi.yaml` are served in every environment. That's fine for the customer and delivery contracts (public API docs) and the admin one (private ingress), but revisit before launch.
- `buf breaking` starts once the first proto is on `main` (P2).
- HEAD requests to GET routes return 405.

SDK publish: tag `sdk-v0.1.0` pushed 2026-12-23 with founder approval. Whether the release workflow published it is not yet verified, because reading GitHub Packages needs the token.

### P1 slice 3 verification (2026-12-24)

`~/.npmrc` now has the `npm.pkg.github.com` token, so `@sohantalukder/patchpilot-rpc` installs. Node 26.13.1, pnpm 12.30.1.
- `pnpm install --frozen-lockfile`: lockfile passes supply-chain policies, 427 packages.
- `pnpm run ci` (turbo lint, typecheck, test, build): 17/17 tasks successful, exit 0. Note: `pnpm ci` is pnpm's built-in clean install, not the script; use `pnpm run ci`.
- Live stack (`make dev`, `make run-customer`, `make run-admin`, `pnpm dev`):
  - `StatusService.GetStatus` through the customer (:3000) and admin (:3001) `/api` proxies: 200 `{"ready":true}`. Without `Connect-Protocol-Version` it gets 400.
  - customer `SessionService.GetMe` with no session: 401 `unauthenticated`; with no Origin header: 403.
  - public site (:3002): page 200, `/api` 404 (no API proxy).
- Not verified: the FE GitHub Actions run (no `gh` login here; anonymous API rate-limited), and whether the `NPM_TOKEN` repo secret exists.

### P1 slice 4a: local IdP and supply-chain checks (2026-12-23)

Delivered:
- Keycloak 26.8.4 (pinned by digest) in the local compose stack on `127.0.0.1:58080`, with two realms imported on every start (`infra/docker/keycloak/`):
  - `patchpilot-customer` and `patchpilot-staff`: separate issuers, clients and users;
  - confidential clients requiring PKCE S256, authorization code flow only, exactly one redirect URI each;
  - brute-force protection;
  - staff sessions 15 min idle / 8 h max, and staff must set up TOTP;
  - dev users and secrets contain `local-dev-only`.
- `make security` now runs govulncheck, osv-scanner v2.8.1 (Go module plus both npm lockfiles) and gitleaks v8.30.1 over the full git history. CI checks out the full history for it.
- `make sbom`: cyclonedx-gomod v1.12.0 writes a CycloneDX 1.6 SBOM per binary to `bin/sbom/`; CI uploads them as a 90-day artifact (`actions/upload-artifact` v7.0.2, pinned SHA).
- `tests/integration/idp_test.go`:
  - realms have distinct issuers;
  - a valid code+PKCE request reaches the login page;
  - the customer client doesn't exist in the staff realm;
  - a foreign redirect URI gets 400;
  - missing PKCE, plain PKCE, implicit and hybrid flows are refused back to the registered callback;
  - the password grant gets `unauthorized_client` and no token.

Evidence (local):
- `make lint race security build sbom api-lint proto-lint sdk integration`: all exit 0.
  - govulncheck: no vulnerabilities.
  - osv-scanner: no issues (24 Go, 1 + 8 npm packages).
  - gitleaks: no leaks in 22 commits.
  - 5 SBOMs written.
- gitleaks positive control: a planted fake GitHub token in a scratch folder makes it exit 1.
- Mutation check: a customer realm with the password grant on, wildcard redirect and no PKCE requirement (Keycloak recreated with it) fails 5 IdP tests; after restoring, all pass.
- actionlint v1.7.12: no findings.

Limitations:
- The Go services don't use Keycloak yet; OIDC login, sessions and the `amr`/`acr` check come in P2.
- Staff MFA locally is TOTP. ADR-0003 asks for passkeys in production; that's an IdP configuration task in P2.
- Keycloak runs in dev mode (in-memory, no TLS) on loopback only.
- The repository has no LICENSE file, so the SBOM's own-module license is empty; licensing is a founder decision.
- osv-scanner v2.8.1 was released one day before adoption.

### P1 slice 4b: production images and ingress map (2026-12-23)

Delivered:
- `infra/docker/Dockerfile`: one multi-stage build for every binary (`--build-arg BINARY=...`).
  - Build stage: `golang:1.27.5` pinned by digest, static `-trimpath` build, BuildKit caches.
  - Runtime: `gcr.io/distroless/static-debian13:nonroot` pinned by digest, user 65532, no shell, `HTTP_ADDR=:<port>`.
  - `.dockerignore` keeps docs, infra, SDK, git and `node_modules` out of the build context.
- Makefile:
  - `images` builds `patchpilot/<binary>:dev`;
  - `image-scan` runs osv-scanner on each image;
  - `image-check` runs `infra/docker/image-check.sh`.
  - All three are part of `make ci`, and CI runs them after integration.
- `infra/docker/image-check.sh`: each service image must
  - run as 65532:65532;
  - contain no shell binary anywhere in its filesystem;
  - start with `--read-only --cap-drop ALL --security-opt no-new-privileges` on the compose network, with its own database role;
  - return 200 on `/healthz` and `/readyz`.

  `migrate` must run `status` under the same restrictions.
- `docs/ops/ingress-map.md`: per-service hostnames, exposure, paths each edge may forward, and paths it must never forward (health probes, admin and RPC on device hosts), plus TLS, runtime and environment rules.
- Local tooling: `docker-buildx` v0.39.1 (Homebrew).

Evidence (local):
- `make ci`: exit 0 (lint, race, security, build, SBOM, OpenAPI and proto lint, generated-code check, SDK, integration, images, image-scan, image-check).
- `image-check`: all 4 services serve `/healthz` and `/readyz` 200 under the hardened runtime; `migrate status` succeeds.
- `image-scan`: no issues found for all 5 images.
- Mutation checks:
  - an image built to run as root fails `image-check`;
  - an image on distroless `debug-nonroot` (shell at `/busybox/sh`) slipped past the first version of the check, which only tried `/bin/sh`. The check now lists the whole image filesystem, and the shell image fails it;
  - scanner positive control: osv-scanner exits 1 on end-of-life `alpine:3.10` (1 critical, `apk-tools`).
- actionlint v1.7.12: no findings.

Limitations:
- Images are built locally and in CI but not pushed to any registry, signed or given provenance attestations; that needs a registry decision and arrives with deployment (P12).
- The ingress map is a design document: no edge, IAP or DNS exists, and CPU and memory limits are not set yet.
- Images use the `dev` tag; release tagging (git SHA plus version) is not defined yet.

Next proposed steps:
1. Founder adds the GitHub Packages token, then I verify slice 3 (`pnpm install`, `pnpm ci`, run the apps against the APIs) and merge `feat/p1-slice3-frontend`.
2. Observe green GitHub Actions runs for both repos.
3. P1 gate review with the founder.
4. P2 (identity, organizations, RBAC) after the production IdP decision.

## P2

Milestone: P2
Status: VERIFIED. P2.1–P2.5 implemented and verified locally, GitHub Actions green in both repos; founder approved the gate on 2026-12-25.
Owner: founder

Founder decision, 2026-12-23: start P2 before the P1 gate is met. Open P1 items are unchanged and still required:
- ~~slice 3 frontend verification~~ done 2026-12-24;
- a green GitHub Actions run for both repos;
- the P1 gate review.

Slices:
- [x] P2.1 customer sign-in: OIDC code+PKCE, server-side sessions, logout, `SessionService.GetMe`, CSRF/Origin defence.
- [x] P2.2 staff sign-in: staff realm with a second factor, `staff` schema, required `acr`, strict staff cookie, no session crosses surfaces.
- [x] P2.3 organizations, memberships, invitations, roles, one authorization gate, cross-tenant tests per route, staff roles and offline staff-admin bootstrap.
- [x] P2.4 scoped API tokens with a REST read, sign-in audit events, Valkey rate limits (fail closed), staff step-up.
- [x] P2.5 frontend sign-in and onboarding screens (patchpilot-FE), split per `docs/security/p2-5-frontend-onboarding.md`:
  - [x] P2.5a customer sign-in, identity, sign-out, list and create organizations.
  - [x] P2.5b organization settings (rename), members, roles, invitations (including accept by link).
  - [x] P2.5c API tokens.
  - [x] P2.5d staff sign-in and staff roles.

P2 gate (plan): create/join org; two real tenants deny access to each other's nested resources; customer token cannot hit admin; support cannot impersonate; revoked sessions and CSRF tests pass.

### P2.1: customer sign-in (2026-12-23)

Design and threat mapping: `docs/security/p2-1-customer-signin.md`.

Delivered:
- Migration `00002_customer_auth.sql`: schema `auth` (identities keyed by issuer+subject, single-use login flows, sessions) granted only to `pp_customer_api`, with column-level UPDATE grants. Only SHA-256 hashes of state values and session tokens are stored.
- sqlc introduced (`sqlc.yaml`, `db/queries/auth.sql` to `internal/store/authstore`). Every expiry is computed and compared with the database clock. A login flow is consumed by a single `DELETE ... RETURNING`.
- `internal/domain/identity`:
  - `Service`: StartLogin, CompleteLogin, Authenticate with sliding idle expiry, Logout;
  - `OIDCProvider` on go-oidc v3.22.0 and x/oauth2 v0.38.0, with lazy, retried discovery, PKCE S256, nonce check and verified email only;
  - `SafeReturnTo` against open redirects.
- `internal/platform/config`: `LoadOIDC`. Outside development and test it requires https, rejects dev secrets, and requires the callback to be on `PUBLIC_ORIGIN`.
- REST: `GET /v1/auth/login` and `GET /v1/auth/callback` in `api/customer.v1.yaml` (302 redirects). The session cookie is `__Host-pp_session` (Secure, HttpOnly, SameSite=Lax).
- RPC: `proto/patchpilot/customer/v1/session.proto` (`SessionService.GetMe`, `Logout`). An interceptor requires `Origin` to equal the app origin and authenticates the cookie. The TS SDK exports `/customer/v1`, version bumped to 0.2.0 (not tagged or published).
- Platform:
  - `service.Mount` now receives a `Runtime`;
  - surface config is validated before the database is contacted (`db.Open`, then `db.Ping`);
  - generated servers answer parameter errors with RFC 9457 (`httpx.InvalidRequest`);
  - `contracttest` supports request fixtures and bodyless redirects.
- Archtest: admin-api and delivery-api must not link `internal/domain/identity` or `internal/store/authstore`.

Evidence (local):
- `make lint race security build sbom api-lint proto-lint sdk integration images image-scan image-check`: all exit 0. govulncheck: no vulnerabilities; osv-scanner and gitleaks clean.
- Unit:
  - fake signing IdP (real RS256): verified claims, verifier sent, nonce mismatch and wrong audience rejected, unverified email dropped, discovery outage returns unavailable and then recovers;
  - `SafeReturnTo` table;
  - secrets length and uniqueness;
  - `LoadOIDC` table;
  - customer contract test exercises the IdP-error callback (400 problem).
- Integration (real Postgres as `pp_customer_api`, real Keycloak), 35 tests in total:
  - end-to-end sign-in through Keycloak's login form, then `GetMe`;
  - cookie attributes;
  - a new token per sign-in;
  - logout revokes and clears;
  - replayed callback, forged state, IdP error and open redirect are rejected;
  - wrong or missing Origin gets PermissionDenied;
  - missing, forged or oversized cookie gets Unauthenticated;
  - idle-expired, absolute-expired and revoked sessions are rejected;
  - only hashes are stored;
  - state is single use even with fresh codes;
  - an expired login flow is rejected;
  - admin, delivery and worker roles can't read `auth.*`, and the customer role can't delete sessions or rewrite IDs.
- Mutation checks, each reverted:
  - origin check off, open redirect allowed, cookie not Secure, revoked sessions accepted, callback error as plain text, flow expiry ignored: each caught;
  - state made reusable was at first caught only because Keycloak rejects reused codes, so I added `TestLoginStateIsSingleUseEvenWithFreshCodes` (fake provider, real database), which now catches it.
- Binary:
  - `/v1/auth/login` redirects to Keycloak with S256, state, nonce and challenge;
  - a forged callback gets 400;
  - `GetMe` without a session gets 401;
  - missing `OIDC_CLIENT_SECRET` and a production dev secret stop startup before any network call.

Limitations:
- No rate limiting on login or callback yet (P2.4).
- No audit events for sign-in or sign-out yet (P2.4).
- Expired login flows are deleted on each new login, and expired sessions stay until a cleanup job exists (River).
- CSRF uses Origin plus the required Connect header plus SameSite instead of a synchronizer token; this is documented in the design note and must be revisited if any form-encoded endpoint appears.
- The frontend has no sign-in screen yet (P2.5).
- The SDK 0.2.0 is not published.

Next slice after P2.1 was P2.2 (below).

### P2.2: staff sign-in (2026-12-24)

Design and threat mapping: `docs/security/p2-2-staff-signin.md`.

Delivered:
- Migration `00003_staff_auth.sql`: schema `staff` mirroring `auth` (identities, single-use login flows, sessions), granted only to `pp_admin_api`, with column-level UPDATE grants.
- Store:
  - `db/queries/staff.sql` generates `internal/store/staffstore`;
  - `identity.Store` is now an interface owned by the domain, with a hand-written adapter in each store package (`authstore.NewIdentityStore`, `staffstore.NewIdentityStore`), so one sign-in service serves both surfaces while each binary links only its own store.
- `internal/domain/identity`:
  - optional `RequiredACR`: the provider sends `acr_values` and rejects an ID token whose `acr` differs;
  - `StaffTimeouts` (5 min flow, 15 min idle, 8 h absolute); `DefaultTimeouts` renamed `CustomerTimeouts`.
- `internal/platform/config`: `OIDC_REQUIRED_ACR` (one ACR value) and `LoadStaffOIDC`, which makes it mandatory; admin-api will not start without it.
- `internal/transport/websession`: the P2.1 redirect handlers, cookie and RPC guard moved out of `customer` and shared. `CustomerCookie` is `__Host-pp_session` with Lax; `StaffCookie` is `__Host-pp_staff_session` with Strict (ADR-0003).
- REST: `GET /v1/auth/login` and `/v1/auth/callback` added to `api/admin.v1.yaml`. RPC: `proto/patchpilot/admin/v1/session.proto` (`GetMe`, `Logout`). The TS SDK exports `/admin/v1` (still 0.2.0, unpublished).
- Local IdP: the staff realm uses a level-of-authentication flow, password (`pwd`, level 1) then OTP (`mfa`, level 2). The client's minimum ACR is `mfa`, OTP codes are single use, and `dev-staff` has a seeded TOTP secret (`local-dev-only`). After editing a realm file, run `docker compose -f infra/docker/compose.yaml up -d --force-recreate keycloak`: `make dev` does not re-import an existing realm.
- Tooling:
  - `make generate` runs sqlc, and `check-generated` covers `internal/store`; CI installs sqlc v1.31.1;
  - `make test` and `make race` run with `-count=1`, because archtest shells out to `go list` and a cached pass could hide a new forbidden import (found during this slice's mutation checks).
- Archtest: admin-api must not link `authstore` or the customer RPC package; customer-api must not link `staffstore` or the admin RPC package; delivery-api links neither store nor `websession`.

Evidence (local, 2026-12-24):
- `make lint race security build sbom api-lint proto-lint sdk integration images image-scan image-check`: all exit 0. govulncheck: no vulnerabilities; osv-scanner: no issues; gitleaks: no leaks. `image-check` now starts admin-api with staff sign-in settings under the hardened runtime.
- Keycloak, observed before writing tests: a password-plus-TOTP sign-in gives an ID token with `acr: "mfa"`, issuer `.../realms/patchpilot-staff` and audience `patchpilot-admin-api`.
- Unit:
  - `acr_values` is sent only when required;
  - a missing, `pwd`, non-string or look-alike `acr` is rejected;
  - `LoadStaffOIDC` requires an ACR, and a multi-value ACR is refused;
  - staff and customer cookie attributes, and the staff cookie ignores a customer cookie;
  - admin contract test covers the new operations, including the 400 IdP-error callback.
- Integration (real Postgres as `pp_admin_api`/`pp_customer_api`, real Keycloak with TOTP), 41 tests in total:
  - staff end-to-end through the password and OTP pages:
    - redirect to the requested path;
    - cookie `__Host-` Secure HttpOnly Strict with a 256-bit token and Max-Age at most 8 h;
    - the session row holds only the hash, within the staff limits;
    - `GetMe` works;
    - logout revokes the session and clears the cookie;
  - a server requiring an ACR the realm never issues refuses the real sign-in (400, no cookie);
  - staff RPCs refuse no Origin, the customer origin and a foreign origin;
  - customer and staff tokens are each refused by the other surface, under their own cookie name and renamed to the other's, and still work on their own surface;
  - customer, delivery and worker roles can't read `staff.*`; the admin role can't delete staff sessions or rewrite staff identities;
  - the TOTP helper matches the RFC 6238 SHA-256 vector.
  - Two back-to-back `make integration` runs both pass. Each staff sign-in waits for a fresh TOTP step, so a run takes about 90 s.
- Mutation checks, each reverted and each caught:
  - `acr` check removed (caught by unit and integration);
  - `acr_values` not sent;
  - staff cookie Lax;
  - staff cookie with the customer name;
  - `OIDC_REQUIRED_ACR` optional;
  - customer role granted `staff.*`;
  - admin-api linking `authstore`;
  - customer-api linking `staffstore`.
- Binary:
  - admin-api without `OIDC_REQUIRED_ACR` exits with a clear error;
  - `/v1/auth/login` redirects to the staff realm with `acr_values=mfa` and S256;
  - a forged callback gets 400;
  - `GetMe` without a session gets 401, and from the customer origin 403;
  - the customer RPC path does not exist on admin-api (404).

Limitations:
- Local MFA is TOTP, which is not phishing resistant. ADR-0003 requires WebAuthn or passkeys in production, which depends on the production IdP decision: it must issue a distinct ACR for phishing-resistant sign-ins, and admin-api must require that value.
- Not done yet:
  - staff roles and the audited first staff-admin procedure (P2.3);
  - staff login rate limits and audit events (P2.4);
  - step-up for privileged staff commands (P9);
  - the staff dashboard sign-in screen (P2.5);
  - staff ingress network gating, which is infrastructure (P12).
- With `SameSite=Strict`, the first page load after the IdP redirect is sent without the staff cookie; the dashboard must read the session through RPC.
- Same session cleanup limitation as P2.1.

Next slice after P2.2 was P2.3 (below).

### P2.3: organizations, roles and staff roles (2026-12-24)

Design and threat mapping: `docs/security/p2-3-organizations.md`. Founder instruction 2026-12-24: complete the whole of P2 without stopping between slices.

Delivered:
- Migration `00004_organizations.sql`:
  - `memberships`, `invitations` (forced RLS, `UNIQUE (org_id, id)`), plus two identity-scoped read policies driven by server-set `app.identity_id` and `app.invite_hash`;
  - audit actor and target columns, holding IDs only;
  - `staff.role_assignments`, which refuses self-grants;
  - append-only `staff.audit_events`.
- `internal/domain/authz`: eight customer roles and a deny-by-default permission matrix. Only owners assign owner.
- `internal/domain/tenancy`:
  - one gate, `withMember` (membership, then tenant context, then permission), with denials audited;
  - organizations; members (final owner protected under an org row lock); invitations (hashed, 7 days, single use, bound to the invitee's verified email); the audit log.
- RPC `patchpilot.customer.v1.OrganizationService` (12 methods). Unknown, foreign and malformed IDs all answer NOT_FOUND.
- `internal/domain/staffroles`:
  - staff roles support, billing, operations, security and staff_admin;
  - only a staff_admin grants or revokes, never for themselves;
  - advisory lock; every change and refusal audited.
  - RPC `patchpilot.admin.v1.StaffService`; staff `GetMe` returns roles.
- Offline first staff_admin: `docs/ops/staff-bootstrap.sql` and `.md`.
- Archtest: admin-api must not link tenancy or tenantstore; customer-api must not link staffroles; delivery-api links no identity, tenancy, authz or staffroles package or store.
- TS SDK exports `/customer/v1/organization` and `/admin/v1/staff`.

### P2.4: API tokens, sign-in audit, rate limits, step-up (2026-12-24)

Design and threat mapping: `docs/security/p2-4-tokens-audit-limits.md`.

Delivered:
- Migration `00005_tokens_events_stepup.sql`:
  - `api_tokens`: forced RLS plus an `app.api_token_hash` lookup policy; scopes limited to known values; expiry at most 366 days;
  - append-only `auth.events`;
  - `auth_time` on customer and staff sessions.
- API tokens:
  - `ApiTokenService` RPC (create once-shown `ppat_` secret, list, revoke; owner or admin);
  - REST `GET /v1/organizations/{orgId}` with a bearer token: own organization only, `org:read`, 401 with `WWW-Authenticate`, `Cache-Control: no-store`.
- Sign-in, sign-out and rejected sign-ins recorded (customer `auth.events`, staff `staff.audit_events`).
- `internal/platform/ratelimit`:
  - Valkey fixed windows (go-redis v9.24.1) with hashed keys;
  - HTTP middleware (429 or 503) and a Connect interceptor (RESOURCE_EXHAUSTED or UNAVAILABLE);
  - client address from `TRUSTED_PROXIES` only.
  - Limits on sign-in, token REST and RPCs of both surfaces. `VALKEY_URL` is required, and must be rediss outside development.
- Step-up: staff login `reauth=true` sends `max_age=0` and `prompt=login`. Staff role changes need `auth_time` within 10 minutes.
- Other changes:
  - the stale Redocly ignores for login 4xx were removed (429 is now documented);
  - the image check passes `VALKEY_URL`;
  - `.env.example` is updated.

Evidence (local, 2026-12-24):
- `make lint race security build sbom api-lint proto-lint sdk integration images image-scan image-check`: all exit 0. govulncheck: no vulnerabilities; osv-scanner: no issues (go-redis added); gitleaks: no leaks.
- Integration: 59 tests, real Postgres, Keycloak and Valkey, about 90 s. Gate-relevant ones:
  - create and join through a real invitation;
  - every OrganizationService method with the other tenant's IDs, directly and nested, is NOT_FOUND and changes nothing;
  - with an identity-only context, RLS shows only the caller's memberships, no invitations and no audit events, and a forged invite hash shows nothing;
  - role limits, with denials audited (5 for the viewer) and nothing written;
  - final owner protected, including a concurrent mutual-demotion race run 5 times (always exactly one owner);
  - invitation rules: wrong email, reuse, revoked, expired, made-up, already a member, malformed email;
  - API tokens:
    - hash only, own organization only;
    - 401 for none, wrong scheme, made-up, session value, expired and revoked;
    - 404 for another or random organization, 400 for a malformed ID;
    - validation, including an overflowing lifetime;
    - viewer refused; other tenant NOT_FOUND; audited;
  - rate limits:
    - sign-in 21st request 429 with Retry-After; health not limited;
    - RPC 301st call RESOURCE_EXHAUSTED for that identity only;
    - Valkey down gives 503 / UNAVAILABLE with readiness still 200;
    - recovery in the next window against real Valkey;
  - sign-in events recorded and append only;
  - step-up:
    - stale or unknown `auth_time` refused;
    - a fresh session allowed;
    - `reauth=true` redirect carries `max_age=0`, `prompt=login` and `acr_values`;
  - staff roles distinct; support can't grant or list; no self-change; grant to a customer identity NOT_FOUND; the bootstrap script works once and then refuses; audit counts exact;
  - no impersonation: `pp_admin_api` can't read customer tenant or auth tables, and customer RPC paths are 404 on admin-api;
  - privileges: tenancy tables customer-only; audit tables append-only.
- Mutation checks, each reverted and each caught:
  - P2.3:
    - permission check skipped;
    - membership not required;
    - admin may assign owner;
    - invite email not matched;
    - final owner unprotected;
    - no organization lock (race test);
    - staff_admin check skipped;
    - staff self role change allowed;
    - denials not audited;
    - memberships RLS policy `USING (true)`;
  - P2.4:
    - HTTP limiter fails open;
    - RPC limiter fails open;
    - token organization not checked (RLS alone would have allowed it: the app check is what stops it);
    - revoked tokens accepted;
    - expired tokens accepted;
    - step-up skipped;
    - sign-in failures not recorded;
    - RPC limit not per identity.
- Test fixes found while writing P2.3: the schema owner is also subject to forced RLS, so owner-side checks in tests now run inside the organization's tenant context (`countInOrg`).
- Binary:
  - customer-api without `VALKEY_URL` exits;
  - login 302;
  - token endpoint without a token 401 `Bearer`;
  - with Valkey unreachable, login 503 and readyz 200.

P2 gate (plan) status:
- [x] create and join an organization (integration);
- [x] two real tenants deny access to each other's nested resources (RPC and RLS);
- [x] a customer token can't reach admin: both directions, cookie and renamed cookie (P2.2), and an API token isn't a session;
- [x] support can't impersonate: no such API, and `pp_admin_api` can't read customer data;
- [x] revoked sessions and CSRF tests pass (P2.1, P2.2);
- [x] real onboarding UI (plan item 3): sign-in, create an organization, invite, join by link, members and roles, settings, API tokens; staff sign-in with roles (P2.5).
- [x] GitHub Actions green for both repos (observed 2026-12-24 with `gh`): patchpilot-BE `ci` on `e42c5ec` success and `release-sdk` on `sdk-v0.3.0` success; patchpilot-FE `ci` on `a8b1904` success, 19/19 turbo tasks (lint, typecheck, test, build).
  - FE CI fixes on the way: `pnpm ci` ran a clean install instead of the checks; the `NPM_TOKEN` secret never existed (401). CI now installs `@sohantalukder/patchpilot-rpc` with the job's `GITHUB_TOKEN` (`packages: read`). The package stays private; its "Inherit access from source repository" setting is off, and Manage Actions access grants patchpilot-BE Write (release) and patchpilot-FE Read. While inheritance was on, the grant was ignored (`permission_denied: read_package`, seen with a temporary diagnostic PR, since closed).
- [x] Founder gate review (approved 2026-12-25).

Limitations:
- Local staff MFA is TOTP (not phishing resistant); the production IdP must map a distinct ACR to passkeys or WebAuthn.
- Rate limits are fixed windows, so up to twice the limit can pass at a window boundary.
- `TRUSTED_PROXIES` must list the dashboards' proxy in deployment, or all browser traffic shares one key.
- API tokens have one scope (`org:read`) until P3 adds app and release scopes. CI workload OIDC (ADR-0003 item 8) is not implemented.
- Expired login flows, sessions and invitations are not purged yet (needs River). Invitation emails are not sent: the token is returned to the inviter to share. Email delivery needs a provider decision.
- Support grants (consented, time-boxed customer data access for support) are not built. Until they are, staff have no customer data access at all.

### P2.5a: customer sign-in and organizations UI (2026-12-24)

Security and test note: `docs/security/p2-5-frontend-onboarding.md`. patchpilot-FE branch `feat/p2-5a-customer-onboarding` (stacked on `feat/p1-slice3-frontend`), not committed yet.

What exists:
- `@patchpilot/api`: `@sohantalukder/patchpilot-rpc` bumped to 0.2.0 (published from `sdk-v0.2.0`); customer client gains `session` and `organizations`; `@patchpilot/api/errors` with `isUnauthenticated` and `isInvalidArgument`.
- Customer app `/`: GetMe decides the view. `unauthenticated` shows the sign-in card (link to `/api/v1/auth/login?returnTo=%2F`); any other error shows a retryable error, never the sign-in screen and never raw error text. Signed in: account bar with sign-out, organization list with role and creation date, empty state, create form (client check mirrors the API rule, field errors via `aria-describedby`, the API decides).
- Session end: sign-out, or any query or mutation answering `unauthenticated`, resets the identity query and removes every other cached account query. A failed sign-out (outage) keeps the console because the session is still valid.

Fixed along the way: FE CI ran `pnpm ci`, which on pnpm 12 is a clean install, so lint, typecheck, test and build never ran in CI. Now `pnpm run ci` (actionlint v1.7.12: no findings). README and FE `CLAUDE.md` corrected.

Evidence:
- `pnpm run ci`: 18/18 turbo tasks successful (the customer app now has a `test` task).
- Customer tests: 17 pass (6 files: home, account bar, organization list, create form, role labels, name rule). API package: 9 pass, including `isUnauthenticated` against a real 401 through the Connect client.
- Mutation check: treating every GetMe error as signed out fails the outage test; ending the session on any sign-out failure fails the failed-sign-out test. Both reverted.
- Live stack (Keycloak `dev-customer`, scripted browser flow through the :3000 proxy, script in the session scratchpad): GetMe 401 before sign-in; login 302 to the customer realm; IdP login 302 to the app callback; callback sets `__Host-pp_session` and returns to `/`; GetMe 200; CreateOrganization trims the name and returns `ROLE_OWNER`; a 101-character name gets 400 `invalid_argument`; the new organization is listed; Logout 200; GetMe 401 afterwards.
- `GET /` on the dev server: 200, renders the session check and the status panel.

Not verified:
- The screens in a real browser (no browser automation here; covered by jsdom tests and the scripted flow).
- GitHub Actions for either repo (no `gh` login).

### P2.5b–d: organizations, invitations, API tokens and staff screens (2026-12-24)

patchpilot-FE branch `feat/p2-5-frontend` (P2.5a–d, 14 commits). Backend: `sdk-v0.3.0` adds the missing `customer/v1/api_token` export (0.2.0 shipped the file but not the export path); published by the release workflow and installed.

What exists:
- Customer `/orgs/[orgId]`: settings (rename) for owners and admins; members with role change, remove (two-step) and Leave for yourself; invitations (invite by email and role, never owner; one-time link; pending list with revoke); API tokens (name, lifetime 7–365 days, `org:read`; secret shown once; list with prefix, scopes, last use, active/expired/revoked; revoke). Controls follow the caller's role; the API decides.
- Customer `/invitations/accept#token=…`: token taken off the URL before any redirect, kept in sessionStorage only across sign-in, joining needs a press, clear copy for unusable, wrong-account and already-member cases.
- Staff console `/`: staff sign-in (password + TOTP), the caller's roles, a no-roles explanation, and for staff admins the staff list with grant and revoke (never your own), with a `reauth=true` step-up prompt when the API asks for a fresher sign-in.
- Shared: presentational controls moved to `@patchpilot/ui` (buttons, text field, confirm button, load error, show-once secret, sign-in card); `@patchpilot/api/errors` gives `rpcCode` so screens pick fixed copy and never render raw API messages.

Evidence:
- `pnpm run ci`: 19/19 turbo tasks. Tests: customer 49, admin 11, api 11, ui 14 (85 total).
- Live stack, scripted HTTP client through the :3000 and :3001 proxies (scripts in the session scratchpad):
  - P2.5b, 23 checks: invite normalises the email; owner role can't be invited; pending list never contains tokens; wrong-account accept is `failed_precondition`; the org is `not_found` before joining; accept gives the invited role; the token is single use; QA can't list invitations or change the owner; cross-tenant read is `not_found`; owner changes a role; the final owner can't leave; owner renames, viewer can't; leaving removes access; revoke empties the pending list.
  - P2.5c, 13 checks: secret returned once and never listed; lifetime 0 and 366, unknown and empty scopes are `invalid_argument`; the secret reads its own org over REST (200) but not another org (404); a non-member can't list tokens; an unknown token is 401; after revoke the token is 401 with `WWW-Authenticate: Bearer` and the list shows `revokeTime`.
  - P2.5d, 19 checks: staff sign-in asks the staff realm for `acr_values=mfa` and needs password + TOTP; `dev-staff` was made the first `staff_admin` with `docs/ops/staff-bootstrap.sql` (local database only); a staff member without `staff_admin` can't list staff; grant and revoke work; nobody changes their own roles; support can't grant itself `staff_admin`; `reauth=true` sends `max_age=0` and `prompt=login`, and role changes work after it; a staff cookie is not a customer session (401); sign-out revokes the session.
- Not exercised live: a role change with a sign-in older than 10 minutes (needs a 10-minute wait; covered by backend unit tests and a UI test of the step-up prompt).

Local data created by the checks: organizations named `E2E Org …`, `Invite Test …`, `Tokens …`, `Private …`, `Other …` in the local database; Keycloak users `e2e-second` (customer) and `e2e-staff` (staff), which disappear on the next Keycloak restart; `dev-staff` is `staff_admin` locally.

Next proposed step: P1 and P2 gate reviews with the founder, once GitHub Actions is observed green for both repos. Then P3 (apps, releases, compatibility, CLI).

## P3

Milestone: P3
Status: VERIFIED. Implemented and verified locally on 2026-12-24; founder approved the gate on 2026-12-25.
Owner: founder

Founder decisions, 2026-12-24: start P3 with the P1 and P2 gate reviews still open (both remain required); the CLI signs in with an organization API token (no device login in P3).

Design: ADR-0012 (model, fingerprint inputs and canonical bytes, unsupported projects, scopes). Security and test note: `docs/security/p3-apps-releases.md`.

Plan items:
- [x] 1. Schema: `apps`, `app_platforms`, `channels`, `runtimes`, `releases` (migration 00006): tenant tables with forced RLS, composite tenant keys, a release bound to a runtime of its own app, platform and org by `(org_id, app_id, platform, runtime_id)`, runtimes and releases append-only. Exact fingerprint inputs and canonical bytes in `internal/fingerprint` (schema 1, `rn1-` + SHA-256), shared by server and CLI.
- [x] 2. REST and screens: `GET /v1/token`, `GET /v1/apps`, `GET /v1/apps/{id}`, runtimes, and `GET`/`POST /v1/apps/{id}/releases` (API token; scopes `apps:read`, `releases:write`). `AppService` RPC for the dashboard. Customer screens: Apps on the organization page with a register-app wizard (ends with the CLI's next steps), the app page with platforms, channels (production protected), release history and runtimes; token scopes chosen in the token form.
- [x] 3. Go CLI `patchpilot`: `login` (checks the token, saves it 0600), `logout`, `init --app <slug>` (writes `patchpilot.json`, no secrets), `doctor`, `release register`, `status`, `version`. Typed client generated from `api/customer.v1.yaml` (oapi-codegen). Token never printed (masked), `PATCHPILOT_TOKEN`/`PATCHPILOT_API_URL` for CI, plain http only to loopback. archtest keeps every server package out of the CLI binary. Release integration skeleton: `examples/bare-rn/README.md` (no OTA).
- [x] 4. Native-change detection (`fingerprint.Collect`): Android `app/src`, Gradle build files, `gradle.properties`, version catalog and lockfiles, ABIs; iOS sources and `Podfile.lock`; native modules (direct dependencies shipping `android/` or a podspec); RN and Hermes versions; build variant. JS-only changes and generated directories (`build`, `Pods`, `xcuserdata`, ...) don't count. Expo (`expo`, `expo-updates`, `app.json` `expo` key), RN outside 0.89.x, JSC and the old architecture are refused by the CLI and by server validation.

P3 gate (plan) status:
- [x] register distinct Android/iOS release fingerprints (integration and live CLI);
- [x] create two orgs (integration and live);
- [x] wrong-runtime or wrong-tenant updates rejected: a release can't use another app's or platform's runtime (database foreign key, mutation-checked), runtime inputs for another platform are refused, another org's token gets 404 on every app route, another org's member gets NotFound on every RPC;
- [x] CLI works against local Go REST (live, real binary);
- [x] app/release UI shows real data (live, headless Chromium with a real session);
- [x] founder gate review (approved 2026-12-25).

Evidence (2026-12-24, macOS arm64, Go 1.27.5, Node 26.13.1):
- Backend `make ci` steps: lint, race (all packages), security (no vulnerabilities, no leaks), build, SBOM, api-lint, proto-lint, check-generated, sdk, images and image-check all pass; integration passes with migrations up/down/up. GitHub Actions `ci` green on `b7e906d` and `c445124`; `release-sdk` published `@sohantalukder/patchpilot-rpc` 0.4.0 (`AppService`).
- Unit: fingerprint (golden canonical bytes and fingerprint, cross-checked with `shasum`; 10 native-change cases; generated-directory ignore; 8 unsupported-project cases; 19 validation rejections), authz matrix, CLI (URL safety, masking, 0600 config, env overrides, login refusal paths, init, Expo refusal before any request, release register sends inputs and never a fingerprint, API refusal messages, usage exit codes), archtest.
- Integration (new): end-to-end app and release flow with runtime reuse, native change and audit counts; app registration rules (duplicate slug, bad slug or store ID, no or duplicate platforms, developer refused); rejected inputs (platform mismatch, Expo, older RN, JSC, old architecture, bad version, forged fingerprint field, app without the platform); scope checks with audited denials; cross-tenant RPC and REST; database refusal of a foreign runtime; append-only privileges.
- Mutation check: weakening the release foreign key to `(org_id, runtime_id)` makes `TestReleasesCanOnlyUseTheirOwnRuntime` fail on both the other-app and other-platform cases; reverted.
- Live, real CLI binary against the local customer API (18 checks): login validates and saves 0600; init; doctor shows both fingerprints; Android and iOS releases with distinct fingerprints; JS-only rebuild reuses the runtime; native change gives a new runtime; duplicate refused with the API's reason; status shows the protected channel and releases; org B's token can't register into org A's app; Expo refused; plain http to a non-loopback host refused; the dashboard RPCs show the CLI's 4 releases and 3 runtimes; org B sees none of org A's apps.
- Live browser: headless Chromium with a real session renders the organization page (Apps, token scopes) and the app page (platforms, protected production channel, 4 releases marked CLI, 3 runtimes) with no console errors.
- Frontend `pnpm run ci`: 19/19 tasks; customer 63 tests.

Limitations:
- Lists return at most 200 runtimes or releases (newest first); pagination comes when an app gets close.
- Native code outside `android/app/src` and `ios/` is covered only through `nativeModules` (a local native module inside the JS tree changes the fingerprint only via its package version), as ADR-0012 records.
- The CLI's login prompt shows the pasted token (no terminal masking without a new dependency); `--token-stdin` or `PATCHPILOT_TOKEN` avoid it.
- Members can't register releases from the dashboard in P3; only the CLI with a token does.
- The production customer API URL doesn't exist yet, so `login` needs `--api-url`.

Next proposed step: the P1, P2 and P3 gate reviews. Then P4 (artifact pipeline and signing), which needs the external review of ADR-0005 first.

## P4

Milestone: P4
Status: VERIFIED. All four plan items implemented and verified locally on 2026-12-25; founder approved the gate the same day. The ADR-0005 external review remains open and is required before P6.
Owner: founder

Founder decisions, 2026-12-25: P1 to P3 gates approved. Start P4 with the upload pipeline (P4.1). Later the same day: build all of P4, one slice after another, and review at the end; ADR-0005's independent review is not a precondition for P4 but stays required before any device activates updates (P4 gate, P6).

Design: ADR-0013 (uploads), ADR-0014 (roots, signing, drafts). Security and test notes: `docs/security/p4-1-artifact-uploads.md`, `docs/security/p4-2-signing.md`. Spec: `docs/spec/update-protocol-v1.md`. Runbook: `docs/ops/key-rotation.md`.

Plan items:
- [x] 1. Storage, upload intent and finalize worker (P4.1): SeaweedFS 4.59 in the local stack with one credential per service; `artifacts` table (migration 00007) with forced RLS, a trigger that keeps verified rows final and lets only `pp_worker` decide verified or rejected, and column grants per role; River v0.51.3 in its own `river` schema; REST `POST /v1/apps/{appId}/artifacts`, `GET .../{artifactId}`, `POST .../{artifactId}/complete` with the new scope `artifacts:write`; presigned PUT bound to the exact length, 15-minute expiry; worker hashes through a byte limit, checks kind (Hermes magic, asset allowlist), writes the hashed bytes to `org/{orgId}/sha256/{digest}` with `If-None-Match: *`; expiry job per intent; per-org quota (5 GiB, 200 open uploads) under an advisory lock; IDs-only audit for intent, complete, verify, reject and expire. Dashboard token form offers the new scope.
- [x] 2. Key registry, roles and CLI signing (P4.2): `internal/signing` (P-256, DSSE, root and content documents, standard library only, strict JSON through `encoding/json/v2`); app trust roots as an append-only, verified chain (migration 00008, scope `roots:write`, `POST /v1/apps/{appId}/roots`, `GET .../roots/latest`); CLI `keys generate|show`, `root create|push|pull`, `sign`; canonical manifest built and stored by the server; 32 test vectors (22 crypto, 10 parse) passing in Go, Kotlin (`java.security`) and Swift (CryptoKit) via `make vectors`; key rotation runbook.
- [x] 3. Draft, validate and sign (P4.3): migration 00009 (`updates`, `update_artifacts`, signed rows final, composite keys to runtime and artifacts of the same app), scope `updates:write`, `POST /v1/apps/{appId}/updates/validate`, `POST|GET .../updates`, `GET .../updates/{id}`, `POST .../updates/{id}/signature`; unsupported format and runtime rejected (runtime inputs re-validated against the supported line); `AppService.ListUpdates`/`GetUpdate` RPCs and SDK 0.5.0 (built, not published); dashboard updates section and update page with each file's verification status; CLI `update create` (upload, wait for verification, draft, compare with local files, sign) and `update sign`. The worker still has its own credential and runs no customer code.
- [x] 4. Threat tests and audit (P4.4): tampering, wrong role, cross-tenant keys and roots, other draft's manifest, expired root, payload type, signature count, size limits, path traversal and case collisions, private keys in bodies, unsupported runtime and format, other app's artifact or runtime (API and database), non-https upload URLs in the CLI; `root.upload`, `update.draft`, `update.sign` audited, refused roots and signatures audited as failures.

Evidence (2026-12-25, macOS arm64, Go 1.27.5, Colima):
- Probe of SeaweedFS before choosing the design: a presigned PUT with another length gets 403; the customer credential can't read or list staging or write verified; `If-None-Match: *` gives 412 on an existing key; the worker's write credential can also delete (recorded as a limitation).
- `make lint` clean; `make race` all packages pass; `make security`: no vulnerabilities, osv-scanner no issues, gitleaks no leaks (history), `gitleaks dir` on the new infra and test files no leaks; `make build`; `make api-lint` valid; `make proto-lint`; regenerating code changes nothing; `make images`, `make image-check` (all five images hardened, worker starts River read-only with a `/tmp` tmpfs) and `make image-scan` no issues; `make deploy-config` valid.
- Unit: artifact rules (limits, digest format, tenant-scoped keys), content check (10 accepted types, 17 rejected cases including plain JS as a bundle, delta bytecode, ZIP, ELF, Mach-O, PE, DEX, WebAssembly, scripts, invalid UTF-8 and control bytes), a 20-second fuzz run of the content check, storage config (10 cases, no secret in errors), archtest (API binaries can't link the worker or its store; the worker can't link tenancy, identity or other stores).
- Integration (`make integration`, migrations up/down/up, whole suite passes; artifact tests also under `-race`): upload verified and immutable (verified object equals the bytes, a second write is refused and changes nothing, staging copy deleted, same content gets no new upload); rejections (one byte altered, plain JS as a bundle, APK as an asset, bytecode as an asset, nothing uploaded) and retry after rejection; limits (size per kind, kind, digest, empty, unknown field), storage refusal of longer and shorter PUTs, byte and open-upload quotas; expiry (complete after expiry refused, expiry job closes the intent and deletes the staged bytes, a new intent reuses the row); tenant isolation (another org's token gets 404 on all three routes, missing scope gets 403 and is audited, same bytes in another org are a separate artifact); database and storage guards (customer role can't decide verification, verified rows can't change, worker sees nothing without the tenant context and can't delete rows, customer credential can't read staging or write verified).
- Mutation checks, each reverted: worker skips the digest comparison, so the tampered upload is verified and `TestArtifactRejections` fails; trigger without the worker-only rule, trigger dropped, and trigger without the verified-is-final rule each make `TestArtifactDatabaseAndStorageGuards` fail. The first version of that test passed against a dropped trigger because column grants and a CHECK constraint stopped the same updates; the test now uses updates only the trigger can stop.
- Rollback with data: on the scratch database with 32 tokens, migrating down to 5 and back up to 7 removes the tokens holding P3 and P4.1 scopes and keeps forced RLS on `api_tokens`.
- Live, real binaries against the local stack (seeded org, app and token in the dev database): both `/readyz` 200; intent returns a presigned upload; wrong-length PUT 403; exact PUT 200; complete gives `verifying`, then `verified` with Hermes bytecode 96; a second intent needs no upload; no token gives 401; SIGTERM exits 0 for both and River stops after the HTTP server; audit shows intent and complete by the token and verify by the system; no `local-dev-only` string in the logs.
- Frontend `pnpm run ci`: 19/19 tasks; customer 63 tests.

Fixed while building:
- River's insert ends in `ON CONFLICT ... DO UPDATE SET kind`, so customer-api needs `UPDATE (kind)` on `river.river_job`; migration 00007 grants only that column. A dev database that applied 00007 before this fix needs the grant once: `GRANT UPDATE (kind) ON river.river_job TO pp_customer_api` as `pp_owner` (applied to the local dev database on 2026-12-25).
- The down steps of 00006 and 00007 deleted tokens under forced RLS with no tenant context, so they deleted nothing and then failed on the tightened constraint whenever tokens existed. Both now lift FORCE RLS for that delete inside the migration transaction. `make integration` runs up/down/up on an empty database, so it can't catch this kind of bug.
- Text assets made of ASCII control bytes (a ZIP or ELF header) passed as UTF-8; text now rejects control characters other than tab, newline, carriage return and form feed.

Limitations (P4.1):
- The worker credential can delete verified objects; immutability rests on the code until R2 bucket lock (P12). Staging cleanup relies on the expiry job until an R2 lifecycle rule exists.
- Quotas and limits are fixed constants until plans exist (P8). The asset allowlist has no audio, video or Lottie archives.
- The deployment unit has no object store: its env points at `storage.invalid`, so services start and uploads fail until storage is configured.
- Generated stores also contain Go types for River's tables (sqlc reads every migration); unused.

Changed files (backend): `db/migrations/00007_artifacts.sql`, `db/migrations/00006_apps_releases.sql` (down step only), `db/queries/{artifacts,worker}.sql`, `sqlc.yaml`, `internal/store/tenantstore/{artifacts.sql.go,tx.go,models.go}`, `internal/store/workerstore/`, `internal/store/{authstore,staffstore}/models.go`, `internal/domain/artifacts/`, `internal/domain/tenancy/{artifacts.go,service.go,tenancy.go,api_tokens.go}`, `internal/platform/{config/storage*.go,objstore/,jobs/,service/service.go}`, `internal/worker/`, `internal/transport/customer/{artifact_rest.go,api.gen.go}`, `internal/cli/apiclient/api.gen.go`, `internal/archtest/boundaries_test.go`, `api/customer.v1.yaml`, `cmd/{customer-api,worker}/main.go`, `tests/integration/{artifacts_setup_test.go,artifacts_flow_test.go,signin_setup_test.go}`, `infra/docker/{compose.yaml,seaweedfs/s3.json,image-check.sh}`, `infra/deploy/{compose.yaml,local.env,production.env.example}`, `Makefile`, `.env.example`, `README.md`, `go.mod`, `go.sum`, `docs/adr/0013-artifact-upload-pipeline.md`, `docs/security/p4-1-artifact-uploads.md`, this file. Frontend: `src/customer/app/orgs/[orgId]/create-api-token-form.tsx`.

P4 gate (plan) status:
- [x] known signed artifact is verified and immutable: verified objects can't be overwritten, verified rows and signed updates can't change (integration, mutation-checked);
- [x] one-byte altered content fails: altered payloads, altered downloaded artifacts and altered rotations fail in the server and in the Go, Kotlin and Swift vector checks;
- [x] invalid and cross-tenant keys fail: wrong-role keys, another tenant's content key and another tenant's root fail on the server and in all three vector checks;
- [x] no customer private key reaches the server: keys are generated and used only in the CLI, the CLI test inspects every request body, the API refuses PEM private keys, live logs contain no key material;
- [ ] security review prior to SDK activation: not done (ADR-0005 external review), required before P6;
- [x] founder gate review (approved 2026-12-25).

Evidence for P4.2 to P4.4 (2026-12-25):
- `make vectors`: Go all 32 vectors; Kotlin 2.5.0 on JDK 17 and Swift 6.4 with CryptoKit 22 of 22 crypto vectors each. A wrong expectation in a copy of the file makes the Kotlin check fail and `make vectors` exit non-zero.
- Fuzz: `FuzzParsers` (envelope, root, manifest) about two million runs in 30 seconds, no failures; `FuzzCheck` (artifact content) 20 seconds, no failures.
- Unit: signing (PEM round trips, P-384 refused, 14 root rejections, own-signature replacement, oversize envelope, 15 path cases, canonical manifest bytes and case collisions); CLI (key file mode and no overwrite, readable key refused, invalid payload refused, root create and sign verifies, update sign sends only an envelope with the draft's exact bytes, foreign manifest refused before any request, four draft mismatches refused, non-https upload URLs refused).
- Integration (whole suite passes, migrations up/down/up to 00009): `TestRootChain` (no root, first root, 7 refused uploads with their failure class, private key body, rotation, failures audited, scope and tenant checks); `TestUpdateDraftAndSign` (validate, draft manifest matches uploaded bytes, no root gives 409, sign, sign twice gives 409, stored envelope verifies as a device would, dashboard RPCs for a viewer, stranger gets NotFound, audit); `TestUpdateDraftRejections` (11 cases, nothing stored); `TestUpdateSignatureThreats` (9 refused signatures, failures audited, other org 404, missing scope 403, then the valid signature works, expired root refused); `TestSigningDatabaseGuards` (payload not updatable, signed update not changeable, roots not changeable, updates not deletable, other app's artifact refused by foreign key).
- Mutation checks, each reverted: server skips content verification (5 threat cases fail); rotation not checked against the previous root (2 vectors and 4 integration cases fail); signed-update trigger dropped (guard test fails).
- Live, real CLI, customer-api and worker against the local stack (seeded org, app with an Android platform, token): `init`; keys written 0600; `root create`, `sign`, `root push`; `release register` against a minimal bare RN 0.89 project; `update create --key` uploads 3 files, waits for verification, drafts, checks and signs; signing again 409; signing a second draft with the root key refused (threshold) and audited as a failure; `root pull`; the update shows signed with root v1 and 3 verified files; both binaries exit 0 on SIGTERM; no `PRIVATE KEY` or `local-dev-only` text in the logs.
- Checks: `make lint` (after gofmt on two new files), `make race`, govulncheck no vulnerabilities, osv-scanner no issues, `gitleaks dir` on the new code, docs and vectors no leaks, regenerating changes nothing, `make api-lint`, `make proto-lint`, `make sdk`, `make images`, `make image-check` (5 of 5), `make image-scan` (5 of 5 clean), `make deploy-config`.
- Frontend `pnpm run ci` against a locally packed SDK 0.5.0: 19/19 tasks; customer 70 tests (new: updates list, update detail, byte formatting).

Fixed while building P4.2 to P4.4:
- `VerifyRoot` parsed a new root before checking the trusted root's signatures; it now authenticates first. `SignUpdate` compared payloads before verifying signatures; it now verifies first. Kotlin and Swift follow the same order, and a vector covers it.
- `time.Parse` accepts fractional seconds even when the layout has none; times are now also matched against an exact pattern.

Limitations (P4.2 to P4.4):
- The protocol is unreviewed (R2). Deployment metadata, freshness and replay protection are P5.
- The first root is trust on first use on the server; devices trust only the embedded root (P6). There is no staff procedure yet to reset a root chain.
- Kotlin and Swift check the crypto-layer vectors only, locally (`make vectors`), not in CI.
- SDK 0.5.0 is built but not published. Publishing needs a pushed `sdk-v0.5.0` tag; then run `pnpm install` in patchpilot-FE, whose `package.json` already asks for 0.5.0 (its lockfile still pins 0.4.0, so its CI fails until then).
- The CLI takes an already compiled Hermes bundle; generating it with Metro and Hermes is P6. Asset paths are relative to `--assets`; the device layout is fixed in P6.
- No browser check of the new pages with a real session (the views are covered by component tests against the real Connect client).

Changed files (P4.2 to P4.4, backend): `internal/signing/`, `docs/spec/vectors/update-protocol-v1.json`, `tests/crosslang/{kotlin/Verify.kt,swift/Verify.swift}`, `db/migrations/{00008_app_roots,00009_updates}.sql`, `db/queries/signing.sql`, `sqlc.yaml`, `internal/store/tenantstore/`, `internal/domain/tenancy/{roots,updates,api_tokens}.go`, `internal/transport/customer/{signing_rest,update_rpc}.go`, generated REST, RPC and SDK code, `api/customer.v1.yaml`, `proto/patchpilot/customer/v1/app.proto`, `sdk/ts/package.json`, `internal/cli/{cmd_keys,cmd_root,cmd_sign,cmd_update,run,api}.go`, `internal/cli/{signing_test,stub_test}.go`, `tests/integration/signing_{setup,roots,updates}_test.go`, `Makefile` (`vectors`), `docs/adr/0014-signing-roots-and-updates.md`, `docs/security/p4-2-signing.md`, `docs/spec/update-protocol-v1.md`, `docs/ops/key-rotation.md`, `README.md`, this file. Frontend: `src/api/{package.json,customer/index.ts}`, `src/customer/app/orgs/[orgId]/{queries.ts,create-api-token-form.tsx}`, `src/customer/app/orgs/[orgId]/apps/[appId]/{app-detail.tsx,app-detail.test.tsx,update-list.tsx,update-list.test.tsx,update-status.tsx}`, `src/customer/app/orgs/[orgId]/apps/[appId]/updates/[updateId]/`.

Next proposed step: the P4 gate review (ADR-0013, ADR-0014 and the evidence above), approval to publish SDK 0.5.0, and arranging the ADR-0005 external review, which must finish before P6. Then P5 (deployments and delivery API).

## P5

Milestone: P5
Status: VERIFIED. All four plan items implemented and verified locally on 2026-12-25; founder approved the gate on 2026-12-25.
Owner: founder

Founder decisions, 2026-12-25: P4 gate approved. Deployment documents are signed with the customer's own deployment key through the CLI (no key held by PatchPilot). On protected channels one approval covers a rollout envelope (exact content, target and maximum rollout).

Design: ADR-0015. Security and test note: `docs/security/p5-deployments.md`. Spec: `docs/spec/update-protocol-v1.md` (deployment metadata, check, rollout bucket).

Plan items:
- [x] 1. State machine, approval digest, signed deployment metadata, distinct approver, generations in the database: migration 00010 (`deployment_targets` with one generation counter per app, platform, runtime and channel; `deployments` with the canonical approval request, its SHA-256 and a CHECK that the approver is not the requester; append-only `deployment_steps`, one published document per target and generation); triggers keep published steps final and let a generation advance only by one; `signing.Deployment` (build, strict parse, verify against the root's deployment role and channel scope, device checks for target, generation and content digest) and `signing.Bucket`; permissions `deployments.manage` (owner, admin, release manager) and `deployments.approve` (owner, admin, approver); token scope `deployments:write`; tokens record their creator so approvals compare people.
- [x] 2. APIs and customer UI: REST for the CLI (`/v1/apps/{appId}/deployments`, steps, signature, pause, resume) and `DeploymentService` RPC for the dashboard (list, get, create, decide, prepare step, pause, resume); step-up for approvals (sign-in under 10 minutes, `reauth` on customer sign-in); rollback as a new deployment with a data-schema check; withdraw as a signed, higher generation; CLI `deploy create|list|step|sign|pause|resume`; dashboard deployments list, deploy form on signed updates, deployment page with approval (exact request shown, step-up sign-in link), rollout steps, pause, resume, withdraw and the signed step history. Staff have no publish path.
- [x] 3. Public delivery check (`POST /v1/check` on delivery-api): eligibility in the ADR-0015 order, deterministic bucketing, signed deployment and content envelopes, newer roots, 15-minute download URLs, `withdrawn`, `no_update`, `temporarily_unavailable`; `pp_delivery_api` read-only grants inside the request's tenant context; delivery's storage credential presigns reads only; per-address and per-installation rate limits on Valkey with an in-process fallback; `no-store` on every answer.
- [x] 4. Audit, rollback compatibility, high generations, expiry and withdrawal: every create, decision, step, publish, pause and resume audited (refused approvals as denied, refused signatures as failures); rollback refused when the older content can't read the newer data schema; generations stop at 2^63-1; expired steps and roots are never served and block resume; withdrawals reach every installation.

P5 gate (plan) status:
- [x] authorized artifact can be staged, approved and rolled out (integration and live run);
- [x] unauthorized staff and customers blocked (staff API has no deployment routes; viewer, developer, release manager approving, requester approving, token without scope, other tenant all refused);
- [x] 0–100% math consistent (100,000-installation unit test; server answers match `signing.Bucket` for 400 installations; 7 bucket vectors agree in Go, Kotlin and Swift; live 17 of 100 at 20%, 41 of 100 at 50%);
- [x] wrong runtime and old signed generation rejected (device vectors; delivery gives no_update for another runtime and for a device already at the generation; replaced steps can't publish);
- [x] cache isolation and concurrent requests tested (no shared cache, `no-store`, per-tenant answers; 4 concurrent publishes give exactly one winner);
- [x] no claim that a client is usable before P6;
- [x] founder gate review (approved 2026-12-25).

Evidence (2026-12-25, macOS arm64, Go 1.27.5, Kotlin 2.5.0, Swift 6.4, Colima):
- `make vectors`: Go all vectors; Kotlin and Swift 37 of 37 crypto vectors and 7 of 7 bucket vectors each (15 new deployment vectors: valid, withdrawal, altered byte, content key, other tenant's key, channel not delegated, other app, expired, not yet valid, within clock skew, replayed and older generation, other runtime and channel, other content; 3 parse vectors).
- Unit: bucket math over 100,000 installations; fallback limiter (halved local limit, per-key windows, reset); storage config for delivery; authz matrix for the new permissions; CLI percentage parsing and `deploy sign` (matching document signed and sent as an envelope only; another app, update or channel and a rollout above the maximum refused before any request).
- Integration (whole suite passes, migrations up/down/up to 00010): `TestDeploymentApprovalRolloutAndWithdraw` (awaiting approval, step before approval refused, requester and developer refused, wrong digest refused, aged session needs step-up, approve, approve twice aborted, resume of a deployment that never ran refused, step above the envelope refused, 10% cohort matches the bucket function for 400 installations, device-side verification of envelopes and downloaded bytes, growth to 25% keeps the cohort, pause and resume, withdrawal reaches a device outside any cohort, audit); `TestUnprotectedChannelAndRollback` (staging needs no approval, newer deployment supersedes, incompatible rollback refused, compatible rollback served at generation 3); `TestDeploymentSignatureThreats` (6 refused publishes, failures audited, other tenant 404, replaced step can't publish, another step's document refused, 4 concurrent publishes give one winner); `TestDeploymentScopeAndGenerationLimits` (channel outside the root's deployment scope refused, generation 2^63-2 to 2^63-1 works, then refused); `TestDeploymentRolesScopesAndStaff` (viewer refused, release manager creates but can't approve, token without scope 403, unsigned update refused, 3 staff API paths 404); `TestDeliveryIsolationAndLimits` (tenants get their own content, org/app mix and other runtime get no_update, 5 malformed checks refused, 31st check from one installation limited, expired step not served); `TestDeploymentDatabaseGuards` (published step final, payload not writable, generation can't jump, self-approval refused by the database, envelope not widenable, delivery role can't write or read without tenant context).
- Mutation checks, each reverted: step-up check removed, delivery ignoring the rollout bucket, and the envelope ceiling removed each make `TestDeploymentApprovalRolloutAndWithdraw` fail.
- Live, real CLI, customer-api, worker and delivery-api (seeded org, app with channels, token): root, release and signed update as in P4; `deploy create` on staging (approved), step 20% signed and published; 17 of 100 simulated installations offered the update; a downloaded bundle's SHA-256 matches; `no-store`; step 50%: 41 of 100; 60% refused (above the approved 50%); signing with the content key refused (threshold) and audited; pause gives no_update, resume gives update_available again; withdrawal signed and served as `withdrawn`; production deployment waits for approval and refuses a step; all three binaries exit 0 on SIGTERM; no key material or local passwords in the logs.
- Checks: `make lint` (after gofmt and one staticcheck fix), `make race`, govulncheck no vulnerabilities, osv-scanner no issues, `gitleaks dir` on code, tests, docs, infra and migrations no leaks, regenerating changes nothing, `make api-lint` (3 contracts), `make proto-lint`, `make sdk`, `make images`, `make image-check` (5 of 5), `make image-scan` (5 of 5 clean), `make deploy-config`.
- Frontend `pnpm run ci` against a locally packed SDK 0.6.0: 19/19 tasks; customer 82 tests (new: deployments list, deploy form, deployment page with approval, step-up link, requester view, step preparation and pause; percentage rules).

Fixed while building:
- The live run found resume answering 500 for a deployment that never published a step (the step lookup ran before the state check); it now answers 409, with a regression test.
- `patchpilot root create` let deployment keys sign only for production by default, so staging steps were refused; the default is now production and staging, the channels every app has.
- A withdrawn deployment showed "100% of 50%"; the current rollout now comes from the latest activation.
- Sign-in didn't stick in Safari on the local dashboards: the session cookie is `__Host-` and `Secure`, which Safari refuses over `http://127.0.0.1` (Chromium accepts it, so earlier browser checks missed it). With `APP_ENV=development` and an `http://` dashboard origin, the binaries now use the same cookie without the prefix and `Secure` (still HttpOnly, host-only, SameSite). Production and the integration tests keep `__Host-`; unit test `TestPlainHTTPCookieKeepsEverythingButSecure`. Verified in WebKit 27.2 (Playwright 1.66.1, Safari's engine) from `http://localhost:3000` and `http://localhost:3001`: before the fix the callback's cookie was dropped and `GetMe` stayed 401; after it both dashboards show the signed-in member (staff with password and one-time code). Staff sign-in flows expire after 5 minutes, so a slow one-time-code entry ends in "start again" by design.
- delivery-api linked Connect RPC through the rate-limit package, which the import test forbids; the RPC interceptor moved to `rpcx`.

Limitations:
- Every rollout step and metadata refresh needs a CLI run with the deployment key; a delegated service key would be a separate decision.
- Anyone with an app's org and app IDs can call the check and download signed content; content is integrity-protected, not secret.
- `store_update_available` is not implemented.
- SDK 0.6.0 is built but not published; patchpilot-FE asks for 0.6.0 and needs `pnpm install` after the `sdk-v0.6.0` tag.
- No browser check of the new pages with a real session (component tests use the real Connect client).
- Device behavior (persisting generations, activation, fallback) is P6; the integration tests only do what a device will do with the documents.

Changed files (backend): `internal/signing/{deployment,signing}.go` and tests, `docs/spec/vectors/update-protocol-v1.json`, `tests/crosslang/{kotlin,swift}`, `db/migrations/00010_deployments.sql`, `db/queries/{deployments,delivery,tenancy}.sql`, `sqlc.yaml`, `internal/store/{tenantstore,deliverystore}/`, `internal/domain/authz/`, `internal/domain/tenancy/{deployments,deployment_steps,api_tokens}.go`, `internal/domain/delivery/`, `internal/platform/{config/storage*.go,objstore/objstore.go,ratelimit/{fallback*,http}.go,rpcx/ratelimit.go}`, `internal/transport/customer/{deployment_rest,deployment_rpc,auth_handlers,rpc_errors,mount}.go`, `internal/transport/delivery/`, `internal/transport/admin/mount.go`, `internal/cli/{cmd_deploy,cmd_root,run}.go` and tests, `internal/archtest/boundaries_test.go`, `cmd/{customer-api,worker,delivery-api}/main.go`, `api/{customer,delivery}.v1.yaml`, `proto/patchpilot/customer/v1/deployment.proto`, generated code, `sdk/ts/package.json`, `tests/integration/deployments_{setup,flow,threats}_test.go` and updates to `api_token_test.go`, `privileges_test.go`, `signing_setup_test.go`, `infra/deploy/{compose.yaml,local.env,production.env.example}`, `infra/docker/image-check.sh`, `Makefile`, `.env.example`, `README.md`, `docs/adr/0015-deployments-approvals-and-delivery.md`, `docs/security/p5-deployments.md`, `docs/spec/update-protocol-v1.md`, this file. Frontend: `src/api/{customer/index.ts,errors.ts,errors.test.ts,package.json}`, `src/customer/app/sign-in-card.tsx`, `src/customer/app/orgs/[orgId]/{queries.ts,create-api-token-form.tsx}`, `src/customer/app/orgs/[orgId]/apps/[appId]/{app-detail.tsx,app-detail.test.tsx,deployment-list.tsx,deployment-list.test.tsx,deployment-rules.ts,deployment-rules.test.ts,deployment-state.tsx}`, `.../updates/[updateId]/{update-detail.tsx,update-detail.test.tsx,deploy-form.tsx,deploy-form.test.tsx}`, `.../deployments/[deploymentId]/`.

Next proposed step: the P5 gate review, approval to publish SDK 0.6.0, and the ADR-0005 external review (needed before P6). Then P6 (bare React Native SDK and the first real OTA), which needs a physical Android device and an online iPhone with a developer account (R4).

## P6

Milestone: P6
Status: VERIFIED. All five plan items built and run on 2026-12-25: physical Android release build end to end, iOS on the simulator. Founder approved the gate on 2026-12-25 and deferred the physical iPhone test.
Owner: founder

Founder decisions, 2026-12-25: P5 gate approved. Build all of P6 on the founder's test devices with local test keys before the ADR-0005 external review; no customer app turns updates on until that review is done. iOS on the simulator for now: the only Apple teams on the build machine belong to companies (Secure Link Services Limited, Prime Bank PLC), and the paired iPhone 13 isn't the founder's. After the P6 gate, P7 telemetry comes next so the dashboard gets real usage charts.

Design: ADR-0016. Security and test note: `docs/security/p6-react-native-sdk.md`. SDK docs and support matrix: `sdk/react-native/README.md`. Sample walkthrough: `examples/bare-rn/README.md`. Explainer page: https://claude.ai/artifact/Utsc4tGY8kWLYYoDN9nZPb (private until shared).

Plan items:
- [x] 1. Bare RN sample with embedded bundle and trust root: React Native 0.89.1, Hermes compiler 260318099.0.9, New Architecture, no Expo, created with the community CLI (`examples/bare-rn`). Android and iOS release builds pass. The host hooks from ADR-0008 work unpatched: Android passes `PatchPilot.bundleFile()` as `jsBundleFilePath`, iOS returns `PatchPilot.shared.bundleURL()` from the factory delegate. `patchpilot embed` registers the runtime at build time (new `POST /v1/apps/{appId}/runtimes`, idempotent, `releases:write`) and writes the embedded target, delivery URL and root outside `android/` and `ios/`, so the fingerprint doesn't change.
- [x] 2. TS API and native Kotlin/Swift updaters: TurboModule (`check`, `getStatus`, `markHealthy`); strict JSON readers, verification on `java.security` and CryptoKit, atomic state under a file lock, staged files renamed into place, active pointer, embedded fallback that never changes.
- [x] 3. Artifact generator and CLI path: `patchpilot bundle` runs React Native's `bundle` and the project's `hermesc` (`-O -emit-binary`), writing assets laid out for a file-loaded bundle; `update create`, `deploy create` and `deploy step` publish it. Android vertical slice first on the physical device, then iOS.
- [x] 4. Check, download, apply, health and recovery: check at launch and on demand, download over https (loopback http for local tests) with streamed size and SHA-256 checks, apply on the next cold start, `markHealthy` plus a 5-second window promotes, two unconfirmed starts quarantine; offline and failed downloads change nothing. Diagnostics through `getStatus()` (events are P7).
- [x] 5. Tests: native dependency change refused, compatible JS and asset change, tamper and replay, crash before health, network and download interruption, store binary upgrade, startup cost on a mid-range phone. Interrupting a download half way and tampering files on the phone itself were covered in the engine scenarios only (a release build's storage can't be changed without root).

P6 gate (plan) status:
- [x] reproducible compatible signed update changes an already installed bare RN sample on a physical Android release build;
- [ ] the same on a physical iOS release build: deferred by founder decision 2026-12-25 (simulator release build passes). Must pass before any iOS customer launch; tracked in P12. Needs a personal Apple team and https the phone trusts;
- [x] failed patch safely falls back (Android device and iOS simulator);
- [x] manifests and signatures independently verified (Go, Kotlin and Swift run all 50 vectors and 7 bucket vectors);
- [x] no native-code replacement (Hermes bytecode and allowlisted assets only; updates bound to the native runtime);
- [x] support and policy constraints documented (SDK README support matrix, ADR-0016, store policy items SP1 to SP4 still open in `docs/security/policy-and-licensing-review.md`);
- [x] founder gate review (approved 2026-12-25, physical iOS deferred).

Evidence (2026-12-25, macOS arm64, Go 1.27.5, Xcode 27.0, JDK 17, NDK 28.2, Node 26.13.1):
- Physical Android: Samsung Galaxy A34 (SM-A346E), Android 16, arm64-v8a, release APK, local delivery API and object store over `adb reverse`, channel staging. Store build ran the embedded bundle; update 1 downloaded, verified and ran after a cold start, then was promoted (status shows nothing waiting); update 2 with a new image (`drawable-mdpi/assets_badge.png`) ran with the image from the downloaded folder; update 3 threw while loading, crashed on starts 1 and 2, and start 3 ran update 2 with "wasn't confirmed healthy after 2 starts"; a redeploy of update 2 at generation 4 changed nothing on the device (no download), and its withdrawal at generation 5 sent the app back to the store bundle; an update for a runtime with a native change (`strings.xml`) was never offered (no_update); with no route to the delivery API the check failed with a network error and nothing changed; with the object store unreachable nothing was staged, and the next check staged update 4; reinstalling the APK dropped downloaded updates and reset the generation to 0.
- Startup on the A34, 5 cold starts each: choosing and re-verifying the bundle takes 10 to 11 ms with the embedded bundle and 6 to 11 ms with an update (1.17 MB Hermes bundle plus assets); first frame 308 to 393 ms embedded and 246 to 292 ms on an update (`am start -W`).
- iOS simulator (iPhone 18 Pro, iOS 27, Release configuration): store build ran embedded; update 1 with the image ran after the launch-time check and a restart; a crashing update ran twice and then the app went back to update 1; a redeploy and its withdrawal sent it back to the store bundle at generation 4.
- `make sdk-test`: Kotlin core 50 of 50 vectors and 7 of 7 buckets, engine 27 scenarios 0 failures; Swift core `swift test` 2 tests (all vectors and buckets; the same engine scenarios) 0 failures.
- `make integration`: whole suite passes, including `TestRuntimeRegisteredAtBuildTimeIsReusedByTheRelease` (201 then 200 with the same runtime, release reuses it, 403 without scope, 400 for JSC, 404 for another tenant, one audit event).
- `make lint`, `go test ./...`, `make api-lint`, `make generate` (no changes), govulncheck (no vulnerabilities), gitleaks on the SDK, sample, CLI and ADRs (the only findings are the git-ignored local test keys in `examples/bare-rn/.keys`).
- Frontend (same day, not P6 scope): staff console fixes; staff roles on `/staff`, rows that stack on phones, roles as chips with an inline revoke confirmation, the Next dev badge moved off the sidebar footer. `pnpm run ci` 19 of 19. Local Keycloak showed its default theme because its theme mount went stale; recreating the container fixed it.

Fixed while building:
- Swift's empty array casts to any element type, so the state writer saved an empty root list as `{}` and the next load reset the engine; objects are now only non-empty pair lists.
- `java.util.Base64`, `java.time` and `Long.remainderUnsigned` need Android 8; the core uses its own strict Base64, hand-parsed RFC 3339 times and Kotlin unsigned math so it runs on Android 7.
- The iOS module's public header pulled React's C++ codegen headers into the Swift module; the TurboModule interface now lives in the `.mm`.
- A symlinked `file:` SDK made Metro and TypeScript resolve `react-native` from the SDK folder; the sample installs it as a packed copy (`install-links`).
- The sample said "Update downloaded" for a rollout step of the update already running, and "up to date" while an update waited; both corrected.

Limitations:
- Physical iOS untested (gate item open).
- Health detection is imperfect: breakage after the 5-second window isn't caught, and a swipe-away counts as a start.
- No device telemetry until P7; the dashboard shows deployments, not adoption.
- SDK 0.1.0 and dashboard SDK 0.6.0 are unpublished.
- The ADR-0005 external review must finish before any customer app turns updates on.

Changed files: `api/customer.v1.yaml`, `internal/domain/tenancy/releases.go`, `internal/transport/customer/app_rest.go`, generated code, `internal/signing/root.go` and `selfsigned_test.go`, `internal/cli/{cmd_embed,cmd_bundle,embed_test,run}.go`, `tests/integration/runtime_register_test.go`, `sdk/react-native/` (Kotlin, Swift, TypeScript, podspec, README, tests), `examples/bare-rn/`, `Makefile` (`sdk-test`), `docs/adr/0016-react-native-sdk.md`, `docs/security/p6-react-native-sdk.md`, `docs/spec/update-protocol-v1.md`, this file. Frontend: `src/admin/app/{admin-nav,admin-shell,staff-home,staff-list,staff-row,staff-roles-page,role-chip}.tsx`, `src/admin/app/staff/page.tsx`, `src/admin/app/staff-home.test.tsx`, `src/config/next.js`.

Next proposed step: the P6 gate review. Then P7 (device events, release health and usage charts in the dashboard). Physical iOS needs a personal Apple Developer team, and https the phone trusts for the delivery API (a hosted pilot, or a local CA installed on the phone).

## P7

Milestone: P7 Telemetry, analytics and release health
Status: VERIFIED. Every slice is built and its checks pass; founder approved the gate on 2026-12-25.
Owner: founder
Approved slice: all of P7 (founder, 2026-12-25: "start p7", building the whole phase before one review)
Dependencies: P5, P6

Slices:
- [x] 1. Ingest and rollups: `POST /v1/events` on delivery-api (at most 100 events and 64 KiB, strict decoder, 600 a minute per address and 10 batches a minute per installation), deduplicated by event ID, device times clamped and events over 7 days dropped; migration 00011 (`device_events`, dirty days, daily installs, daily funnel, app status, platform totals, guardrail columns, forced RLS, narrow grants and worker policies); a worker rollup every minute that recomputes dirty app-days from raw events in one transaction; daily retention job (90 days after receipt). SDK: `patchpilot embed --telemetry`, a bounded event queue in Kotlin and Swift (200 events), session, download, failed download, first start, healthy and rolled-back events, one batch sent after each check, `setTelemetryEnabled()` in JavaScript.
- [x] 2. Read API and dashboard: `customer.v1.Analytics` (customer RPC, `AnalyticsService` before ADR-0018: `GetAppUsage` for 1 to 90 days, `GetUpdateHealth`, `DeleteInstallationData`). Customer dashboard: a Usage section on the app overview (active installations on the latest reported day, Android and iOS split, a 30-day daily chart, installations per update), a Health section on signed updates (downloaded, started, healthy, rolled back; rates only from 500 started), compute time shown as staleness. Frontend repo, uncommitted.
- [x] 3. Guardrails and staff views: `SetDeploymentGuardrail` (maximum rollback rate and a minimum of 100 to 1,000,000 started installations, deployment-manage role, audited); after each recompute the worker pauses an active guarded deployment that trips it and writes a system audit event; nothing rolls back automatically. Guardrail panel on the deployment page. `admin.v1.Operations/GetPlatformUsage` for operations, security and staff admins from a table with no tenant columns; platform usage on the staff home. Alerts (email, Slack, webhooks) are not built.
- [x] 4. Load and recovery: `TestTelemetryUnderLoad` (traffic, duplicates, noisy tenant, late events, failed rollup, privacy deletion).

P7 gate (plan) status:
- [x] real device events reflected correctly: the same events the SDK engine sends (Kotlin and Swift scenarios) are ingested and rolled up exactly by the integration tests. Not yet shown with the sample app on the physical Android phone;
- [x] denominator and staleness displayed: rates name the started count and show only from 500; usage and health show the last compute time; empty and "not enough data" states;
- [x] no double count: retried batches store nothing, recomputes are idempotent, each installation counts once a day, load test counts exact;
- [x] control guardrails can safely stop expansion: pause only with a customer-set guardrail, only above the sample, audited, never a rollback;
- [x] staff has aggregate-only access: platform totals only, role-gated and audited, no staff route or grant reaches tenant events or rollups;
- [x] founder gate review (approved 2026-12-25).

Evidence (2026-12-25, macOS arm64, Go 1.27.5, local stack under Colima):
- `make integration` (fresh database, migrations up, down, up to version 11): whole suite passes. New: `TestEventsAreStoredOnceAndMarkTheirDays`, `TestEventsFromAnotherTenantAreNotStored`, `TestMalformedEventBatchesAreRefused` (13 cases plus a 70 KiB body), `TestEventBatchesAreRateLimitedPerInstallation`, `TestDeliveryRoleCannotReadEvents`, `TestRollupCountsInstallationsOnceADay`, `TestAnalyticsReadsAreTenantScoped`, `TestGuardrailPausesOnlyWhenTheCustomerAskedForIt`, `TestStaffSeeOnlyPlatformTotals`, `TestTelemetryUnderLoad`; `TestTenancyTablesAreCustomerOnlyAndAuditIsAppendOnly` now pins delivery's four runtime columns.
- Load test: 530 requests storing 40,000 events in 1.2 to 1.3 s (about 30,000 events a second with the race detector), 0 refused, 100 resent batches stored nothing, the noisy installation limited 20 of 30 times, exact counts after a cancelled rollup and a deletion of 800 events.
- `make sdk-test`: Kotlin 50 of 50 vectors, 7 of 7 buckets, engine scenarios 0 failures (now with 13 telemetry checks); Swift 3 tests, 0 failures (new `testTelemetry`).
- `make lint`, `make test` (new unit tests: `ValidEvent`, `eventTime`, `Tripped`, `recomputable`), `make api-lint`, `make proto-lint`, `make generate` (output is this change only), govulncheck (no vulnerabilities). gitleaks: no new findings; the only hits are the git-ignored local example keys and lock-file hashes in `examples/bare-rn` noted in P6.
- Frontend `pnpm run ci`: 19 of 19 tasks (customer 119 tests, admin 16, ui 20, api 11). New component tests for the usage section, update health, guardrail panel, staff platform usage and the chart pieces.

Fixed while building:
- sqlc doesn't know multi-argument `unnest`, so the batch insert zips single-argument `unnest` calls in one select list.
- A second platform enum in the delivery contract made the generator rename the existing constants; both now use one `Platform` schema.
- Workers started by other integration tests run the periodic rollup on start, so tests assert recomputed results, not the transient dirty-day table.

Limitations and risks:
- Not yet run end to end on the physical phone with the sample app (embed with `--telemetry`, check, see the chart). The charts were checked by component tests, not by eye against real data.
- Guardrails can be tripped by someone who fakes enough installation IDs for an app; the effect is a pause a member can resume.
- Funnel totals add days; failed downloads are labelled as reports.
- No alerts; tier-based retention waits for P8; events live in one unpartitioned table.
- RPC 0.8.0 is published (`sdk-v0.8.0`, 2026-12-25) and the frontend installs it from GitHub Packages. The React Native SDK 0.1.0 is unpublished.
- Security note: `docs/security/p7-telemetry.md`.

Changed files (backend): `docs/adr/0017-telemetry-and-release-health.md`, `docs/security/p7-telemetry.md`, `db/migrations/00011_telemetry.sql`, `db/queries/{delivery,worker,analytics,staff}.sql`, `sqlc.yaml`, `api/delivery.v1.yaml`, `proto/patchpilot/customer/v1/{analytics,deployment}.proto`, `proto/patchpilot/admin/v1/operations.proto`, generated code, `internal/domain/delivery/events{,_test}.go`, `internal/domain/tenancy/{analytics,deployments}.go`, `internal/domain/staffroles/platform.go`, `internal/transport/delivery/{events,mount}.go`, `internal/transport/customer/{analytics_rpc,deployment_rpc,mount}.go`, `internal/transport/admin/{operations_rpc,mount}.go`, `internal/worker/{telemetry,telemetry_test,worker}.go`, `cmd/worker/main.go`, `internal/cli/cmd_embed.go`, `go.mod`, `sdk/ts/package.json` (0.7.0), `sdk/react-native/` (Kotlin and Swift `Events`, engines, modules, TypeScript API, tests, README), `tests/integration/{events_setup,events_ingest,telemetry_rollup,telemetry_guardrail,telemetry_staff,telemetry_load,privileges}_test.go`, this file. Frontend: `src/ui/charts/`, `src/ui/package.json`, `src/api/{customer,admin}/index{,.test}.ts`, `src/api/package.json`, `pnpm-workspace.yaml`, `src/customer/app/dates.ts`, `src/customer/app/orgs/[orgId]/queries.ts`, `.../apps/[appId]/{usage-section,usage-rules}{,.test}.ts(x)`, `app-detail.tsx`, `updates/[updateId]/update-health{,.test}.tsx`, `update-detail.tsx`, `deployments/[deploymentId]/guardrail-{panel,rules}{,.test}.ts(x)`, `deployment-detail.tsx`, `src/admin/app/platform-usage{,.test}.tsx`, `staff-home.tsx`.

Next proposed step: P8 (billing and usage metering), which needs the payment provider decision (ADR-0007). Still worth doing first: one physical-phone run (embed the sample with `--telemetry`, launch, check, and see the session and download reach the Usage chart).

## P8

Milestone: P8 Billing and usage metering
Status: VERIFIED. Founder approved the gate on 2026-12-25 after the Paddle sandbox run. Merchant payout and fees for a Bangladesh-based business (R6) stay open and block a paid launch, not P9.
Owner: founder
Approved slice: all of P8 (founder, 2026-12-25: "continue complete p8"). Founder decisions the same day: Paddle; no sandbox account yet; the §10 tiers seeded as plan version 1.
Dependencies: P2, P7

Slices:
- [x] 1. Plans, ledger, quota and grace: migration 00012 (`plans` immutable once published by column grants and a trigger, `subscriptions`, `usage_ledger` keyed by (org, app, installation, update), `billing_events`, `billing_transactions`, `billing_adjustments`; forced RLS and narrow grants). The rollup worker adds a ledger row for each installation that reports `update_healthy` for an update with a published activate step, once ever. Entitlements are checked in the same transaction as the change: apps, seats (approvers take no seat), new deployments after a month over quota plus 7 days (rollbacks, steps, pause, resume, withdraw and delivery never consult billing), analytics read window by plan. Past due keeps the plan 14 days.
- [x] 2. Paddle adapter and webhooks: `internal/domain/billing` on Paddle's official Go SDK v4.2.0: checkout (server-made transaction with `custom_data.org_id`), change plan (prorated), customer portal, invoice PDF link, subscription read. `POST /v1/billing/paddle/webhook` on customer-api verifies the signature (5 minutes tolerance, 1 MiB), stores each event once and queues it; the worker applies subscription, transaction and adjustment events newest-first, fails unusable ones with a reason, sweeps pending events every minute and reconciles live subscriptions daily. `customer.v1.Billing` RPC (plans, billing page data, checkout, change plan, portal, invoice link). Paddle keys are optional; without them paid actions answer unavailable.
- [x] 3. Staff finance: `admin.v1.Finance` (plan versions; propose; approve by a second billing staff member with a sign-in under 10 minutes; set a price once; subscription states by organization ID; refunds; list-price MRR estimate; failed events and retry). Frontend: customer Billing page (plan, meters, monthly history, plan table with checkout or switch, invoices, quota notice), staff Finance page, and the customer sidebar regrouped (below).

P8 gate (plan) status:
- [x] sandbox subscribe/renew/change/cancel/failed payment/refund cases, run against the Paddle sandbox on 2026-12-25 (details under "Paddle sandbox gate run" below); still also covered by `TestSubscriptionLifecycleFromWebhooks`;
- [x] validated ledger and no double counting: `TestLedgerBillsEachHealthyActivationOnce`;
- [x] entitlement enforced server: `TestFreePlanLimitsAppsSeatsAndAnalytics`, `TestLapsedPlanAndQuotaNeverStopValidUpdates`, `TestBillingTablesAreNarrow`;
- [x] canceled subscription preserves valid existing update and emergency rollback: `TestLapsedPlanAndQuotaNeverStopValidUpdates`;
- [ ] merchant payout and fees verified before paid launch (R6);
- [x] founder gate review (approved 2026-12-25).

Evidence (2026-12-25, macOS arm64, Go 1.27.5, local stack under Colima):
- `make integration` (fresh database, migrations up, down, up to version 12, race detector): whole suite passes. New: `TestWebhooksAreVerifiedAndStoredOnce` (wrong secret, old and future timestamps, no header, signed garbage 400, 1 MiB body 413, 3 deliveries store 1), `TestSubscriptionLifecycleFromWebhooks` (roles on checkout, plan unchanged until the webhook, duplicate and older events, change plan, renewal invoice, cross-org invoice NotFound, refund, past due with grace then Free, paid again, reconciliation, portal, cancel, unknown price, unknown org, cross-org subscription, ignored type), `TestLedgerBillsEachHealthyActivationOnce`, `TestFreePlanLimitsAppsSeatsAndAnalytics`, `TestLapsedPlanAndQuotaNeverStopValidUpdates`, `TestStaffFinanceIsRoleGatedAndTwoPerson`, `TestBillingTablesAreNarrow`. Test organizations made by `newOrgFor` now start on Business through the worker's policy so earlier tests keep their teams; billing tests use `newFreeOrgFor`.
- `make lint`, `make test` (new: billing plans, events, Paddle adapter against a local fake, `LoadPaddle`, authz billing permissions), `make api-lint`, `make proto-lint`, `make deploy-config`, govulncheck (no vulnerabilities), gitleaks (no leaks). TypeScript RPC package 0.9.0 builds (`make sdk`); not published.
- Frontend `pnpm run ci`: 19 of 19 tasks (customer 133 tests, admin 24, ui 20, api 15), checked against a locally packed 0.9.0 tarball. Screenshots of the regrouped sidebar on the running dev console (dark 1440 px, light 390 px).

Customer sidebar regrouped (founder request 2026-12-25, after looking at another OTA console; ideas taken, look not copied): the brand mark and organization switcher are one header row; Overview on top (the nav item was also called "Apps", like the group below it); the Apps list in the middle; an Organization group (Members, Billing, API tokens, Settings, each only for roles that can use it) pinned above the API status.

Fixed while building:
- Paddle's generated header check for a required `Paddle-Signature` failed staticcheck; the header is optional in the contract and the handler answers 401 without it.
- A new `unavailable` code in `@patchpilot/api/errors` would have bypassed screens' generic `other` copy and the session's one retry on outages; both now include it.

Limitations and risks:
- Nothing has run against Paddle. Before any paid launch: sandbox runs of every gate case, the default payment link set in Paddle, price IDs attached by billing staff, and seller onboarding, payouts and fees for a Bangladesh-based business (R6).
- Billing counts depend on self-reported `update_healthy` events (R15).
- Running dev servers on this machine still run the old binaries; the Billing page shows a load error there until customer-api and the worker are rebuilt and migration 00012 is applied.
- Overage billing, spend caps, usage alerts, tax display and multi-currency prices are not built. An organization without a subscription follows the current published Free version.
- Frontend: `@sohantalukder/patchpilot-rpc` 0.9.0 is referenced but unpublished; after `sdk-v0.9.0` is published, run `pnpm install` and commit the lockfile. Frontend changes are uncommitted.
- Security note: `docs/security/p8-billing.md`.

Changed files (backend, P8 core): `docs/adr/0019-billing-plans-ledger-and-paddle.md`, `docs/security/p8-billing.md`, `db/migrations/00012_billing.sql`, `db/queries/{billing,worker,staff}.sql`, `sqlc.yaml`, `api/customer.v1.yaml`, `proto/customer/v1/{billing,analytics}.proto`, `proto/admin/v1/finance.proto`, generated code, `internal/domain/billing/`, `internal/domain/authz/authz{,_test}.go`, `internal/domain/tenancy/{billing,entitlements,analytics,apps,deployments,invitations,members,service}.go`, `internal/domain/staffroles/{finance,staffroles}.go`, `internal/platform/config/paddle{,_test}.go`, `internal/transport/customer/{billing_rpc,billing_webhook,analytics_rpc,mount,rpc_errors,server}.go`, `internal/transport/admin/{finance_rpc,mount,staff_rpc}.go`, `internal/worker/{billing,telemetry,worker}.go`, `cmd/{customer-api,worker}/main.go`, `go.mod`, `go.sum`, `sdk/ts/package.json` (0.9.0, billing and finance exports), `.env.example`, `infra/deploy/{compose.yaml,production.env.example}`, `tests/integration/{billing_setup,billing_ledger,billing_entitlements,billing_webhooks,billing_staff,privileges,org_flow,signin_setup,artifacts_setup}_test.go`, this file. Frontend: `src/api/{customer,admin}/index{,.test}.ts`, `src/api/errors.ts`, `src/api/package.json`, `src/customer/app/{customer-nav,org-switcher,permissions,routes,action-error,session}*`, `src/customer/app/orgs/[orgId]/{queries.ts,billing/}`, `.../apps/[appId]/usage-section{,.test}.tsx`, `src/admin/app/{admin-nav,session,finance-*,plan-versions,billing-events}*`, `src/admin/app/finance/page.tsx`.

Console overview pass (founder, 2026-12-25, after comparing with Shorebird; research covered Shorebird, Expo EAS Update, Capgo, App Center CodePush, Revopush, Stallion and Sentry release health):
- Free plan version 1 now has 3 seats (founder decision; migration 00012 changed before any deployment, dev database re-applied).
- `customer.v1.Billing/GetUsage` for every member: plan, activations against the limit, apps, seats, per-app activations, reset date. Invoices, checkout and the portal stay owner/billing only. Integration: a developer reads usage but not billing; a stranger gets NotFound.
- Errors: the console now shows the API's own problem detail (ADR-0018) for refused actions; plan-limit refusals say which limit and what to do (no more "Something went wrong" on a full plan).
- Purchase: paid plans always offer Choose/Switch to owners and billing members. Without Paddle keys the API says checkout isn't connected. New `/checkout` page in the customer console is Paddle's default payment link (Paddle.js opens the `_ptxn` checkout; `return` goes back to a local path only); `Permissions-Policy` allows payment only for Paddle's checkout origins. Setup steps: `docs/ops/billing-paddle.md`.
- Org home: plan badge, role · apps · members, a hold banner for every member, apps with search, platform filter and sort, each app showing what every channel serves now and this month's activations, and a usage panel.
- App view: the sidebar becomes app-scoped ("All apps", app switcher, Overview, Deployments, Updates, Releases, Runtimes; the top tabs are gone). The app overview shows active installations with the change from a week earlier and the platform split, update coverage (share of the latest day's installations on a live update), activations this month, installations per day, a Live now list with rollout bars and Manage links, and store releases with the latest update per runtime. Empty states say why there is no data.
- Help links (Docs, GitHub issues, Discord) at the foot of the customer and staff sidebars. Docs points at the public site; GitHub issues and Discord open the docs' support page until `NEXT_PUBLIC_ISSUES_URL` and `NEXT_PUBLIC_DISCORD_URL` are set (the founder will provide the Discord invite; a public issues repository doesn't exist yet).
- Not built from the research: per-release adoption (needs a rollup by runtime), deploy markers on charts, a channel change history, usage threshold emails, a status page link.
- Evidence: `make lint`, `make test`, `make integration` (whole suite) pass; frontend lint, typecheck, test and build pass for every package except the public site, where the docs are being written.

Console layout redesign (founder, 2026-12-25: the sidebar layout read as a copy of Shorebird's; research covered Vercel, Netlify, Railway, Render, Expo EAS, LaunchDarkly, GitHub, Sentry and Firebase; founder chose "top bar + channels"):
- Customer console has no sidebar. A top bar holds the mark, `Org / App` breadcrumb switchers, a ⌘K command palette (Radix dialog, no new dependency), an approvals inbox for approver roles, a help menu (Docs, GitHub issues, Discord as a list, plus the API status) and the account menu. The current organization's or app's pages are tabs under it. The staff console keeps its sidebar.
- Org home: header with plan chip and Register app, a quota line from 80% of the month's activations (the hold banner past the limit), and a dense apps table (platforms, production, staging, activations). The right-hand usage panel is gone; meters stay on Billing.
- App page, channel first: one row per channel and platform with the live update, rollout bar, rollback rate (from 500 started), inline Pause/Resume and Manage, waiting approvals, and "Store build only" when nothing is live; then a fleet strip (active installations with week change and platform split, coverage, activations, daily chart), releases and recent activity.
- Public docs at `/docs` on the site (nine pages written from the repo's facts; support page says GitHub issues and Discord are coming soon).
- Evidence: frontend lint, typecheck, test and build pass for every package (customer 148 tests, ui 23, admin 24, api 17, config 17, web 29); screenshots at 1440 px dark and 390 px light with no horizontal overflow and no console errors.

Approval switch, update numbers and the apps-tree sidebar (founder, 2026-12-25):
- Owners turn two-person approval on or off per channel (sign-in within 10 minutes, audited; ADR-0015 amendment, migration 00013 drops the "production must be protected" rule). A switch on each channel row of the app overview, owners only.
- Updates are numbered per app and platform; the console shows "Update #12" and "production · Android · Update #12" and keeps IDs behind "Copy ID" buttons (the CLI command that needs an ID still shows it).
- Customer console back to a sidebar, our own design (founder chose "apps tree" over a top bar): search and approvals inbox on top, Home, every app as a tree with its pages nested under it and a live dot, Workspace pages by role, then Help (Docs, Issues, Discord, API status) and one organization-and-account menu at the foot. The top-bar shell, breadcrumbs and tabs were removed.
- Evidence: `make lint`, `make test`, `make integration` (whole suite; new `TestUpdatesAreNumberedAndOwnersChooseChannelApproval`) pass; frontend lint, typecheck, test and build pass for every package (customer 146 tests); screenshots of the running console without console errors or horizontal overflow.

Paddle sandbox gate run (2026-12-25, local stack, console reached through a cloudflared quick tunnel):
- Setup: sandbox API key and notification secret in `.env`; products and monthly USD prices created through Paddle's API (Starter `pri_01map7h21q81cnfhagadf9cf4r`, Pro `pri_01map7h2renqdjr434aaha4q2q`, Business `pri_01map7h3eeg4w0r5bp5r5v42x7`, quantity fixed at 1); a local `billing-staff` Keycloak user was granted `billing` by dev-staff through `admin.v1.Staff` and attached the prices through `admin.v1.Finance/SetPlanPrice` (a second set is refused); the notification destination is subscribed to subscription, transaction and adjustment events with simulation traffic allowed; Free plan version 1 now has 500 activations (founder, same day; migration 00012 changed before any deployment, dev database re-applied).
- Subscribe: founder paid a Starter checkout with a test card; every webhook (transaction created → paid → completed, subscription created and activated) verified and processed; subscription active.
- Change: Starter → Pro → Business from the Billing page; `subscription.updated` applied within seconds.
- Renewal: Paddle's `subscription_renewal` simulation on the real subscription; 7 events delivered and applied. Paddle reuses the current transaction and period, so this proves delivery and idempotent apply, not a period rollover (that stays covered by the integration test).
- Failed payment: the same simulation with `payment_outcome: failed`; past due, then paused after dunning, applied in order.
- Refund: full refund adjustment through Paddle's API; `adjustment.created` recorded against the org and invoice (pending Paddle's approval).
- Cancel: scheduled cancel set `cancel_at`; immediate cancel processed (`subscription.canceled`, org back to Free); the founder then subscribed to Pro again.
- Fixed during the run: simulated events (`ntfsimevt_` IDs) were refused; now accepted on the sandbox only and refused live (`Paddle.Admit`, migration check, OpenAPI pattern, staff retry); Paddle's "no default payment link" error was a 500 and is now `unavailable` with its reason; the Next dev server blocked its scripts on the tunnel host (`DEV_TUNNEL_HOSTS`); checkout's way back now uses `NEXT_PUBLIC_CONSOLE_ORIGIN` when set and returns automatically after payment; the plan table re-reads billing until Paddle confirms a change, shows Upgrade/Downgrade instead of Switch, a spinner on the plan being changed with the others disabled, and a toast (`@patchpilot/ui/toast`, Radix Toast) once confirmed.
- Checks: `make lint`, `make test`, `make integration` (whole suite) pass; frontend lint, typecheck and test pass for customer (147), ui (22 + toast), config (18).
- Limits: the local subscription row can show a simulated state until the next real event or the daily reconciliation; the quick tunnel's address changes on restart (update the Paddle payment link and destination).

Next step: P9 (founder, 2026-12-25: "approve p8 gate, commit and start p9"). Seller eligibility for a Bangladesh-based business (R6) is still open.

## P9

Milestone: P9 Staff app, customer workflows and integrations
Status: VERIFIED. Founder approved the gate 2026-12-26 ("approve P9 gate"). All slices built and verified. Started 2026-12-25 (founder: "approve p8 gate, commit and start p9").
Dependencies: P2–P8 (verified).

Already in place from earlier milestones: staff directory and roles (P2), staff Finance and billing-event retry (P8), platform usage totals (P7), API tokens (P2.4), admin-api on a private listener with its own database role and staff OIDC client, no impersonation path.

Slices:
- [x] 1. Support access grants (ADR-0020): a support staff member requests access to one organization with a purpose; an owner consents with an expiry (at most 72 hours); while active, staff get a read-only view of that organization's apps, deployments and audit; owners revoke at any time; every step is audited on both sides. No grant, no access.
  Evidence (2026-12-25): migration 00014 (up, down, up); `make lint`, `make test`, `make proto-lint`, `make integration` (whole suite) pass, new `TestSupportGrantsNeedConsentAndEnd`, two privilege tests tightened to whole-row reads; frontend lint, typecheck and test pass (customer 151, admin 30, api 17), new `support-access`, `support-page` and `support-view` tests. RPC package 0.9.0 (unpublished) gains `admin/v1/support` and `customer/v1/support`. Security note: `docs/security/p9-support-grants.md`.
- [x] 2. Incident containment (ADR-0021): security or operations staff hold an active deployment paused with a reason; the customer can't resume until security releases it, can still withdraw, and sees who held it and why; audited on both sides; staff never publish, resume or sign. Blocking an update everywhere was left out (a hold per deployment covers it).
  Evidence (2026-12-25): migration 00015 (up, down, up); `make lint`, `make test`, `make integration` (whole suite) pass, new `TestIncidentHoldsPauseUntilSecurityReleases`; frontend lint, typecheck and test pass (customer 152, admin 34, api 17), new `incidents-page` test and a held-deployment case in `deployment-detail`. Security note: `docs/security/p9-incident-holds.md`.
- [x] 3. Audit views: staff audit log (`admin.v1.Audit/ListStaffAudit`, staff admins and security, refusals audited) and the customer Activity page (owners, admins) on `ListAuditEvents`, which now names the actor in words (member, API token or "PatchPilot") so the console shows no IDs.
  Evidence (2026-12-25): `make lint`, `make test`, `make integration` (whole suite) pass, new `TestAuditViewsNameTheActor`; frontend lint, typecheck and test pass (customer 155, admin 36, api 17), new `activity-page`, `activity-rules` and `audit-page` tests. Known flaky: `TestLedgerBillsEachHealthyActivationOnce` failed once ("used 1, want 2" after a recompute) and passed on the next full run; to investigate.
- [x] Founder change (2026-12-25), between slices 3 and 4: the channel approval switch needs no fresh sign-in; the console confirms turning it off in a dialog. Turning approval off waives it for deployments already waiting on that channel (approved, `approval_required` false, audited `deployment.approval_waived`), so an already-pushed patch rolls out; nobody is recorded as their approver, so the two-person check stays intact. Migration 00016 grants `UPDATE (approval_required)`. Evidence: `make integration` (whole suite) with the updated `TestUpdatesAreNumberedAndOwnersChooseChannelApproval`; customer `app-detail` test covers the dialog (cancel sends nothing, confirm sends once).
- [x] 4. Safe jobs: operations, security and staff admins list failed, retrying or cancelled worker jobs (`admin.v1.Jobs`), never their arguments; only operations retry, one at a time, through `staff_retry_job` (migration 00017, mirrors River's JobRetry) and only for the seven idempotent kinds; audited.
  Evidence (2026-12-25): migration 00017 (up, down, up); `make lint`, `make test`, `make integration` (whole suite) pass, new `TestStaffRetryOnlySafeFailedJobs` (arguments hidden, role checks, unknown kind refused, admin role can't update jobs directly); frontend admin 39 and api 17 tests pass, new `jobs-page` test.
- [x] 10. Debug logs and crash logs (ADR-0022, founder request 2026-12-25; plan approved): every request and response (redacted bodies), every log line and every crash from the four services and three web apps, kept in `ops.*` (migration 00018), read by security and operations in the staff console (Logs, Crashes), audited; 14/90-day retention job.
  Evidence (2026-12-25): migration 00018 (up, down, up); `make lint`, `make test`, `make integration` (whole suite with every test server capturing) pass, new `TestRequestsLogsAndCrashesAreKeptRedacted`; unit tests for redaction, the sink, the slog tee and the client-errors handler, with `-race`; frontend lint, typecheck, test and build pass (customer 155, admin 45, web 31, ui 28, api 18). Security note: `docs/security/p9-debug-logs.md`. Known flaky in the full suite: `TestTelemetryUnderLoad` (late day missing once; passes alone, periodic rollups from other tests' workers race it) and `TestLedgerBillsEachHealthyActivationOnce`; to fix before the gate.
- [x] 5. Customer settings, keys and export (ADR-0025): any member sees an app's signing roots read-only (`customer.v1.Apps/ListRoots`: versions, key IDs by role, thresholds, channels, expiry; no key material; rotation stays in the CLI) on a new Signing keys tab; owners and admins export the organization as a zip of JSON files (`customer.v1.Exports`, new `org.export`, sign-in within 10 minutes, one at a time and one per 5 minutes, audited `organization.export`, body kept out of `ops.request_logs`) from Settings; settings reviewed (rename, support access, leave already present); `error.tsx`/`not-found.tsx` in all three apps (slice 10); accessibility pass by code review (sidebar `nav` landmark, labelled live dot, admin price error tied to its field). Migration 00020 adds `ticket_attachment_check` to `staff_retry_job` (idempotent check).
  Evidence (2026-12-25): migration 00020 (up, down, up); `make lint`, `make test`, `make proto-lint`, `make integration` (whole suite, 109 tests) pass, new `TestMembersSeeSigningRootsReadOnly` and `TestOrganizationExport`; frontend lint, typecheck, test and build pass (customer 178, admin 51, ui 32, api 18, web 33). Security note `docs/security/p9-keys-export.md`. Limits: export built in memory (audit capped at 10,000 events); no screen-reader session.
- [x] 6. Alerts (ADR-0026): owners and admins (new `webhooks.manage`) add HTTPS endpoints in Settings for `deployment.approved/published/paused/resumed/withdrawn/held/released`, `guardrail.paused` and `quota.threshold` (80% and 100%, once a month) through `customer.v1.Webhooks`: list, create (`ppwh_` signing secret shown once), rotate, delete, recent deliveries, test event and redeliver, all audited. Secrets are sealed with AES-256-GCM under `WEBHOOK_SECRET_KEY`, bound to the endpoint, and kept out of the request log. A trigger on `audit_events` turns deployment actions from all three services into events in the acting transaction; the worker emits quota thresholds after rollups. The worker's `webhook_dispatch` job signs each request (`PatchPilot-Signature: t=,v1=` HMAC-SHA256), 10 s timeout, no redirects, 256 bytes of the answer kept, 8 attempts over about 22.5 h. Egress guard: https on 443 to public hosts only, checked on create and before each send; sends go through `WEBHOOK_PROXY_URL` (slice 8) when set, otherwise through a dialer that checks the resolved address. Public guide `/docs/webhooks`. infra/deploy passes `WEBHOOK_SECRET_KEY` and the ticket storage settings slice 11 left out.
  Evidence (2026-12-26): migration 00021 (up, down, up); `make lint`, `make test` (guard, client, signature, sealing, config unit tests), `make proto-lint`, `make deploy-config`, `make integration` (whole suite, 110 tests, three consecutive passes) pass, new `TestAlertWebhooks`; frontend lint, typecheck, test and build pass (customer 187, admin 51, web 35, ui 32, api 18). Security note `docs/security/p9-webhooks.md`. Limits: no URL ownership check, no endpoint edit, no re-seal tool for the key, no Slack-formatted payload or email (provider decision), not run against a real public receiver or through the proxy; new job kinds not on the staff retry allowlist.
- [x] Flaky tests fixed (2026-12-26). `TestTelemetryUnderLoad` and `TestLedgerBillsEachHealthyActivationOnce`: the `rollup(t)` helper returned while a test-started worker still held a dirty day claimed with `SKIP LOCKED`, so the test read rollups and the ledger before that recompute committed; the helper now waits on those row locks and rolls up again (BE `3cf5333`). Frontend `tickets-page.test.tsx`: reproduced 7 in 30 under 30 parallel copies; the 1 s async-query deadline expired under load; admin and customer now use 5 s (FE `a27222f`); 30 of 30 under the same load. Evidence: three consecutive whole-suite `make integration` passes; frontend suite three passes, two with `--force` during integration.
- [x] 7. CI integration guide: GitHub Actions on the public docs (`/docs/ci`), using scoped API tokens: a build job (apps:read, artifacts:write, updates:write, content key) and a deploy job (apps:read, deployments:write, deployment key) in separate GitHub environments, the deploy one behind required reviewers; actions pinned by full SHA (checked with `git ls-remote`), `permissions: contents: read`, keys written with `umask 077` and removed by a trap; rotation and a leaked-token table. `roots:write` stays out of CI.
  Evidence (2026-12-25): patchpilot-FE `fb677ac`; web lint, typecheck, test (33, new `ci/page.test.tsx` checks pinned SHAs, read-only permissions, no `pull_request_target`) and build pass. Not run on GitHub. CLI gaps stated in the guide: no packaged CLI (built from source; repository and commit left as placeholders), no `--json` output (IDs parsed from printed lines), `patchpilot doctor` needs releases:write, no CLI approval command, keys only as files.
- [x] 8. Deployment egress and staff ingress (ADR-0024): only the edge and a new Squid egress proxy (`ubuntu/squid` 7.7, pinned by digest, non-root, read-only, no cache) sit on a network with a route out; `backend`, `edge` and `outbound` are internal. customer-api, admin-api and the worker reach the internet only through the proxy's exact-host allowlist (`EGRESS_ALLOWLIST`; locally the two Paddle API hosts; production adds the IdP and R2 hosts) via `HTTPS_PROXY`, which the Paddle SDK, the S3 client and the OIDC client read. A worker-only webhook port (3129, `WEBHOOK_PROXY_URL`) allows any public HTTPS address and refuses private, loopback, link-local and reserved ranges. delivery-api, the web apps and the data stores have no egress. The staff-ingress re-check found Caddy answering `admin.` on the public HTTP port with a 308 naming the staff host and port; it now drops the connection.
  Evidence (2026-12-25): `make deploy-config` passes (compose, Caddy, `squid -k parse`); on the local unit (Go images rebuilt; web images reused because the FE lockfile points at the unpublished RPC package) `make deploy-check` gives 42/42; customer-api's OIDC discovery tunnelled to sandbox-api.paddle.com (`TCP_TUNNEL/200`) and was refused for example.com (`TCP_DENIED/403`). Runbook `docs/ops/runbook.md` (no backups exist yet, said plainly). Security note `docs/security/p9-egress.md`. Not done: per-service allowlists, alerts on proxy denials, production run.
- [x] 11. Support tickets (ADR-0023, founder request 2026-12-25; plan approved): members open tickets with attachments (PNG, JPEG, WebP, PDF, text/log, JSON, ZIP; 10 MiB, 5 per message) and see their own; owners and admins see all, addressed by number. Support staff work an inbox (reply, status, assign, downloads, "Request access" as an ADR-0020 grant linked by `support_grants.ticket_id`, allowed or declined in the thread). admin-api reads listed ticket columns only while its staff identity holds the support role and writes only through `SECURITY DEFINER` functions. The worker checks size, SHA-256 and magic bytes before copying to `tickets/` in the verified bucket; downloads are 5-minute presigned links; customer-api and admin-api storage identities read only that prefix. Emails are logged by the new `notify` package (no provider yet). Help links: GitHub issues replaced by in-console Support.
  Evidence (2026-12-25): migration 00019 (up, down, up); `make lint`, `make test`, `make proto-lint`, `make integration` (whole suite, 107 tests) pass, new `TestSupportTickets`; frontend lint, typecheck, test and build pass (customer 170, admin 51, web 33, ui 32, api 18). Security note `docs/security/p9-support-tickets.md`. Open: `infra/deploy` doesn't pass the storage settings for downloads yet; local SeaweedFS needs a restart to load `s3.json`; no malware scanning (magic bytes prove type only).
- [x] 9. Gate suite: Playwright across both consoles with a second customer and staff user per realm: forbidden staff and customer routes, consent grant revoke, staff actions audited, no admin routes or clients in the customer bundle.
  Evidence (2026-12-26): patchpilot-FE `e2e/` (Playwright 1.66.1, standalone npm package outside the pnpm workspace, `pnpm e2e`; FE `3a32f73`, `b60797a`). Global setup refuses non-loopback targets, creates `e2e-member` and the `e2e-support`/`e2e-security`/`e2e-norole` staff users through the local Keycloak admin API, grants roles through `admin.v1.Staff`, and ships a staging deployment with the real CLI. 23 tests (21 Chromium, 2 sign-in flows in WebKit) passed in three consecutive full runs (86 to 96 s). Covered: non-member and developer refusals; signing keys and the export rate limit; no admin services or staff routes in the customer bundle (base64 descriptors included); no-role and support refusals on every staff page and RPC; ticket with attachment, support reply, request access, inline owner approval, support view, owner revoke, access lost; incident hold seen by the customer; both audit logs; a request ID found in Logs without cookie or token values; webhook secret shown once and a private URL refused. Bugs found and fixed: support requests were missing from the organization's audit log (BE `03c1a79`, migration 00022 trigger; `make lint test integration` pass); webhook and invite forms swallowed the click after a refusal; the staff top bar said "Overview" everywhere; CLI commands clipped and rollout ticks overlapped at 390 px. FE lint, typecheck, test pass (customer 187, admin 53, ui 32, web 35, api 18). Light-theme screenshots of every P9 page at 1440 and 390 px, no page overflow. Not exercised: job retry, grant expiry, attachment download, real webhook delivery, long flows in WebKit. Noticed, not fixed: the staff log detail shows a raw identity ID; the Signed steps table scrolls inside its card at 390 px.

## Response model and short RPC paths (ADR-0018, 2026-12-25)

Not a milestone; founder request during P7 ("maintain a response model, status codes by outcome, paths too long"). Founder decisions: keep Connect RPC but shorten it, `{data, meta}` on every dashboard RPC and CLI REST success, RFC 9457 problems on errors (a typed detail inside Connect errors), delivery API unchanged.

What changed:
- RPC paths: packages `customer.v1`, `admin.v1`, `common.v1`; services named for their resource (`Apps`, `Deployments`, `Organizations`, `ApiTokens`, `Analytics`, `Session`, `Staff`, `Operations`, `Status`). `/patchpilot.customer.v1.AnalyticsService/GetAppUsage` is now `/customer.v1.Analytics/GetAppUsage`. Proto files moved to `proto/{customer,admin,common}/v1/`; buf's `SERVICE_SUFFIX` rule is off.
- Every RPC response is `{data, meta}` (`<Method>Data` plus `common.v1.Meta`). One interceptor (`internal/platform/rpcx/envelope.go`) fills `meta.requestId` and adds a `common.v1.Problem` detail (type, title, status, code, detail, requestId) to every error, including errors from the auth and rate-limit interceptors; errors that aren't Connect errors become `internal` without their text. Methods are mounted at their exact paths, so unknown methods and the old long paths get the router's 404 problem instead of Connect's plain text.
- Customer REST (the CLI's): every 2xx body is `{data, meta}` through one writer (`internal/transport/customer/rest_response.go`); the contract has a `<Schema>Envelope` per response; the CLI reads `.Data`.
- TypeScript RPC package 0.8.0. In the frontend, `@patchpilot/api` unwraps `data` once (`dataClient`), so screens are unchanged; `problemOf(error)` reads the problem and request ID.
- Edge: the Caddyfile and ingress map route `/common.v1.*` and `/customer.v1.*`.

Evidence (2026-12-25): `make lint`, `make test` (new `envelope_test.go`: data and meta with the request ID matching `X-Request-Id`, a problem on a not-found error, internal error text hidden, unknown method is a 404 problem), `make api-lint`, `make proto-lint`, `make generate`, `make deploy-config` (Caddyfile valid), `make integration` whole suite passes (the shared `rest()` helper now asserts `{data, meta}` and the request ID on every REST success). Frontend `pnpm run ci` 19 of 19 (new tests for `dataClient` and `problemOf`). Live on the local stack: status RPC 200 `{data, meta}`, no session 401 with a Problem detail, unknown method and the old long path 404 problems, CLI REST 401 problem, delivery API unchanged.

Limitations: a successful RPC is always 200 (Connect protocol); creates and deletes keep 200 on RPC and use 201 and 204 only on REST. Clients built against RPC 0.7.0 or earlier break. Published as `sdk-v0.8.0` on 2026-12-25; frontend CI was red from an older typecheck/build race on `.next/`, fixed the same day (`turbo.json`: build after typecheck).

## Frontend redesign and local sign-in theme (2026-12-25)

Not a milestone; design work between the P5 gate and P6. No API, contract or security behaviour changed.

- patchpilot-FE `main` (commits `03fb275`..`0bb06af`): shadcn/ui design system in `src/ui` (zinc tokens, one signal-orange brand colour, Geist, an SVG mark used as logo and favicon); customer console on a sidebar shell with org switcher, separate members, API tokens and settings pages, and per-app tabs (overview, deployments, updates, releases, runtimes); shadcn selects and checkboxes; shimmer loading; full-screen sign-in; staff console on the same shell with a teal staff marker; public site rebuilt from existing facts only.
- Local Keycloak (this repo): `infra/docker/keycloak-themes/` adds `patchpilot` and `patchpilot-staff` login themes (restyled `keycloak.v2`, mounted read-only); the realm files set the themes and give `dev-customer` and `dev-staff` fixed IDs so a re-import keeps the same OIDC subject (before, every `make down dev` created a new identity and lost the dev user's organizations and staff roles). Development only; production uses its own IdP.
- Evidence: FE `pnpm run ci` 19/19 tasks (customer 101 tests, admin 12, ui 15); Playwright screenshots of every console page, sign-in and the public site in light and dark at 390 and 1440 px, no horizontal overflow; customer and staff (password plus one-time code) sign-in through the themed Keycloak end to end.
- Limitations: FE `pnpm-lock.yaml` is not committed because SDK 0.6.0 is still unpublished (the local install uses a packed tarball); run `pnpm install` and commit the lockfile after the `sdk-v0.6.0` tag. FE `DESIGN.md` still describes the earlier look and needs regenerating. Deployment and update detail pages were not seen with real data (needs CLI-created records). A sign-in started before a Keycloak restart, or a reloaded callback, ends in the API's raw `invalid_login` JSON page; a friendlier redirect would change the auth contract and needs a decision.

## Deployment as one unit (ADR-0011, 2026-12-24)

Founder decision: keep the three apps and the separate staff identity, and ship everything as one unit. Not a milestone of its own; production use belongs to P12 and needs the decisions listed in `docs/ops/deploy.md`.

What exists:
- `infra/deploy/compose.yaml` (project `patchpilot-unit`): Postgres, Valkey, migrate, customer-api, admin-api, delivery-api, worker, the three Next.js apps and a Caddy edge implementing `docs/ops/ingress-map.md`. `make deploy-up`, `make deploy-down`, `make deploy-config`.
- patchpilot-FE `Dockerfile`: one distroless, non-root image per app (`APP=customer|admin|web`); the private RPC package is fetched through a BuildKit secret.
- Each dashboard runs in its API's network namespace and proxies to loopback. The staff app is served only on the private listener (`ADMIN_PUBLISH`, loopback by default).
- `infra/deploy/local.env` (local check, development mode) and `production.env.example` (template with the open decisions marked).
- Docs: ADR-0011, `docs/security/deploy-single-unit.md`, `docs/ops/deploy.md`.

Evidence (local, Colima):
- `make deploy-config`: compose and Caddyfile valid. `NPM_TOKEN=$(gh auth token) make deploy-up`: all 11 services built and started; migrate exited 0 (migrations at version 5).
- Routing and isolation, 25/25 checks over verified TLS (Caddy local CA): app page and status RPC 200; GetMe 401, 403 from a foreign Origin; sign-in 503 without an IdP; `/healthz` and `/readyz` 404 on every public host; `api.` forwards REST (401 without token), OpenAPI and customer RPC but not admin RPC (404) or unknown paths; `updates.` drops RPC and health (404); public site has no `/api`; `admin.` on the public port gets its connection dropped; the private listener serves the staff app, its status RPC and GetMe 401, and not customer RPC; http redirects to https (308); no `Server` header; security headers present.
- Hardening: every container except Postgres has a read-only root filesystem and drops all capabilities (edge keeps `NET_BIND_SERVICE`); Go and web containers run as 65532, Valkey as 999; memory limits on all; only the edge publishes ports (loopback in local mode); the backend network is internal.
- No npm token in the web images: 0 hits in `docker history` and in a full `docker save` export; no `/root/.npmrc`.
- gitleaks on `infra/deploy`: no leaks.

Fixed while building: Valkey's entrypoint needs chown when started as root (now starts as its own user); Caddy's binary has a file capability, so exec failed with all capabilities dropped; Caddy answered unknown hosts (including `admin.` on the public port) with an empty 200 (now the connection is dropped).

Follow-up the same day: after the localhost redirect, the dev consoles rendered but never hydrated, because Next 16 blocks its dev scripts and HMR for hosts other than localhost (`Blocked cross-origin request ... /_next/hmr from "127.0.0.1"` in the dev log). Fixed with `allowedDevOrigins: ["127.0.0.1"]` in `@patchpilot/config`. jsdom tests and the HTTP-level live checks could not see this; it was found with headless Chromium over the DevTools protocol, which now confirms both consoles hydrate, call the API (status 200, GetMe 401) and show sign-in.

Not done: production start. Needs host, domain, production IdP, Postgres TLS and role passwords, the staff access path, backups, and an image build location. Postgres runs with a writable root filesystem and default capabilities.

## Risk register

| ID | Risk | Likelihood | Impact | Mitigation | Owner | Status |
|---|---|---|---|---|---|---|
| R1 | Stores reject apps using Hermes bytecode OTA, or policy changes | Medium | High | SP1–SP4 review before P6; attestation; no bypass claims | founder | Open |
| R2 | Custom protocol (ADR-0005, ADR-0014) has a design flaw | Medium | Critical | Implemented in P4 with 32 cross-language vectors and fuzzing; external review before P6; prefer real TUF if clients exist | founder + reviewer | Open |
| R3 | RN bundle hooks change between minors | Medium | Medium | Support one pinned line; integration test per RN upgrade | founder | Open |
| R4 | No personal Apple Developer team (only company teams on the build machine); physical iPhone untested | High | High for the P6 gate | Android device acquired and used 2026-12-25; iOS proven on the simulator; get a personal team | founder | Open |
| R5 | Go and container runtime missing locally | n/a | n/a | Installed 2026-12-23 (Go 1.27.5, Colima) | founder | Closed |
| R6 | Payment provider won't onboard a Bangladesh-based seller | Unknown | High for P8 | Confirm with Paddle early; alternatives in ADR-0007 | founder | Open |
| R7 | Solo founder bandwidth vs scope (plan estimates 4–8 months for RN MVP with a small team) | High | High | Strict milestone gates, narrow slices | founder | Open |
| R8 | Cross-tenant bug in a new route | Medium | Critical | Cross-tenant test required per route; RLS backstop | dev | Open |
| R9 | Service-held delegated deployment key misuse | Low | High | Scoped delegation, KMS logs, revocation (T13) | dev | Open |
| R10 | Trademark conflict on "PatchPilot" | Unknown | Medium | Trademark search before public launch | founder | Open |
| R11 | TypeScript 7 incompatible with Next.js 16.5 | Medium | Low | openapi-typescript 7.13 requires TypeScript ^5, so clients use 5.9.3; Next.js check in slice 3 | dev | Open |
| R12 | Local S3 emulator choice (MinIO status changed) | n/a | n/a | SeaweedFS chosen 2026-12-23 | founder | Closed |
| R13 | Dev-only placeholder passwords committed in compose/init/.env.example | Low | Low | All contain `local-dev-only`, ports bound to loopback, config refuses them outside dev/test | dev | Accepted |
| R14 | Telemetry volume outgrows one PostgreSQL table, or faked installations trip guardrails | Medium | Medium | Batch and rate limits, 90-day retention, measured load test (2026-12-28: 8,000 events/s into one table on a laptop VM, `docs/ops/load.md`); guardrails only pause; partition or move to ClickHouse on measured need | dev | Open |
| R15 | Billing counts come from self-reported device events: under-reporting apps are under-billed; forged installations inflate a count | Medium | Medium | Count only updates with a published step, once per installation; quota only holds new deployments after a 7-day grace; review before paid launch | founder + dev | Open |
| R16 | Logs and audit events live in the application database; a host or database compromise can also alter them (ASVS V16.4.3) | Low | Medium | Append-only grants, staff audit; ship logs to a separate store once a log provider is chosen | founder | Open |
| R17 | Ticket attachments reach staff without a malware scan (ASVS V5.4.3) | Low | Medium | Forced downloads, 10 MiB cap, type allowlist, magic-byte check; add a scanner before staff volume grows | dev | Accepted |
| R18 | Edge to app traffic is plain HTTP on the host's private bridge network (ASVS V12.3.3) | Low | Medium | Single host, internal networks with no published ports; TLS inside when the unit is split across hosts | founder | Accepted |

## P10

Milestone: P10 Signed data (config, flags, resources) and Kotlin, Swift, KMP and Flutter SDKs
Status: VERIFIED. Founder approved the gate 2026-12-26 ("approve P10 gate"). Started 2026-12-26 (founder: "start p10"; plan approved).
Dependencies: P6 (verified; physical iOS deferred).

Founder decisions (2026-12-26): all four SDKs; config, flags and resources; store release adapters deferred (need store credentials), with Android in-app updates and the Swift store link; console edits are signed by the customer's CLI (`patchpilot data sign`), PatchPilot holds no key.

Slices:
- [x] 1. Data protocol and vectors (ADR-0027, `docs/spec/data-protocol-v1.md`): data manifest signed by content keys, data deployment step signed by deployment keys, resource type allowlist, deterministic flag evaluation, Go verifier and vectors.
  Evidence (2026-12-26): `make lint`, `make test` (27 packages), `make vectors` (Go; Kotlin and Swift still 37 crypto vectors, 7 buckets, 0 failures for the update vectors) pass; `TestDataVectors` passes 95 data vectors and 34 flag cases (`docs/spec/vectors/data-protocol-v1.json`). Security note `docs/security/p10-data-protocol.md`. Founder-side choice made during the slice: appVersion conditions accept one to three numeric parts (`1.2` = `1.2.0`). Data vectors run only in Go until slices 4 and 5.
- [x] 2. Backend (ADR-0028, security note `docs/security/p10-data-backend.md`, migration 00023): immutable data schemas (new keys need a new major), revisions numbered per app (`Revision #N`) with the exact signed bytes, resources as `data_resource` artifacts with a type allowlist and a worker content check (PNG, JPEG, WebP, JSON, text, SVG without script or foreignObject), data deployments on the existing deployment machinery (`track`, separate data targets keyed by schema, approvals, holds, webhooks, support view), `POST /v1/data/check`, `customer.v1.Data` RPC, CLI `data schema|pull|push|sign|resource` and `deploy create --track data`. Data is not metered.
  Evidence (2026-12-26): migration 00023 up/down/up twice on the dev DB, then `make migrate` (dev DB at 23); `make generate` (no diff), `make proto-lint`, `make api-lint`, `make lint`, `make test`, `make vectors` pass; `make integration` whole suite passes (127.9 s), new data_schemas, data_signing, data_resources, data_deployments and data_controls tests (50% rollout checked with the Go verifier, generation race, code and data on one channel, approval, hold, webhook, support view, RLS for three roles, empty billing ledger). An existing webhook test was scoped to its own organization (it counted another org's deliveries). RPC package rebuilt and copied into the FE. Services restarted on the new code (8080 to 8083 healthy). Open: schemas and revisions not in the org export; no resource removal; browser uploads to storage need CORS (slice 3).
- [x] 3. Console Data pages and public docs (patchpilot-FE): Data page per app with Config (schemas, limits, values), Flags (rule editor and a "who gets what" preview that evaluates locally with WebCrypto and passes all 34 shared flag cases), Resources (upload through the ticket upload flow, worker states) and Revisions (drafts, "Waiting for signature" with the exact CLI command); deployment views and the staff support view name data deployments by revision; read-only for members without `data.write`; `/docs/data` and SDK pages for Kotlin, Swift, KMP and Flutter.
  Evidence (2026-12-26): `pnpm turbo run lint typecheck test` 17/17 (customer 266, admin 53, web 47, ui 32, api 18, config 18), `pnpm turbo run build` 8/8; `pnpm e2e` whole suite 26/26 (3 new: schema and flags editing, resource upload to Ready, draft signed by the real CLI and deployed with `deploy create --track data`, read-only member refused by the API). e2e found and fixed a crash when switching a key to Integer with an empty default. Screenshots at 1440 and 390 checked; signed revisions now use the success badge. Open: an attribute value in an `in` list can't contain a comma; the sidebar's live dot also lights for data deployments; int64 exactness needs browsers with `JSON.rawJSON`.
- [x] 4. Kotlin Multiplatform SDK (`sdk/kotlin`, `dev.patchpilot:patchpilot-data` 0.1.0; Gradle 9.4.1, Kotlin 2.3.21, AGP 9.2.1, minSdk 24, coroutines 1.11.0; targets Android, JVM, iosArm64, iosSimulatorArm64): one library for native Android and KMP. java.security on Android/JVM, Security.framework and CommonCrypto on iOS. Same engine order and embedded file format as the Swift SDK.
  Evidence (2026-12-26): `./gradlew jvmTest` 17 tests, 0 failures (95 data vectors, 34 flag cases, 10 root vectors, 7 buckets; 14 engine scenarios); `./gradlew iosSimulatorArm64Test` the same 17 on the iPhone 18 Pro simulator (iOS 27); `./gradlew assemble` and `publishToMavenLocal` work. Fix found at review (2026-12-26, both SDKs): a new embedded file (store update) no longer resets stored generations, which would have reopened replay of older unexpired steps; the active revision is kept only for the same target, and the stored root chain is re-verified from the new embedded root. Android has no device test yet (slice 8, emulator); the strict JSON reader is duplicated from the RN core (debt).
- [x] 5. Swift SDK (`sdk/swift`, SwiftPM `PatchPilotData`, iOS 16+ and macOS 13+, CryptoKit, no dependencies): strict parser, roots, data and datadeploy checks in Go's order, flag evaluator, actor engine with atomic state, typed getters, `refresh()`, change stream and an `@Observable` model.
  Evidence (2026-12-26): `swift test` 8 tests, 0 failures (95 data vectors, 34 flag cases, 10 root vectors, 7 buckets; engine: tampered or oversized resource, interrupted download, expired step, replayed generation, schema mismatch, plain http, 5xx and offline all keep the last good values; withdraw returns to defaults); the same 8 pass on the iOS 27 simulator via `xcodebuild test`. Not yet run against a real `/v1/data/check` (slice 8).
- [x] 6. Flutter plugin `patchpilot_data` (`sdk/flutter/patchpilot_data`; Flutter's SwiftPM integration needs the folder named after the plugin): Dart API over Pigeon 31.1.0, Android host on the Kotlin SDK from local Maven, iOS host on the Swift package through SwiftPM. Dart does no verification. Flutter 3.47.9, Dart ^3.13.0, minSdk 24, iOS 16.
  Evidence (2026-12-26): `flutter test` 10 tests pass, `flutter analyze` clean, example `flutter build apk --debug` and `flutter build ios --simulator --no-codesign` build; the example shows the signed embedded defaults on the Android emulator and the iOS simulator, and Refresh with no server reports a network error and keeps them. Fix at review: Android getters now read one snapshot (they used to read twice and could mix revisions). Not run against a real backend yet (slice 8); no native host unit tests.
- [x] 7. Demo apps (`examples/android-kotlin`, `examples/ios-swift`, `examples/kmp`, `examples/flutter`) and local scripts `examples/data-demo/{setup,change,withdraw}.sh` (local URLs only, test keys in a gitignored folder); new CLI `patchpilot data embed` writes `PatchPilotData.embedded.json` from the schema defaults and the latest root.
  Evidence (2026-12-26): six apps (Kotlin, KMP and Flutter on the Android emulator; Swift, KMP and Flutter on the iOS 27 simulator) each showed the embedded defaults, revision 1 after setup (values, 50/50 flag split by installation, image and JSON resources), the changed revision, and the defaults again after a withdraw. Tamper run: the stored promo image was changed in place in SeaweedFS (same size, two bytes flipped); all six refused the next revision with `digest` and kept the previous values, then took it once the original bytes were restored. Screenshots checked. `make lint`, `make test` (new `TestDataEmbedWritesDefaultsAndTheRoot`) pass. iOS refreshes were triggered by a launch hook (no tap tool on this simulator). Fix found here: the Kotlin SDK reported `updated` where Swift reports `data_available`; both now say `data_available` (Kotlin jvmTest 17/17). Open: new apps' production channel needs approval for data deployments too (the demo turns it off as owner); the plugin's own example has no network config for local http.
- [x] 8. Gate suite (ADR-0029, security note `docs/security/p10-data-sdks.md`, `docs/sdk/compatibility.md`, `docs/compatibility-matrix.md` updated): `make sdk-data-test` runs the Go data vectors and every data SDK suite; organization export now includes data schemas and revisions (exact manifest text, no envelopes, as for updates); the sidebar live dot and apps table chips count code deployments only; the Flutter plugin example allows loopback http in Android debug builds.
  Fixes found at gate review (2026-12-26): the worker's SVG check now refuses event handlers, external and `javascript:`/`data:` references, style and embedding elements, href animations and entity DTDs (it was only refusing `script` and `foreignObject`); the Kotlin SDK no longer follows redirects (the https rule was only checked on the first URL), like the Swift SDK.
  Evidence (2026-12-26): `make lint`, `make test` (28 packages), `make vectors`, `make sdk-data-test` (Kotlin jvmTest 18, iosSimulatorArm64Test 17, Swift 8, Flutter 10, analyze clean), `make integration` whole suite (133.0 s) pass; FE `pnpm turbo run lint typecheck test` 17/17, build 8/8, `pnpm e2e` 26/26; Kotlin Android demo on the emulator picked up a new revision after the SDK status change (`data_available`, then `no_update`). customer-api and worker restarted on the final code.

Before the gate (2026-12-26, founder: store adapters and physical devices wait for the final full check; finish the rest):
- `TestDataWholeFlowThroughTheCLI` (`0cfa099`): the real CLI uploads a resource, pushes, signs with the content key, deploys at 50% and signs the step; devices verify the check answer and the resource bytes; a signed withdraw answers `withdrawn`. `make integration` whole suite passes (138.8 s).
- Publishing prepared, nothing published (`docs/sdk/publishing.md`): Kotlin POM, javadoc jar, optional in-memory PGP signing and a Central Portal bundle in `build/staging-deploy` (5 modules; `jvmTest` passes; signing untested, no gpg here). Flutter pubspec metadata and CHANGELOG; `pub publish --dry-run` found a missing `meta` dependency (fixed; analyze clean, 10 tests pass) and now reports only the missing LICENSE.
- Console (FE `bc24fab`): Updates, Releases and Runtimes empty states and the register/apps copy no longer assume React Native; they point Flutter, Kotlin, Swift and KMP apps to Data. Customer tests 268 pass. The app has no framework field, so those pages still show for every app.
After the gate (2026-12-26, founder requests):
- App framework (ADR-0030, migration 00024; BE `0356305`..`dbf2f53`, FE `3e3ee7e`..`9a4c999`): apps record React Native, Flutter, Native or Kotlin Multiplatform, chosen at registration and changeable by owners and admins on the app overview (`SetAppFramework`, audited; refused once runtimes or updates exist). The API refuses runtimes, releases and updates for other frameworks (409 `react_native_only`); data works for all. The console leaves Updates, Releases and Runtimes out of other apps, shows the data setup steps and SDK guide links after registering, and explains "React Native only" when those URLs are opened directly. Rollback to 00023 resets every app to React Native.
- staff_admin holds every staff role (ADR-0003 amendment, migration 00025, BE `c3359d1`): granting staff_admin also grants the other four, each audited and revocable; existing admins backfilled; per-role checks unchanged.
- Evidence: `make lint`, `make test`, `make integration` whole suite (141.6 s, migrations up/down/up through 00025); FE `pnpm turbo run lint typecheck test` 17/17 and build 8/8 (agent run); `pnpm e2e` 27/27 (2.4 min) on restarted services with the dev DB at 25.
- Publishing setup (founder decisions 2026-12-26): MIT license for the four SDKs (`d675569`); Maven group `io.github.sohantalukder` (`b0faa29`, FE `3c13262`); PGP key `50D58FBD` made on the founder's Mac (passphrase and backup in Keychain; the first key `36B9E275` was revoked after its encrypted private key was printed into a chat log, nothing was signed with it); signed Central bundle built, 28 signatures verified (`docs/sdk/publishing.md`). Flutter `pub publish --dry-run` 0 warnings. Not published: needs the founder's Central Portal and pub.dev sign-ins and a separate Swift repository.
Open for the founder (publishing): Central Portal upload, pub.dev sign-in, Swift repository. Earlier list, now settled except where noted: a license (needed by both registries); the Maven namespace (`dev.patchpilot` needs patchpilot.dev, or rename the group before the first release); Central Portal, PGP and pub.dev accounts; a separate repository for the Swift package; billing for data deliveries; whether exports should include signed envelopes.
Known limits (not blocking): no physical-device runs (Android emulator and iOS simulator only); KMP on iOS reads a whole response before the size check; the strict JSON reader and codec are copied from the RN cores; SVG check is a blocklist, so apps should not show resource SVG in a web view; no native unit tests for the Flutter plugin hosts; schemas are immutable (new keys need a new major); no resource removal; a new app's protected production channel needs a second approver for data deployments too.

## Decisions needing founder approval

Decided 2026-12-23: ADRs approved, Colima, Valkey, SeaweedFS.

1. Production IdP (ADR-0003). Needed before P2.
2. Payment provider: Paddle (founder, 2026-12-25, ADR-0019). Still open: sandbox account and seller eligibility, payouts and fees for a Bangladesh-based business (R6).
3. Test devices and Apple Developer Program membership (ADR-0008). Not needed until P6.
4. Who reviews ADR-0005 and ADR-0014 externally, and when. On 2026-12-25 the founder chose to build all of P4 before the review; it must finish before P6.
7. Dashboard SDK publishing: done (`sdk-v0.8.0`, 2026-12-25).
5. ADR-0013 (P4.1): one file per artifact instead of an archive, which moves path rules from upload to the signed manifest and changes the archive wording in ADR-0001.
6. R2 account and API tokens for real artifact storage (ADR-0006). Not needed until a hosted pilot.

## Local prerequisites

Installed 2026-12-23: Go 1.27.5, Colima 0.10.3 with docker CLI and Compose, sqlc v1.31.1, goose v3.30.2, govulncheck v1.11.0, staticcheck v0.8.2. Node 26 and pnpm were already present. See `README.md`.

## P1 slice plan (slice 1 done; see the P1 section)

Slice 1, Go platform skeleton:
- `go.mod` (go 1.27.5), `cmd/{customer-api,admin-api,delivery-api,worker,migrate}` with validated config (fail closed on missing values outside development), structured logging with redaction, request IDs, server timeouts, body limits, graceful shutdown, `/healthz` and `/readyz`.
- `infra/docker/compose.yaml`: PostgreSQL 18 and Redis-protocol server, local profile only.
- First Goose migration: roles from ADR-0004 and one tenant-scoped table (`organizations` plus a child table) with forced RLS.
- Tests: RLS isolation as `pp_customer_api` (tenant A can't see B; unset context sees nothing; context doesn't survive a pooled connection), config validation, health endpoints, import-boundary test.
- `Makefile` targets that actually run: `dev`, `migrate`, `test`, `lint`, `integration`, `security`.
- `.github/workflows/ci.yml` with pinned action SHAs running the P1 CI gates.

Slice 2: OpenAPI files with health operations, oapi-codegen 3.1 spike, Redocly lint, TS client generation. Slice 3: independent Next.js scaffolds (customer, admin, marketing, docs) with separate env schemas and same-origin `/api` proxy. Slice 4: Keycloak realms in compose, secret scanning, SCA, SBOM.

P1 gate (from the plan): reproducible local startup; Go binaries and customer/admin apps build separately; migrations succeed on a clean database; frontends never query the database; CI reports real results; no cross-surface routes.

## P10.1

Milestone: P10.1 Store release adapters (Google Play, App Store Connect) and in-app update prompts
Status: VERIFIED. Founder approved the gate 2026-12-26 ("approve P10.1 gate"). The real-store smoke test still waits for the founder's credentials (runbook in `docs/security/p10-1-store-adapters.md`). Started 2026-12-26 (founder: "start P10.1"; plan approved).
Dependencies: P10 (verified).

Founder decisions (2026-12-26): store credentials CLI first (customer's CLI/CI holds the key; PatchPilot never sees the .aab/.ipa), with optional sealed storage so the console can show status and run rollout actions; scope is upload, tracks, promotion, staged (Play) and phased (Apple) rollout with pause/resume/complete, status and a second approver for production, iOS stopping at "submitted for review"; update prompts in every SDK (Kotlin/KMP, Swift, Flutter, React Native), never forced.

Slices:
- [x] 1. ADR-0031, security note `docs/security/p10-1-store-adapters.md`, store clients (`internal/storeapi/play` on androidpublisher v3 via google.golang.org/api v0.319.0; `internal/storeapi/appstore` on the standard library with ES256 JWTs and the Build Uploads API) and fakes (`internal/storeapi/storetest`).
  Evidence (2026-12-26): `make lint`, `make test` (30 packages), `go test -race ./internal/storeapi/... ./internal/archtest/` pass. Play: resumable upload, one edit per operation, commit with ERROR_IF_IN_REVIEW, edit conflict retried once, rollout rules checked by the fake. App Store: chunked upload to presigned https parts (no API token on parts), SHA-256 commit, processing wait, TestFlight group, version, review submission (never cancels one), phased release, 429 retry. Not run against real Google or Apple; uncertain error shapes and track names are listed in the security note for the slice 6 smoke test.
- [x] 2. Backend model, API and worker (migration 00026, `137d216`..`90fcaf8`): `store_connections` (optional sealed key, owner-only production approval rule, on by default), `store_releases`, `store_actions` (two-person approval like deployments: digest, step-up, no self-approval, 7-day expiry, single-use claim); sealer moved to `internal/platform/sealing` (webhook values still open); `STORE_CREDENTIAL_KEY`; permissions store.read/manage/connect/approve, scopes store:read/write; REST for the CLI and `customer.v1.Store` RPC; worker jobs store_verify_connection, store_sync (every 30 min), store_execute (claims before calling the store, never retried); webhooks `store.*`; `POST /v1/store/check` on delivery; egress allowlist adds the Play and App Store Connect API hosts; request bodies carrying a key are kept out of the request log.
  Evidence (2026-12-26): `make lint`, `make test` (32 packages), `make api-lint`, `make proto-lint`, `make generate` (no diff), `make integration` whole suite (197.7 s, up/down/up through 00026) pass. Dev DB migrated to 26; customer-api, worker and delivery restarted; `/v1/store/check` answers. Open: sync doesn't yet supersede rows Play stops listing; no retention for store rows; store request shapes still checked only against fakes (slice 6).
- [x] 3. CLI `patchpilot store upload|promote|submit|rollout|status` (`01861ad`..`a0a2e95`): Android .aab to a track, promote with staged rollout and in-app priority, rollout %/pause/resume/complete; iOS .ipa to TestFlight (version and build given on the command line), submit with optional phased release, phased pause/resume/complete. Keys from `--key` or environment, never saved or printed. Production steps ask PatchPilot first; approval required exits 3 with the request, `--request <id>` checks the canonical request matches, claims it once, runs, and always finishes it. `store connect` points to the console (saving a key needs a member session).
  Evidence (2026-12-26): `make lint`, `make test` (32 packages), `go test -race -run TestStore ./internal/cli/` pass; `make integration` whole suite passes (188.6 s) with `TestStoreWholeFlowThroughTheCLI` (Flutter app, Android and iOS, 9 production steps approved by a second member). Open: the CLI keeps small copies of the server's status and build rules (archtest keeps domain packages out of the CLI).
- [x] 4. Console Store page and docs (FE `6ea46f9`..`0001deb`): a Store tab for every app (connections per platform with write-only key upload, status, sync, owner-only production approval switch; releases table with All/Android/iOS filter; Android rollout/pause/resume/complete/promote and iOS submit/phased actions behind saved key and store.manage; approval requests with what will be approved, hidden from the requester, step-up like deployments; CLI commands in Android/iOS tabs); "In the stores" on the app overview; `/docs/store-releases` and the store commands in the CLI reference. Also: sidebar hover lighter than the active page (FE `4ac1f66`); a refused Play key now names Google's reason instead of "()" (`a4fbe44`).
  Evidence (2026-12-26): `pnpm turbo run lint typecheck test` 17/17, `pnpm turbo run build` 8/8, `pnpm e2e` 28/28 (new `09-store`: CLI-only state with both platform tabs, write-only Play key never shown after save or reload); screenshots at 1440 and 390 checked. Open: StoreAction has no requester name (console says You / Another member / CLI); the console can't show the request ID the CLI's `--request` needs (it comes from the CLI output).
- [x] 5. SDK update prompts and a React Native data SDK (`7c86d52`..`ca7c6be`; founder 2026-12-26 asked for the RN data SDK): Kotlin `io.github.sohantalukder:patchpilot-store` (Play app-update 2.1.0 flexible/immediate, install state, Play listing; iOS App Store page), Swift `PatchPilotStore`, Flutter `PatchPilotStore` (Pigeon), React Native `checkStoreUpdate/startStoreUpdate/completeStoreUpdate/openStore`; the data SDKs gain `storeStatus()` for `/v1/store/check` and an optional `appStoreId` in the embedded file (`patchpilot data embed --app-store-id`); new `@sohantalukder/patchpilot-react-native-data` over the Kotlin and Swift data SDKs (local `PatchPilotData.podspec`). `patchpilot-data` has no Play dependency. No forced-update gates.
  Evidence (2026-12-26): `make lint`, `make test` (32 packages), `make sdk-data-test` (Kotlin jvm 21, iOS simulator 20, store host 2 and iOS 2; Swift 11 + 2; Flutter 12 and analyze clean; RN data 5), `make sdk-test`, unsigned staging bundle with both modules, Flutter apk and iOS simulator builds. Untested: Play's accepted-update flow (needs an install from Play internal app sharing), the App Store page on a device, the RN data SDK's iOS bridge compiled in an app.
- [x] 6. Demos and gate evidence (BE `255ead0`..`d867ae3`, FE `ef3fc02`..`b790794`): update banners in the Kotlin, Swift, KMP, Flutter and bare RN demos; the React Native data SDK in bare-rn (Android and iOS, `pod install` and the iOS bridge compiled); `examples/data-demo/setup.sh` reports a 2.0.0 store release and embeds `--app-store-id`; "Update prompts" on every SDK docs page, a new `/docs/sdk/react-native-data` page, a React Native data guide link after registering; a real-store smoke test runbook in `docs/security/p10-1-store-adapters.md`.
  Evidence (2026-12-26): BE `make lint`, `make test`, `make integration` (188.5 s), `make vectors`, `make sdk-test`, `make sdk-data-test` pass; FE `pnpm turbo run lint typecheck test` 17/17 (customer 327, web 53), build 8/8, `pnpm e2e` 28/28. Ran on the Android emulator (Kotlin, KMP, Flutter, bare-rn) and the iPhone 18 Pro simulator (Swift, KMP, Flutter, bare-rn); screenshots checked. `/v1/store/check` answers update_available (2.0.0) on both platforms.
  Not done: the real-store smoke test (no Play or App Store Connect credentials yet; runbook ready). Play's accepted in-app update flow and the App Store page on a device are untested. Flutter and React Native on Android only show an update when Play also offers one, so their demo banners say "no update offered here" on an emulator build (Kotlin/KMP read PatchPilot's answer directly).

Open for the founder (P10.1): Play Console app with its first build uploaded by hand, a service account with "Release apps to testing tracks", an App Store Connect team key (App Manager), then the runbook smoke test; a production `STORE_CREDENTIAL_KEY` before launch.
Known limits (not blocking): approval requests show "You / Another member / CLI", not names; the console can't show the request ID the CLI's `--request` needs; iOS uploads need `--version` and `--build` typed in; the CLI keeps small copies of server status rules; no retention for store rows; a sync doesn't supersede releases Play stops listing; Flutter and React Native can't read PatchPilot's store answer separately from Play's on Android.

## P12

Milestone: P12 Production hardening, launch and operation
Status: VERIFIED. The founder approved the gate on 2026-12-30. All six slices are built and checked; go-live still needs the external and founder items in `docs/launch/go-live-checklist.md` (pentest, legal reading, real-host drills, physical iPhone test).
Dependencies: P1–P9 verified (P10/P10.1 verified too, so their features may be advertised).

Founder decisions (2026-12-26): backups are age-encrypted nightly pg_dump plus the artifact buckets, sent to any S3-compatible bucket (real bucket chosen later; tested on SeaweedFS); a host setup script for any Ubuntu VM replaces the plan's Terraform until a provider is chosen (ADR-0011 keeps the single compose unit); Prometheus metrics on a private port per Go binary, with Prometheus and Alertmanager in the deploy stack.

Slices (built one after another, one review at the gate):
- [x] 1. Security evidence: refresh `docs/security/verification-matrix.md` (still shows P1 statuses) to what P2–P10.1 actually verified; requirement-level ASVS 5.0 L2 checklist `docs/security/asvs-checklist.md`; threat model review pass; self-run DAST (OWASP ZAP baseline in Docker against the local deploy unit) and response-header checks; audit of client upgrade trust and key recovery against ADR-0005/0014 and `docs/ops/key-rotation.md`; fix every critical/high finding; pentest scope and rules-of-engagement document for the external tester.
- [x] 2. Backups and restore: ADR-0032; a `backup` job in `infra/deploy/compose.yaml` (pg_dump -Fc as superuser plus bucket sync, age-encrypted, retention by count); `make backup-drill` restores into a scratch database and object store, checks roles, RLS, row counts and artifact hashes; runbook section replaced.
- [x] 3. Metrics and alerts: `/metrics` on a private listener in each Go binary (HTTP/RPC requests, latency, errors, River queue depth and failures, DB pool, delivery cache), never reachable through the edge; Prometheus and Alertmanager in the deploy stack on the internal network; alert rules (5xx rate, latency, readiness, queue backlog, failed jobs, disk, backup age, certificate expiry); status check endpoint for an external uptime monitor.
- [x] 4. Drills and benchmarks: scripted outage drills on the deploy unit (Postgres, Valkey, object store, egress proxy down; worker killed mid-job), retention jobs checked, sealing-key and signing-key rotation drill, hold/rollback containment drill; k6 (Docker image) load runs on delivery check/manifest, telemetry ingest (R14) and the customer API, numbers and limits recorded.
- [x] 5. Host setup and operations: `infra/host/setup.sh` (cloud-init compatible: firewall with only 80/443 public, Docker, deploy user, SSH hardening, unattended upgrades, backup timer, admin listener on loopback for the tunnel); runbooks with owner and incident contacts, on-call checklist, drill schedule.
- [x] 6. Launch documents and gate: SDK versions and changelog, support matrix from `docs/compatibility-matrix.md`, migration notes, `security.txt` and a vulnerability disclosure page, privacy/retention/subprocessor drafts marked for legal review, go-live checklist listing every founder item.

Evidence per slice:

- Slice 1 (2026-12-26): `docs/security/p12-1-security-evidence.md`. ASVS 5.0 L1/L2 by requirement (136 Met, 79 Partial, 3 Gap, 35 N/A), ZAP baseline 0 failures, edge probes, every high finding fixed with tests. Risks R16–R18 added.
- Slice 2 (2026-12-26): ADR-0032, `docs/ops/backup.md`. `make backup-drill` on the dev stack: database matches the manifest, 4,425 artifacts match their hashes, a wrong key is refused.
- Slice 3 (2026-12-26, finished 2026-12-28): `/metrics` on `METRICS_ADDR` in each binary; Prometheus, Alertmanager, blackbox and node-exporter in `infra/deploy/compose.yaml`; Prometheus and Alertmanager only on the staff listener (`prometheus.`, `alerts.`) behind basic auth, over an internal `ops` network. 14 alert rules, including a Watchdog heartbeat for an external monitor (the uptime check from outside; `/readyz` stays internal) and RateLimiterFallback (new `patchpilot_ratelimit_fallback_total` from the delivery API). `docs/ops/monitoring.md`. `make deploy-check`: 70 ok, 0 failed, including 13 targets up, every probe succeeding, 14 rules loaded, the Watchdog reaching Alertmanager, `/metrics` 404 on every public host, the ops hosts dropped on the public port and 401 without the password.
- Slice 4 (2026-12-28): `docs/ops/drills.md`, `docs/ops/load.md`, `docs/security/p12-4-drills.md`.
  - `make drills` on the local unit: Postgres down gives 503 to devices at once, ServiceNotReady fires in 155–168 s, checks resume 3–4 s after Postgres returns without restarting any API; Valkey down keeps checks served (local limits), the customer API fails closed with 503, RateLimiterFallback fires; egress proxy down fails outbound calls fast and leaves checks and readiness alone; checks and readiness need no object store; a worker killed with SIGKILL is restarted by Docker at once and the job it left running is rescued and finished in 13–23 s; ops log retention deletes only expired rows. Full run 620 s, 0 failed, twice.
  - Containment: `TestIncidentHoldsPauseUntilSecurityReleases`, `TestUnprotectedChannelAndRollback`, `TestDeploymentApprovalRolloutAndWithdraw`, `TestGuardrailPausesOnlyWhenTheCustomerAskedForIt` pass (11.8 s).
  - Sealing keys now rotate without downtime: `<NAME>_PREVIOUS` opens old values, the worker's hourly `reseal` job rewrites webhook secrets and store keys (migration 00039 lets `pp_worker` update only those two columns, inside each organization's tenant context). `TestSealingKeyRotation`, unit tests for `sealing` and config. `docs/ops/key-rotation.md`, "Sealing keys".
  - River now retries a job left running after 5 minutes instead of an hour (jobs time out after one; HTTP, S3 and SMTP calls all honour the job's deadline). JobsFailing now reads a new `patchpilot_jobs_discarded_last_hour` gauge, since River's cleaner shrinks the per-state count.
  - Code review (2026-12-28) fixes: reseal runs per tenant without a cross-tenant policy, keeps every error, counts only rows it rewrote, survives the end of a rotation; `IDP_TOKEN_KEY_PREVIOUS` validated like the others.
  - k6 (`make load`, 1 CPU and 256 MiB per API, scratch copy of the dev database): update checks 0% errors up to 1,600/s (p95 3 ms, p99 130 ms there); event batches 1,600/s, 8,000 events/s stored, p95 8 ms; customer API 400/s, p95 1.4 ms. Laptop VM only.
- Slice 5 (2026-12-28): `infra/host/setup.sh`, `docs/ops/host-setup.md`, `docs/ops/on-call.md`. `make host-check`: shellcheck clean, `bash -n`, refuses to run without a key and on bad input, dry run in Ubuntu 24.04 changes nothing. Not run on a real VM.
- Slice 6 (2026-12-28): `docs/launch/` (SDK changelog, support matrix, migration notes, privacy, retention and subprocessor drafts marked for legal review, disclosure policy, go-live checklist with 23 founder and 20 engineering items). patchpilot-FE: `/.well-known/security.txt` (404 until `SECURITY_CONTACT` and `PUBLIC_SITE_ORIGIN` are set) and `/docs/security`; `pnpm turbo run lint typecheck test` 17/17, web build ok.

Checks (2026-12-28): `make lint` ok; `make test` ok; `make integration` ok (211.1 s, migrations up/down/up with 00039, new `TestSealingKeyRotation`); `make deploy-config` ok; `make deploy-check` 70/70; `make drills` 0 failed; `make host-check` ok; `make security`: govulncheck and osv-scanner clean, gitleaks reports 8 findings in commits from 2026-12-25 and 12-26 (test fixtures, generated code, a `check.sh` line), none from this work; they need a review before going into `.gitleaksignore`.

Open from slices 3–6 (in the go-live checklist): Slack and heartbeat delivery tested by config only; no alert on the egress proxy; no Valkey exporter; certificates for the staff-only hosts need public DNS or a DNS challenge; drills and load must be re-run on the first real host; request logs keep `X-Forwarded-For` although ADR-0022 says IP-free (E10, founder decision).

### Public site: docs, SEO, comparison and sign-up (2026-12-28)

Founder request. patchpilot-FE `src/web`: Sign in and Sign up in the header, phone menu, hero and closing CTA, linking to the console's `/api/v1/auth/login` (sign-up adds `signup=true`, which sends `prompt=create`); without `NEXT_PUBLIC_CONSOLE_URL` they fall back to `/docs/get-started`. New docs: Get started, FAQ, API, Migrate from CodePush or Expo, App Store and Google Play rules, Troubleshooting, Changelog (26 docs pages). New `/compare`, `/compare/expo-updates`, `/compare/codepush`: named competitors, no prices, every row sourced, "checked 28 December 2026", with a section on where others are stronger. SEO: `metadataBase` from `NEXT_PUBLIC_SITE_URL`, title template, canonical and Open Graph on every page, `sitemap.xml`, `robots.txt`, a generated OG image, Organization and SoftwareApplication data on home and BreadcrumbList on docs and compare pages. Fixed contradictions (webhook alerts, platform status, CLI description, PRODUCT.md scope). The unit's public-web build now gets both public URLs through `API_ENV` (`infra/deploy/compose.yaml`).

Checks: `pnpm turbo run lint typecheck test` 17/17; web build ok, every new page static (only `/docs/security` dynamic); crawl of the built site: 30 pages in the sitemap, each with one h1, the right canonical, `og:title` and parseable JSON-LD, 0 broken links or anchors; Playwright at 390 and 1440 px, light and dark: no sideways page scroll.

Open: the console's API token form offers 7 of the 11 scopes (no `data:*`, `store:*`); competitor facts need re-checking before launch; no per-page OG images.

### Visuals, contact without an account, MCP and agent skills (2026-12-28)

Founder request after the docs pass.
- Public site: Sign in and Sign up always visible (local console on 127.0.0.1:3000 in development; `NEXT_PUBLIC_CONSOLE_URL` in builds). Diagrams in `src/web/app/visuals/` (architecture, key chain, device lifecycle, entity map, quickstart path, CI boundary, deployment states, agent approval flow), an interactive rollout simulator (labelled illustration), a capability matrix and key-trust scorecard on the comparison pages, "At a glance" boxes. Competitor facts re-checked with sources (Expo rollback and bare-app requirement, Codemagic, Revopush, Hot Updater signing, MCP availability).
- Contact without an account (ADR-0033, `docs/security/p12-contact-requests.md`, migration 00040): public `POST /v1/contact` with honeypot, per-IP and per-address limits and one answer for all; confirmation link by email (worker makes the token, 30 minutes, single use); only confirmed requests reach the staff "Contact requests" inbox; replies by email; retention 72 h pending, 12 months closed, IP hash 30 days. Public `/contact` and `/contact/confirmed`; admin console pages.
- MCP (ADR-0034, `docs/security/p12-mcp.md`): `patchpilot mcp` (go-sdk v1.9.1, stdio) with 14 read tools and two drafts (`validate_update`, `request_deployment`), filtered by token scopes; no publish, approve, rollback or signing tool. New REST reads `GET /v1/apps/{appId}/updates/{updateId}/health` and `/problems` (apps:read). Claude Code plugin and marketplace plus Codex skills and config in `integrations/agents/`; docs `/docs/ai`.

Checks: `make lint`, `make test`, `make api-lint`, `make proto-lint` ok; generated code current; `make integration` ok (198.3 s, migrations up/down/up with 00040); `make security` clean (no vulnerabilities, no leaks); `TestContact*` 6/6, `TestUpdateHealthAndProblemsOverREST` ok; `claude plugin validate --strict` ok; `codex mcp list` parses the config. Frontend `pnpm turbo run lint typecheck test` 17/17, web and admin builds ok; crawl of 32 public pages 0 problems; Playwright at 390 and 1440 px, light and dark, motion on and off: no sideways scroll, every visible diagram named, no page errors.

Open: RPC package 0.13.0 (contact RPC) unpublished, so the admin console builds against a local copy and a clean `pnpm install` fails until it is published; `src/api/package.json` still points at a 0.12.0 tarball that no longer exists. The contact form needs SMTP, `PUBLIC_SITE_ORIGIN` and `CONTACT_IP_HASH_KEY` (503 without them). No live MCP run against the dev stack with a real token. No CAPTCHA (rate limits only).

### Launch copy, Support page, platform comparison (2026-12-28)

Founder decisions for today's deploy: no launch-status wording on the public site; SDKs and the CLI are provided on request through Support ("Ask Support for access to the SDK packages and the CLI"); security reports go to the support form (`/support?topic=security`) until `SECURITY_CONTACT` is set, and security.txt always publishes a working contact. New `/support` (paths for customers, visitors, security, self-serve; form with topic from the URL); `/contact` redirects there. `/compare` has platform tabs (React Native, Flutter, native, KMP, flags and config, store releases) and three new pages (Flutter, feature flags, store releases) with sourced facts; platform coverage graphic and platform cards on home. Checks: `pnpm turbo run lint typecheck test` 17/17, web build ok, crawl of 35 pages 0 problems, no launch wording in rendered pages, no sideways scroll at 390/1440 light and dark.

Removed from the public site at the founder's request, still true and still open: the independent review of the signing design (R2), legal review of the disclosure safe harbour and the privacy drafts, physical iPhone test (R4). Deploy blocker: `src/api/package.json` points `@sohantalukder/patchpilot-rpc` at a tarball in a deleted temp folder, so the customer and admin web images can't build until 0.13.0 is published or vendored.

Founder-only (listed at the gate, not done by me): independent pentest, host and domain, production IdP (ADR-0003), backup bucket and keys, Paddle seller eligibility (R6), trademark search (R10), physical iPhone test (R4), legal review, pilot customers, publishing SDKs, go-live approval.

### P12 founder request: turning the sign-in code off (2026-12-26)

Each person can turn the emailed sign-in code off in Settings, Security. It is on by default. Step-up sign-ins always send the code, and turning it off needs a recent second-factor sign-in (ADR-0003 3e; migration 00032; `customer.v1.Session/SetSignInCode`). The founder accepted the trade-off: someone with only the password of a person who turned the code off can sign in as them, short of step-up actions.

Checks (2026-12-26):
- `go test ./internal/domain/identity`: ok (`sign_in_code_test.go`).
- `make integration`: ok, 221 s (migrations up/down/up; `TestAPersonCanTurnTheSignInCodeOff` against Keycloak, Postgres and Mailpit).
- `make lint`, `make test`: ok.
- patchpilot-FE `pnpm turbo run lint typecheck test`: 17/17, with 351 customer tests.
- e2e `10-sign-in-code`, `sign-in`, `01-customer-access` (chromium): 6 passed.

Open: the RPC package with `SetSignInCode` (0.12.0) is not published; the frontend builds against a local tarball.

### P12 founder request: email alerts (2026-12-26)

Each member chooses, per organization, which alert events are emailed to their verified sign-in address (Settings, Notifications). It covers the webhook events except store syncs, limited to what their role may see. There is a new `deployment.approval_requested` event for webhooks and email. The worker sends branded emails through the sign-in code mail server; Resend over SMTPS is the founder's provider. ADR-0026 amendment; migration 00033; `customer.v1.EmailAlerts`.

Checks (2026-12-26):
- `make integration`: ok, 201 s. Migrations up/down/up; `TestEmailAlerts` covers role limits, a stranger, a real send to Mailpit, and skipping someone who left. `TestTenancyTablesAreCustomerOnlyAndAuditIsAppendOnly` still holds: the worker can't read `memberships`.
- `make test`, `make lint`, `make deploy-config`: ok.
- patchpilot-FE `pnpm turbo run lint typecheck test`: 17/17, with 354 customer tests.
- e2e `11-notifications` (chromium): passed.
- I looked at the email in Mailpit at desktop and phone widths.

Open: the Resend account, API key and verified sending domain (founder); RPC package 0.12.0 unpublished; no delivery log or failure notice for alert emails in the console.

### P12 founder request: insights, slice 1 (2026-12-26)

The insights plan (https://claude.ai/artifact/XEnKYcnpE44CYYi8TgvstJ) was approved with every recommendation accepted. Slice 1 adds an Insights tab on each React Native app, built on data that already exists. It has four figures: daily active installations, updates downloaded, download failure rate and rollback rate. Active installations over 7 days, 30 days, 90 days, 12 months or custom dates can be shown in total, by platform or by update, with an optional comparison to the period before. Ranges longer than the plan keeps are locked and name the plan that keeps them. Below that are delivery per day and versions in use. ADR-0017 amendment; migration 00034; `GetAppInsights`.

Checks (2026-12-26): `make integration` ok (203 s; the rollup test covers delivery, runtimes, tenancy and the 731-day limit); `make lint`, `make test` ok; patchpilot-FE 17/17 (customer 362, ui 36). I checked the page in a browser against a week of device events sent through the local delivery API.

Next slices: 2 failed devices, 3 organization usage panel, 4 weekly and monthly active plus new installations, 5 best time to release, 6 OS and SDK version in events.

### P12 founder request: insights, slice 2, failed devices (2026-12-26)

Each signed update has a Problems section. It shows installations by problem in plain words with the usual fix (download failures by reason, rollbacks by reason, stuck before starting or confirming), and a family filter. The affected installations are listed with platform, build, channel, failed tries and last seen; the list can be searched by ID start, paged and exported as CSV. One installation's history opens in a dialog, where owners and admins can delete its data. ADR-0017 amendment; migration 00035.

Checks (2026-12-26): `make integration` ok (208 s; `TestFailedDevices` covers every state, the plan window, filters, the LIKE escape, paging, the timeline, bad input and another organization); `make lint` ok; patchpilot-FE 17/17 (customer 371). I checked the section and the history dialog in a browser against the seeded device reports.

### P12 founder request: insights, slice 3, organization usage (2026-12-27)

The organization home now always shows this month's usage panel, which replaces the line that appeared only near the limit. It shows activations against the plan with a colored meter, and a running-total chart against a dashed limit line. Below that, a straight-line estimate gives the month-end total and the day the limit would be passed, followed by the reset date, apps against the plan's limit, and activations per app (top five plus the rest). A warning lists apps with a live rollout whose devices reported before but nothing for 24 hours, each linking to its Insights tab. Backend: `GetUsage.by_day` (from `usage_ledger.recorded_at`, no migration) and `Analytics.ListSilentApps` (any member). In the frontend, the charts' screen-reader tables made phone pages scroll sideways; they are now wrapped, so each table stays 1px wide.

Checks (2026-12-27): `make integration` ok (217 s; `TestSilentApps`, and the ledger test now adds up `by_day`); `make lint` ok; patchpilot-FE 17/17 (customer 372). I checked the org home and Insights in a browser at 1440 and 390 px: no sideways scroll.

### P12 founder request: insights, slice 4, weekly and monthly active, new installations (2026-12-27)

The Insights figures are now daily, weekly and monthly active installations and new installations, each compared with the period before. The chart can count daily, weekly, monthly or new (only daily splits by platform or update). Delivery figures moved into the Delivery section. Backend: `telemetry_daily_reach` and the hashed `telemetry_installations` (migration 00036), `GetAppInsights.reach`, and deleting an installation's data also deletes its hash. ADR-0017 amendment.

Checks (2026-12-27): `make integration` ok (211 s; the rollup test checks reach and new installations on two days and that the hash goes with a deletion); `make lint` ok; patchpilot-FE 17/17 (customer 373).

### P12 founder request: insights, slice 5, best time to release (2026-12-27)

The Insights tab has a "Best time to release" heatmap: app starts by weekday and hour over the last 28 days, in the viewer's time zone, with the quietest and busiest hours named. Each cell can be focused for its value, and a screen-reader table carries every value. Backend: `telemetry_hourly_sessions` (migration 00037), 8-week retention, `GetAppInsights.hours`. ADR-0017 amendment.

Checks (2026-12-27): `make integration` ok (189 s; the rollup test checks two hours); `make lint` ok; patchpilot-FE 17/17 (ui 41 with a time-zone shift test, customer 373). Checked in a browser against the seeded reports.

### P12 founder request: insights, slice 6, OS and SDK version (2026-12-27)

Device event batches may carry the OS major.minor version and the SDK version (optional; malformed values refused). They are stored with each event (migration 00038) and shown in failed devices, the CSV and the installation timeline. The React Native SDK 0.2.0 sends both from its native modules; the data SDKs send no events, so no other SDK changes. The SDK README and the public SDK docs say what is sent. ADR-0017 amendment.

Checks (2026-12-27): `make integration` ok (216 s; failed devices show the versions, and a patch-level OS version and a non-version SDK are refused); `make sdk-test` ok (Kotlin engine scenarios with a new device scenario and the version-matches-package check; Swift 5 tests); `make lint` ok; patchpilot-FE 17/17. Not compiled here: the Android and iOS module wrappers that pass the values in (they need a React Native host app); one line each.

Open: SDK 0.2.0 is not published (founder approval); deploy the server before it.

### Founder request: code updates beyond React Native, plan only (2026-12-28)

`docs/plans/code-updates-flutter-and-native.md` plans two tracks. Track A: Dart code updates for Flutter through a forked engine that interprets changed code, starting with a 6 to 10 week spike on physical devices. Track B: signed UI documents (`ui-v1` in the data protocol) rendered by Compose, SwiftUI and `rfw`, for native Android, native iOS, KMP and Flutter. Store rules (Play's executable-code ban, Apple 2.5.2) rule out compiled Kotlin or Swift code updates. Nothing is built; each track needs an ADR and founder approval first.

### Track B slice B0: signed UI screens, grammar and reference (2026-12-28)

ADR-0035 adds server-driven UI as signed `ui-v1` screens: the resource `ui/<id>.json` of an ordinary data revision, so signing, the two keys, rollout and withdrawal are unchanged and there is no migration or protocol change. `docs/spec/ui-v1.md` defines catalog 1 (eleven components), text bindings to string config, `navigate`/`openUrl`/`call` actions, limits and failure classes. `internal/signing/ui.go` is the reference parser (`ParseScreen`, `Screen.Resolve`), with new failure classes `limit`, `component`, `action` and `binding`. `docs/spec/vectors/ui-v1.json` holds 51 shared vectors. CLI: `patchpilot ui validate`, and `data resource add` refuses a bad screen in a `ui/` folder before upload. Security note `docs/security/p13-ui-screens.md`; Track A spike brief `docs/plans/flutter-code-push-spike.md`.

Checks (2026-12-28): `go test ./internal/signing` ok (51 vectors); `go test -fuzz FuzzParseScreen -fuzztime 20s` ok (1,083,209 inputs); `go test ./internal/cli` ok; `make lint` ok; `make test` ok. Not run: `make integration` (no database or server code changed).

Open: founder and security sign-off on ADR-0035. Next slice B1: the Kotlin parser passing the vectors, then the Compose renderer module.

### Founder request: app monitoring (logs, errors, crashes), plan only (2026-12-28)

`docs/plans/app-monitoring.md` plans customer-app logs, errors and crashes in the console, after reading how Sentry and Datadog work. Records come in on a new `POST /v1/logs` on delivery-api, are kept in partitioned PostgreSQL tables, grouped into issues by the worker, and tied to the update each session ran. Nothing is built.

Founder scope the same day: each error shows its code, the scenario before it and full device and app details; screenshot, a 30-second video before the error, IP address and location are options the customer turns on per app. The plan now has nine phases, M0 to M8.

The founder approved the plan with every recommendation on 2026-12-28.

### P14 app monitoring, M0: contract (2026-12-28)

Documents only. ADR-0036 fixes the design: PatchPilot's own `monitor-v1` protocol on `POST /v1/logs`, separate tables from device events, off by default with a switch per option, redaction on device and server, PostgreSQL partitioned by day, symbolicate then group, native crashes from the OS's own reports, no staff access. `docs/spec/monitor-v1.md` defines the batch, the records, what the server does, redaction and the fingerprint. `docs/security/p14-app-monitoring.md` lists each threat with the test the later phases owe. The threat model gains T28 to T30, the data classification lists the planned tables, and ADR-0007 and ADR-0017 carry amendments.

Changed from the plan: the OpenAPI entry for `/v1/logs` and the shared vectors move to M1 and M2. The delivery contract generates the Go server, so adding the path needs its handler, and vectors without a reference implementation can't be checked.

Checks (2026-12-28): none apply; no code, contract or migration changed. Not run: `make lint`, `make test`, `make integration`.

Open for the M0 gate: founder review of ADR-0036 and the spec; the daily record cap per plan (after the M1 load test); the DB-IP file is downloaded by the operator when M2 needs it.

Console layout (founder pick, 2026-12-28, from three previews): one error opens as a full page in two columns, the code and stack on the left with the screenshot or video below it, the scenario timeline and the device and app details on the right, and the trend, affected updates and installations underneath.

Next: M1, logs end to end. Migration for `app_log_records`, `app_monitoring_settings` and `app_monitoring_daily`; `/v1/logs` in the delivery contract with the decoder, redactor and their vectors; the log API, ring, queue and consent in the React Native SDK; `customer.v1.Monitoring.ListLogs`; the Logs page; a load test.

### P14 app monitoring: plan version 2 after deeper research (2026-12-28)

The founder asked for deeper research and a new plan before reviewing. Five studies read vendor source code and docs, platform docs, the PostgreSQL manual and the store and privacy rules, each told to find faults in version 1. `docs/plans/app-monitoring.md` is rewritten: section 2 lists every change with its evidence, section 7 has nine decisions, section 9 what couldn't be confirmed.

Largest changes: KSCrash on iOS (OS reports alone are unreliable); Android crashes from the JVM handler plus `ApplicationExitInfo` matched to an on-disk timeline; a launch-crash fast path; three-state consent; session records; partitions by server day with Valkey dedupe; a hashes table and sampling for grouping; Hermes maps keyed by bundle digest; R8 as a port of `rust-proguard`; native symbols converted in the CLI; screenshot before video with masking that fails closed; a remote kill switch; no free storage sent on iOS. Eleven phases, M0 to M9 and a later list.

ADR-0036, the `monitor-v1` spec and the P14 security note are marked out of date and are not yet rewritten. No code. Checks: none apply.

Founder answers (2026-12-28): the three dependencies accepted; the IP option keeps two levels with the full address available; pausing a rollout on crash rate is the customer's choice (a guardrail set to alert or pause, now in M6); the hosting region depends on the customer; pricing is to be fair, figures after the M1 load test. Three recommendations went unanswered and stand: Android native crashes from OS reports first, a symbol-conversion helper chosen by a spike, screenshot and video kept as M7 and M8.

M0 redone the same day: ADR-0036, `docs/spec/monitor-v1.md` and `docs/security/p14-app-monitoring.md` are rewritten from plan version 2. No code, contract or migration changed, so no checks apply.

Open for the M0 gate: founder review of the rewritten ADR-0036 and spec. Before launch, not before M1: a lawyer's reading of EU transfers and Bangladesh's rules for bank data; the record allowance per plan.

Next: M1, logs and sessions. Migration for `app_log_records`, `app_sessions_hourly`, `app_ingest_hourly` and `app_monitoring_settings` with partition functions; `/v1/logs` in the delivery contract with the decoder, limits, Valkey dedupe, redactor and their vectors; the log API, timeline file, queue, three-state consent, remote stop and session records in the React Native SDK; `customer.v1.Monitoring.ListLogs`; the Logs page; a load test.

### P14 app monitoring: second review of the design (2026-12-29)

The founder said the design still had many issues and asked for more research before any start. Five reviews read plan version 2, ADR-0036, the spec and the security note against this repository's code and the frontend's, each told to find faults. `docs/plans/app-monitoring-review.md` lists 35 numbered faults with fixes, the wrong statements, the product gaps and a capacity estimate.

The worst: the Valkey dedupe drops batches after a failed insert; one bad value refuses a whole batch; the remote stop wipes queues on an unknown runtime and can't stop an SDK that crashes at start; adding monitoring config to the embedded file turns OTA off on shipped SDKs; a launch crash is attributed to the wrong update after rollback; nothing ties a store build's bundle to its map; the partition removal can't run in a function; ingest shares a process with `/v1/check`; counts that steer guardrails are forgeable; end users' data would reach staging's request log, backups and the artifact store; Flutter and native apps get nothing until the last phase and the protocol can't carry them.

Plan version 2, ADR-0036, the spec and the security note are not to be built from. No code. Checks: none apply.

Open: three founder questions at the end of the review file (first app and framework; the screen that matters; replacement or stability view). Plan version 3 follows the answers.

### P14 app monitoring: plan version 3 (2026-12-29)

Founder answers to the review's three questions: React Native and Flutter both from the start; readable errors, the screenshot and the video all in the first release; a full replacement for Sentry and Crashlytics. `docs/plans/app-monitoring.md` is rewritten as version 3 with a fix for each of the review's 35 faults.

Shape: one monitor core in Kotlin and Swift with thin React Native and Flutter wrappers, as a separate SDK package with its own embedded config; a separate `ingest-api` container; a config endpoint that carries the stop switch and an installation token; errors through an inbox the worker drains; partitions by retention class and day, managed by a `migrate partitions` command; a console area called Stability. Four releases: readable errors with screenshot and video (phases A0 to A5), native crashes (B1 to B3), logs, alerts and guardrail (C1 to C3), and the remaining replacement items.

ADR-0036, the spec and the security note are marked not to be built from. No code. Checks: none apply.

Open: founder review of plan version 3 and the six decisions in its section 12. Next after approval: phase A0.

### P14 app monitoring, phase A0: contract (2026-12-29)

The founder accepted plan version 3's recommendations: the daily record caps (Free 10,000, Starter 100,000, Pro 500,000, Business 2,000,000 per app), monthly active installations as the measure for Flutter and native apps, `monitoring.sensitive` for owner, admin and developer, and user IDs hashed by default.

Documents only. ADR-0036 (third version) records 31 decisions. `docs/spec/monitor-v1.md` defines the `config` and `records` calls, per-record validation, the installation token, sessions, redaction with exact patterns, and grouping with three hashes. `docs/security/p14-app-monitoring.md` has a table of every store a monitoring byte can reach and the test each phase owes. Amendments: ADR-0006 (partitioning), ADR-0011 (`ingest-api`), ADR-0020 (grants exclude monitoring); the threat model's T28 to T30 and the planned tables in the data classification are rewritten.

Changed from the plan: the first vectors, the `ingest-api` contract file and the console layouts are not in A0. Vectors and the contract come with their code in A1; each layout is shown with previews in the phase that builds its page. The config call is a POST, so IDs stay out of URLs.

Checks (2026-12-29): none apply; no code, contract or migration changed.

Open for the A0 gate: founder review of ADR-0036 and the spec. The founder's to do: choose test phones before A4; the lawyer's reading before any customer's real users send data.

Next: A1, foundation. The `ingest-api` binary, role and container; migrations and `migrate partitions`; the config and records calls with limits, caps and tokens; the monitor core in Kotlin and Swift; the React Native and Flutter wrappers; `patchpilot monitor embed`; the Setup screen; the load test with a flood against `/v1/check`. Gate: a test error from a React Native and a Flutter demo app appears in the console.

### Founder decisions (2026-12-30)

- Gates approved: P12 hardening and launch, P13 Track B slice B0 (ADR-0035 and `ui-v1`), P14 phase A0 (ADR-0036 and `monitor-v1`). External items stay open: pentest, a lawyer's reading, real-host drills, the physical iPhone test and an outside security review of ADR-0035.
- P11 started, on the engine-fork route (patch any Dart code, like Shorebird), after research found Shorebird the only production system, its interpreter and linker work in a private Dart SDK fork, and Google Play's wording on downloaded native code a risk for compiled Dart patches. ADR and plan come before any code.
- Insights: the charts are to show everything. Today stays on the charts, drawn as partial. Country is collected, on by default per app: the server looks the address up in an offline country file at ingest, keeps only the country and never stores the address. Customers must then declare approximate location in their store privacy labels. This needs ADR-0017 and ADR-0007 amendments first.

Research files (2026-12-30): the P11 study and the insights gap study, summarized in the P11 and insights sections below as each slice lands.


### Insights completion, slice A: every value readable (2026-12-30)

Founder report: the charts did not show all their information. Research (`docs/research/2026-12-30-insights-gaps.md`) and screenshots at 1440 and 390 px found values only on mouse hover, today's partial day shown as a full one ("Daily active 0"), three ticks per axis, cut-off labels, silent top-N lists and a heatmap whose evening hours sat in a hidden scroll area on phones. Frontend only (patchpilot-FE), no contract change.

- Every chart (`LineChart`, `DailyColumns`, `WeekHourHeatmap`) answers taps as well as hover and focus, keeps the tapped day, and has "Show values", which opens the full table that screen readers already had.
- Today is drawn as partial: a dotted last segment or a lighter last column, "(so far)" in the readout and the table. The Daily active figure reads the last full day and names today's count so far; its comparison uses the matching day before.
- Axes: 3 to 6 whole-step value lines (`axisTicks`), up to 6 evenly spaced dates (`spread`), and point markers up to 14 days.
- `BarList` wraps long labels, never draws past 100%, and takes `limit` with "Show all N" (versions in use shows 8 first). The org usage panel's "Other apps" bar no longer overflows.
- The heatmap fits a 390 px screen with every hour label.

Checks (2026-12-30): patchpilot-FE `pnpm run ci` 20/20 (ui 47, customer 375, admin 65, web 197). Browser check against the local stack's seeded app at 1440 and 390 px: no sideways scroll; a tap on Dec 25 reads out 51; the values table opens; today's segment is dotted.

Next: slice B, the dimensions already collected (OS version, SDK version, channel, failure reasons) rolled up daily before the 90-day raw window drops them, plus adoption of each update and the full delivery funnel per day.

### Insights completion, slice B: what devices already send, charted (2026-12-30)

Backend: migration 00041 (`telemetry_daily_dimensions`, `telemetry_daily_errors`, forced RLS, worker write and customer-API read grants, the raw window's days marked dirty); worker recompute fills both; `GetAppInsights.dimensions` and `.errors`; ADR-0017 amendment. RPC package 0.14.0, packed locally into patchpilot-FE `src/api/vendor/` (not published).

Frontend, on the Insights tab:
- Adoption: each update's share of the day's active installations (a gap on days nobody was active), and every update's installations on the last full day.
- Delivery shows all five stages per day: downloaded, failed, started, healthy, rolled back.
- Failure reasons: installations per reason in plain words (the Problems labels) over the range, and the main reasons per day.
- Devices: platform, OS version, SDK version, channel and native build, every value on the last full day with its share and the largest values over the range. "Native build" replaces the old Versions in use section, so there is one breakdown path (`breakdown-rules.ts`).
- `LineChart` accepts missing values and draws them as gaps.

Checks (2026-12-30): `make integration` ok (224.9 s; migrations up/down/up with 00041; `TestRollupCountsInstallationsOnceADay` now checks dimensions with and without versions and the three reasons); `make lint` ok; `make test` ok; `make proto-lint` ok. patchpilot-FE `pnpm run ci` 20/20 (customer 380, ui 48). Local stack: migrated the dev database, the worker filled 7 days for the seeded app, page checked at 1440 and 390 px with no sideways scroll. The seeded reports come from an SDK before 0.2.0, so OS and SDK read "Not reported" there.

Open: RPC 0.14.0 needs publishing (founder approval) before a clean `pnpm install` works outside this machine; deploy the backend before the frontend.

Next: country, after the ADR-0017 and ADR-0007 amendments.

### Insights completion, slice C: country (2026-12-30)

Founder decision: record country, on by default per app. ADR-0017 and ADR-0007 amendments first, then:

- `internal/platform/geoip`: a country code from a local DB-IP Country Lite file (`github.com/oschwald/maxminddb-golang/v2` v2.10.0, the GeoIP reader approved on 2026-12-28; chosen so `golang.org/x/tools` stays where it was). Private and loopback addresses have none.
- delivery-api reads `GEOIP_COUNTRY_FILE`; without it, it logs that country lookup is off and records none. `POST /v1/events` looks up the same client address the rate limits use and passes only the code on. No contract change for devices.
- Migration 00042: `apps.record_country` (default true; customer-API update grant; delivery reads only `org_id, id, record_country`), `device_events.country` (ISO code or NULL), `'country'` added to the dimensions rollup. Ingest stores the code only when the app records country.
- `customer.v1.Apps.SetAppCountry` (owners and admins, audited `app.country_on` / `app.country_off`) and `App.record_country`. RPC package 0.15.0, packed locally.
- Deploy unit: optional `GEOIP_COUNTRY_FILE` with `infra/deploy/geoip/` mounted read-only (`*.mmdb` ignored by git); `production.env.example` says where to put the file.
- Console: a "Record country" switch on the app page (read-only text for other roles), Country in Insights → Devices with English names and the DB-IP credit. SDK README, public SDK docs and the privacy draft say what is recorded and that customers must declare approximate location.

Checks (2026-12-30): `make integration` ok (216.9 s; migrations up/down/up with 00042; new `TestCountryIsRecordedUnlessTheAppTurnsItOff`: on by default, the code stored and rolled up, a developer refused, an owner turns it off with an audit row, later events stored without a country; the privilege test pins delivery to `record_country`); `make lint`, `make test` ok; `go test ./internal/platform/geoip` with the real DB-IP December 2026 file (`GEOIP_TEST_FILE`) ok; `make deploy-config` ok. patchpilot-FE `pnpm run ci` 20/20 (customer 383). Browser: the switch and the Country view's empty state with the credit.

Not done or open: the DB-IP file is not committed and must be downloaded monthly by the operator (no automatic refresh yet); no children's-app switch exists to force country off (none was built before); RPC 0.15.0 unpublished; customers' privacy-label change needs a line in the launch announcement; legal reading of the privacy draft still open.

## P11

Milestone: P11 Flutter code updates (research to engine fork)
Status: IN PROGRESS. Phase P11.0 (desk, licences, toolchain, budgets). The founder started P11 on 2026-12-30 and chose the engine-fork route.
Dependencies: P1–P9 for the RN MVP; P10. Not an MVP dependency.

### P11.0, research and route (2026-12-30)

Research (`docs/research/2026-12-30-flutter-code-push.md`, primary sources listed there): Shorebird is the only production Flutter code-push system. Its interpreter, stable-output compiler and linker sit in a private Dart SDK fork. On Android it ships AOT machine code, which matches Play's literal ban on downloaded `.so` and native code. Apple allows downloaded interpreted code that keeps the app's purpose. The research recommended seam-based interpreted patches and deferring the fork. The founder chose the fork so patches can change any Dart function.

ADR-0037 (accepted for the route): fork the Flutter monorepo and the Dart SDK at one pinned stable. Interpret changed functions on both platforms, never AOT. Use the existing content and deployment signatures with native verification before the engine sees a file. Keep the engine and Dart code in a separate `patchpilot-flutter` repository. Six phases, each with a gate (`docs/plans/p11-flutter-engine-fork.md`); nothing is advertised before the security review and store trial pass. The old spike brief is marked superseded. Policy wording and licences are recorded in `docs/security/policy-and-licensing-review.md` (SP7 in progress).

Toolchain on this Mac: Apple M4, 16 GB RAM, Xcode 27.0, NDK 28.2, Flutter 3.47.9. No depot_tools, gn or ninja. 48 GiB of free disk, likely too little for an engine checkout and builds; P11.1 records the real figure.

Checks: none apply (documents only; no code, contract or migration changed).

Open for gate G0 (founder): performance and size budgets before anything is measured; written counsel opinions for Apple and Play; staffing for the interpreter and linker work (Dart VM and engine experience), or acceptance of a slower pace; disk for engine builds; approval to create the `patchpilot-flutter` repository.

Next after G0: P11.1, a stock engine built from source and a forked engine with a verified-patch loader hook, on the Android emulator.

### Founder request: organizations get delete, and edit and delete from every list (2026-12-30)

Organizations already had create, read (list, get) and update (rename). The founder asked for delete, and for edit and delete buttons on every organization in the lists. Founder decisions: a 30-day grace period, deletion blocked while a subscription isn't canceled, one minimal record kept after the purge. ADR-0038.

- Migration 00043: `organizations.delete_after`; `organization_deletions` (ID, name, who asked, when, purge date, restored, purged; staff and worker read it); a `<table>_purge` policy for the owner role on all 48 tables with `org_id`, active only while `app.purge_org_id` is set; `purge_organization(org)`, a security-definer function only `pp_worker` may run. It re-checks the date and deletes every row in dependency order in one transaction.
- API: `DeleteOrganization` (owner, exact name, refused while a subscription is live; audited) and `RestoreOrganization` (owner; audited). No fresh sign-in: the founder reported the step-up sending them into a two-factor setup they couldn't finish, so it was dropped for these two (ADR-0038 point 1); `Organization.delete_time`. While a purge is pending, the member gate and the API token gate answer not found, invitations to the organization can't be accepted, and only owners see it in their list. Delivery keeps serving installed apps until the purge.
- Worker: a daily `organization_purge` job deletes the organization's artifact and attachment files by the keys its rows list (the worker has no bucket listing), then calls the function. `objstore.DeleteVerified` was added.
- Console: a three-dot menu on every organization card (home) and row (Settings → Your organizations) with View, Edit (owners and admins) and Delete (owners), and the whole card opens the organization; a Delete section in Settings → General for owners; organizations waiting to be deleted show a "Deletes <date>" chip and a small Restore button in the card's top row, so the card keeps its height; organization switchers leave them out. RPC package 0.16.0, vendored.

Checks (2026-12-30): `make integration` ok (209.3 s; migrations up/down/up with 00043; `TestDeleteOrganizationLocksRestoresAndPurges`: an admin, a wrong name and a live subscription are refused; the locked organization answers not found and only owners list it; restore by a developer is refused and by the owner works; a purge before the date does nothing; after it, every table holds no row of a fully populated organization and the record keeps the name. `TestEveryTenantTableIsPurgeable` fails for any future table with `org_id` and no purge policy); `make lint`, `make test`, `make proto-lint` ok. patchpilot-FE `pnpm run ci` 20/20 (customer 388). Browser against the local stack: create, rename from the card, delete from the card with the typed name, the card shows the purge date, restore.

Open: stored-file deletion is exercised by the integration test without checking each object is gone; backups keep data until they rotate (ADR-0032); RPC 0.16.0 unpublished; a staff view of `organization_deletions` is not built.

### Founder request: data SDK sessions, one demo app per framework, and app edit and delete (2026-12-30)

The founder asked to keep only the `sohan` organization locally, create an app per framework (React Native, Flutter, KMP, Kotlin, Swift), run each on the simulator and emulator, and see every report in the charts. Data-only apps sent no telemetry at all, so the founder chose to add it ("Add real telemetry"). Mid-way they also asked to edit and delete apps; decisions: a 30-day restore window, and edit covers the name, store IDs and adding a platform.

- Local data only: every other organization in the dev database was purged with `purge_organization`. Not a code change.
- ADR-0039, migration 00044: `EventBatch.runtimeId` is optional for batches of `session_start` only; new optional `appVersion`; `device_events.runtime_id` nullable for sessions and a new `app_version` column; delivery accepts such a batch only for a platform the app has (column-limited read of `app_platforms`), else stores nothing and answers 202. The runtimes rollup skips these sessions and the dimensions rollup adds `app_version`. Kotlin (Android, JVM, iOS) and Swift SDKs gain `reportSession()`; the Flutter plugin forwards it (Pigeon). Console: Insights → Devices gains "App version"; the Insights tab and the overview's Fleet chart now show for every framework, and data apps leave out Adoption and Delivery (code updates only).
- `examples/data-demo`: `DEMO_APP` picks kotlin, swift, kmp, flutter or rn, each its own app in `ORG_NAME`; `setup-all.sh` runs all five; Keycloak OTP via `PATCHPILOT_OTP`. Every example app calls `reportSession()` at launch.
- ADR-0040, migration 00045: `UpdateApp` (owners and admins; name, store IDs, add a platform; slug fixed), `DeleteApp` (owner, exact name) and `RestoreApp` (owner), all audited; `App.delete_time`. A restrictive policy on `apps` and a `<table>_app_live` policy on each of the 27 tables with `app_id` lock a deleted app for the customer API; owners' `ListApps` still shows it. The daily `app_purge` job deletes the app's files (keeping verified objects another app uses) and calls `purge_app`. `usage_ledger` keeps its rows, so its foreign key to `updates` was dropped. RPC package 0.17.0, vendored in patchpilot-FE.
- Console: a compact vertical three-dot menu on each app row (View, Edit for owners and admins, Delete for owners, after a divider) and in the app page header (Open Data or Deploy an update, Edit, Delete; it replaced the header button), Edit and Delete dialogs; the organization menu got the same look, and for apps waiting to be deleted a "Deletes <date>" chip with Restore. Sidebar, palette and other app lists leave deleted apps out.

Checks (2026-12-30): `make integration` ok (227.0 s; migrations up/down/up with 00044 and 00045. New: `TestDataSDKSessionsReachInsights`, `TestUpdateApp`, `TestDeleteAppLocksRestoresAndPurges` (an admin and a wrong name refused; reads, edits and API tokens get not found; developers don't list it; delivery still accepts events; restore by owners only; after the purge no app table keeps a row, the shared verified object survives and the billing row stays), `TestEveryAppTableFollowsItsApp`. The privilege test pins delivery to three `app_platforms` columns and the worker to `apps (org_id, id, delete_after)`. The dev `dev-customer` authenticator was removed at the founder's request, so the sign-in tests pass again); `make lint`, `make test`, `make proto-lint` ok; Kotlin SDK `jvmTest` ok; Swift SDK `swift test` 13 passed; Flutter plugin `flutter test` 13 passed, `flutter analyze` clean. patchpilot-FE `pnpm run ci` 20/20.
Devices: the Kotlin and KMP apps and the RN release build on emulator-5554 (Android 16), and the Swift, KMP and Flutter apps and the RN release build on the iPhone 18 Pro simulator (iOS 27), plus Flutter on Android: each of the 8 app and platform pairs stored a session; after the rollup, `GetAppInsights` returns reach, OS, SDK, channel and app version for all five apps.

Not done or open: country stays empty for local traffic (loopback has no country); history starts today; update funnels, failed devices and Native build stay React Native only; a failed session report is dropped (no queue); the app edit and delete UI was checked by component tests and typecheck, not yet clicked through in the browser; the dev database needed one manual statement to match the final 00045, because an earlier draft had been applied; RPC 0.17.0 unpublished.

### Founder request: remove AI slop and wrong information from the console and the public site (2026-12-30)

Two read-only audits checked every user-facing string in patchpilot-FE (`src/customer`, `src/ui`, `src/web`) against the ADRs, PROGRESS, the proto contracts, the CLI flags and the SDK READMEs; the main findings were checked by hand. Fixes, all copy or small UI:

- False or outdated claims: "never holds a private key" now covers signing keys only and names the sealed store key; the sign-in panels (console and the Keycloak theme here) no longer promise Flutter or native over-the-air updates; failed updates go back to the last good bundle, not the store build; the home page guardrail copy says a guardrail you set pauses the rollout, and the simulator uses the real minimum sample (100); "automatic rollback" became on-device fallback; "bare React Native" where support is meant; data docs, FAQ, SDK pages and changelog describe `reportSession()` and the country lookup; "tamper-proof" removed.
- Console: the token form can create the `data:*` and `store:*` scopes; Fleet hides update coverage and billed activations for data apps; framework hints include store releases; Insights, the silent-apps banner, signing roots, usage panel, export and webhook hints match what the backend does; the update snippet starts with `patchpilot bundle`; "Register an app" shows only to owners and admins; Data in the palette for React Native apps.
- Founder decisions applied: prices marked provisional; the store-policy reading of Hermes bytecode says it has not had an independent review; store commands are said to be tested against simulated stores only. Launch-status wording stays off the site (decision of 2026-12-28).
- Slop: staged two-beat headings rewritten, a repeated sentence said once, "Common questions", one decorative accent instead of four, one sign-up label, arbitrary platform icons removed; console headings, not-found screens, placeholders and status colours made consistent.

Checks (2026-12-30): patchpilot-FE `pnpm run ci` 20/20 (customer 405 tests, web 197, ui 48). Not checked in a browser. Not covered: the staff dashboard, competitor facts against vendor sources, and a few docs pages only skimmed (API, webhooks, CI, troubleshooting).

### P14 app monitoring, phase A1 slice 1: ingest-api (2026-12-30)

A1 is split into four slices: 1 the server that takes records (this one); 2 the deploy unit (container, role provisioning, edge route, metrics target, the `migrate partitions` timer and its alert) and the load test flooding ingest while timing `/v1/check`; 3 the monitor core in Kotlin and Swift with `patchpilot monitor embed`; 4 the React Native and Flutter wrappers, the demo apps and the Setup screen, which reaches the gate (a test error from both demo apps shows in the console).

Built:
- `cmd/ingest-api` on :8084 with role `pp_ingest_api`, `api/ingest.v1.yaml`, `internal/transport/ingest`. `POST /v1/monitor/config` answers the state, capture options and an installation token; `POST /v1/monitor/records` judges each record and answers accepted, duplicate, invalid and refused. Per-address limit before the body, per-installation after it, both keyed with an HMAC; 32 calls at once, then 503. Request and response bodies never reach the request log, whatever `DEBUG_CAPTURE` says.
- `internal/domain/monitor`: the decoder on `encoding/json/v2` (duplicate names refused, lone surrogates to U+FFFD), string cleaning, redaction, clock correction, tokens, and the service. One secret, `MONITOR_KEY`, from which the other keys are derived.
- `docs/spec/vectors/monitor-v1.json`: strings, secret keys, redaction, raw traces and 28 batches, for the Kotlin and Swift cores to pass in slice 3.
- Migration 00046: settings (paused when there is no row) and stops, `app_log_records` partitioned by retention class (7, 30, 90) and day, `app_sessions` and `monitor_record_ids` by day, `app_error_inbox`, `monitor_ingest_daily`. Forced RLS, tenant, purge and app-lock policies, no grant to `pp_admin_api`.
- `migrate partitions`: creates 14 days ahead (and the 8 past days a session can start in), detaches expired partitions concurrently under a 5-second lock timeout, and fails when fewer than 3 future days remain. `make migrate` and `make integration` run it.
- Daily caps by plan (Free 10,000, Starter 100,000, Pro 500,000, Business 2,000,000), with logs held to 80% so errors and sessions keep the rest.
- Nightly backup: the rows of the four end-user tables are left out of the dump and out of the manifest counts (ADR-0036 §20).
- ADR-0036 gains implementation notes; the P14 security note says which A1 tests have run.

Found and fixed outside the slice: since commit 8136bac (2026-12-26), `backup.sh` passed a psql variable to `-c`, which doesn't expand it, so every nightly backup failed after uploading. It recorded no run in `ops.backup_runs` (the backup-age alert would fire) and never pruned old backups. The statement now goes on stdin.

Checks (2026-12-30): full integration suite ok (217.7 s; migrations up/down/up with 00046; new `TestMonitorIngest`; the purge and app-lock coverage tests now skip partitions, whose rows are reached through the parent). `go test ./...` ok; `make lint` ok (gofmt, vet, staticcheck); `make api-lint` ok with the ingest contract added; `make security` ok (govulncheck, osv-scanner, gitleaks). `make backup-drill` ok: the restore matches the manifest and 8,094 artifacts match; a marker row in `monitor_record_ids` is in a plain dump and absent with the new flags. `migrate partitions` run twice on the dev database (the second run changes nothing), then dropping a stale partition from `monitor_record_ids` and from `app_log_records_r7`. `make run-ingest`: ready, an unknown app answers paused with no token, a bad batch is a 400.

Local setup: a dev Postgres volume made before today has no `pp_ingest_api` role. Create it once with the statement in `infra/docker/postgres/init.sql` (as `postgres`) and grant it `CONNECT` on `patchpilot`; a new volume gets it from that file.

Not done or open:
- The running deploy unit doesn't know the new role: redeploying it runs migration 00046, which stops when the role is missing. Slice 2 adds the role to the unit's provisioning first.
- `app_error_inbox` only fills until the worker drains it in A2; the daily cap bounds it.
- Not tested yet: a retry across midnight, a failed insert followed by a stored retry, a deleted app, and partition drops by an automated test.
- Daily counts are written in each batch's transaction; the load test decides whether they move to memory.
- Two batches racing at the cap can go over it by up to 100 records.
- The lawyer's reading named in plan section 6 is still needed before any customer's real users send data.

### P14 app monitoring, phase A1 slice 2: deploy unit and load test (2026-12-30)

Built:
- `ingest-api` in `infra/deploy/compose.yaml`: 1 CPU, 256 MiB, read-only, no capabilities, on the backend and edge networks only (no route out, no object store), with `INGEST_DATABASE_URL` and `MONITOR_KEY` in `local.env` and `production.env.example`.
- The edge serves `ingest.<domain>`: `/v1/monitor/*`, `/openapi.yaml` and `/docs` go to ingest-api, everything else is 404, plain HTTP is dropped without a redirect.
- `migrate` takes several commands in order; the unit's job runs `up partitions`. `make partitions` and `patchpilot-partitions.timer` (daily, 00:20 UTC) from `infra/host/setup.sh`, whose self-check now covers that timer.
- Metrics: `patchpilot_monitor_records_total{result}` and `patchpilot_monitor_partition_days_ahead{table}` (system catalogs only), the `MonitorPartitionsLow` alert, and ingest-api as a scrape target, readiness probe and public probe.
- `make images`, `make image-check` and `make image-scan` cover `ingest-api` (it was missing from `IMAGE_SPECS`, so CI built no image for it).
- `tests/load/monitor.js` and a monitor phase in `tests/load/run.sh` (`LOAD_RUNS=monitor`). `run.sh` now copies the dev database with `pg_dump` instead of as a template, so the dev servers may stay connected.
- Docs: deploy, ingress map, runbook ("Monitoring partitions", role and `MONITOR_KEY` rotation), monitoring, host setup, egress networks, load results; ADR-0036 and the P14 security note gain slice 2 notes.

Load test: one ingest-api with 1 CPU stores about 21,000 records a second, then sheds with 503. Update checks at 400 a second never failed; their p95 went from 1.4 ms alone to 6.4 ms beside 16,000 records a second and to 52 ms at saturation. About 375 bytes per stored log. Daily counts stay in each batch's transaction. Details in `docs/ops/load.md`.

The local unit was upgraded: `pp_ingest_api` created in its Postgres by hand (runbook steps), the Go images rebuilt, migrations 40 to 46 applied, the web containers recreated because they share their APIs' network namespace. The web images were not rebuilt.

Checks (2026-12-30): `make deploy-config` ok; `make deploy-check` on the local unit 79 checks, 0 failed (ingest checks, 16 Prometheus targets, 15 rules); `make partitions` on the unit ok; `promtool check rules` ok; `make host-check` ok; shellcheck on the changed scripts ok. Full integration suite ok (209.2 s, with the new `TestMonitorPartitionGauge`). `go test ./...`, `make lint`, `make api-lint`, `make security` ok. `make images`, `make image-check` (ingest-api non-root, no shell, read-only, no capabilities, ready) and `make image-scan` ok.

Not done or open:
- Caps against disk (founder decision): a Business app at its cap for the 90-day class holds about 67 GB, a Pro app about 17 GB. Options in ADR-0036's slice 2 notes.
- The flood ran on a laptop VM without the edge, TLS or a CDN, with little dev data; run it again on the first real host.
- Production still needs the `ingest.` DNS record, the `pp_ingest_api` password and `MONITOR_KEY` (added to the list in `docs/ops/deploy.md`).
- Still owed from slice 1: a retry across midnight, a failed insert followed by a stored retry, a deleted app, an automated partition-drop test, and the race at the cap.

Next: slice 3, the monitor core in Kotlin and Swift (config, queue, consent, redaction against the vectors, timeline file, session header, send triggers, stop switch) and `patchpilot monitor embed`.

### P14 app monitoring, phase A1 slice 3: Kotlin and Swift monitor cores (2026-12-30)

Built:
- `docs/spec/monitor-v1.md` gains "Device SDK": the embedded file, storage, queue limits and send rules, consent, sessions and errors, and the API names both cores use. Its sentence on backtracking engines is made exact.
- `sdk/kotlin/monitor` (`io.github.sohantalukder:patchpilot-monitor` 0.1.0, Android and JVM, no dependencies): string rules and redaction, record building with the shrink order, the queue and timeline files, consent, the saved config answer and stop states, sessions, the start-up guard, batching and the send rules, the uncaught JVM exception handler chained to the previous one, and Android glue (assets, no-backup directory, activity callbacks).
- `sdk/swift` gains the `PatchPilotMonitor` library with the same engine, and iOS glue (main bundle, Application Support excluded from backup, waiting for first unlock, app lifecycle notifications).
- `patchpilot monitor embed` writes `PatchPilotMonitor.embedded.json`; `checkDeliveryURL` became `checkOrigin`, shared by both embed commands.
- `make sdk-monitor-test`; READMEs for both; `docs/sdk/compatibility.md` gains a monitor section. ADR-0036 and the P14 security note gain slice 3 notes.

Checks (2026-12-30): `make sdk-monitor-test` ok: Go vectors; Kotlin 21 JVM tests, 0 failures, and the Android library (`patchpilot-monitor.aar`); Swift 21 tests (1 skipped, the live test), 0 failures, and an iOS Simulator build with no warnings. Full `swift test` (data 13, store 2, monitor 21) and the root `jvmTest` (data and store 24) ok, so the existing SDKs still pass. Each core against a temporary ingest-api on a scratch copy of the dev database: all records accepted, none invalid, stored rows redacted (`paid by [email] with [card]`). `go test ./...`, `make lint`, `make security` ok; the CLI test checks the exact file the cores require.

Not done or open:
- No device or emulator run; slice 4's demo apps are the first.
- Native crashes (signals, Mach exceptions, ANRs, MetricKit) stay in Release 2. Screenshot, video and tap capture aren't built; their flags are only saved.
- The JSON reader is copied once more (ADR-0029 point 4's debt).
- Queue files are not encrypted by the SDK (app sandbox and OS file protection only).
- Still owed from slices 1 and 2: the midnight and failed-insert retries, a deleted app, an automated partition-drop test, the race at the cap, the flood on a real host, and the caps-versus-disk decision.

Next: slice 4, the React Native and Flutter wrappers over these cores, the demo apps, and the console's Setup screen; a test error from both demo apps appearing in the console is the A1 gate.

### P14 app monitoring, phase A1 slice 4: wrappers, demos and the Setup screen (2026-12-31)

Built:
- `sdk/react-native-monitor` (`@sohantalukder/patchpilot-react-native-monitor` 0.1.0): a TurboModule over the cores with `Monitor.start`, `setConsent`, `log.*`, `addStep`, `addScreen`, `captureError` (with the cause chain), `setUser`, `sendTestError` and `flush`. `sdk/swift/PatchPilotMonitor.podspec` for its iOS side.
- `sdk/flutter/patchpilot_monitor` 0.1.0: the same calls through Pigeon, plus `Monitor.navigatorObserver`, and `NativeRuntime.buildId` as the Dart build ID.
- The Android core's activity counter can't go below zero after a late start (it stopped `onBackground` for wrapper apps). The Swift core gains a `log` overload for attributes built at run time.
- Demos: bare-rn and the Flutter demo start monitoring, ship `PatchPilotMonitor.embedded.json` (git-ignored) and have a Monitoring card with consent, "Send test error" and "Capture an error".
- Migration 00047: `sdk_seen_at` and `test_error_at` on `app_monitoring_settings`, written by ingest-api (config calls at most hourly, accepted test errors); grants for customer-api to read the setup and set the state.
- `customer.v1.Monitoring`: `GetMonitoringSetup` (`monitoring.read`, new, every role but billing) and `SetMonitoring` (`apps.manage`, audited). RPC package 0.18.0, vendored into patchpilot-FE.
- patchpilot-FE: an app's Stability tab (hidden from billing) with the Setup checklist: turn monitoring on, SDK seen, consent granted, test error received. It polls every 5 seconds while a step waits, shows the embed command and start code per framework and platform, and owners and admins turn monitoring on or pause it.
- ADR-0036 and the P14 security note gain slice 4 notes; `docs/sdk/compatibility.md` lists the wrappers.

Gate (2026-12-31), Android emulator API 36 against the local stack: both demo apps turned on through `SetMonitoring`; each SDK's config call marked "SDK seen"; nothing was sent before consent; after consent records answered 202 and the test error reached each app's checklist. The inbox holds verified errors with `sdk.name` `flutter` and `react-native`; the captured JavaScript error kept its two-entry cause chain and the Dart one its trace. The RN demo ran as a release build (port 8081 is taken by the local admin-api, so no Metro).

Checks (2026-12-31): full integration suite ok (210.6 s; migrations up/down/up with 00047; new `TestMonitoringSetup`). `go test ./...`, `make lint`, `make proto-lint`, `make security` ok. `make sdk-monitor-test` ok: Go vectors, Kotlin 21 JVM tests and the Android library, Swift 21 tests (1 skipped) and the iOS Simulator build, RN 7 tests, Flutter 6 tests and `flutter analyze`. bare-rn: `assembleDebug`, `assembleRelease` and a Release iOS Simulator build; Flutter demo: debug APK and iOS Simulator build. patchpilot-FE `pnpm run ci` ok (20 tasks; customer 415 tests).

Not done or open:
- No iOS simulator or phone run of either wrapper. The bare-rn Debug iOS build fails at link time in React's prebuilt flavor (unrelated to monitoring); Release builds.
- Uncaught JavaScript and Dart handlers, frame parsing, the bundle digest (F8) and the symbol-files step are A2 and A3.
- The Setup screen was checked by component tests and the dev server serving the route, not in a signed-in browser. The layout preview plan §7 asks for before a page is built wasn't shown; the founder asked for all of phase 1 in one go, so the page needs that review now.
- `examples/data-demo/setup.sh` doesn't write the monitor files yet; the commands are in each demo's README.
- Still owed from earlier slices: the midnight and failed-insert retries, a deleted app, an automated partition-drop test, the race at the cap, the flood on a real host, and the caps-versus-disk decision.

Next: review of A1, then A2 (errors and issues).

### P14 app monitoring, phase A2: errors and issues (2026-12-31)

Built:
- Grouping version 1 (`internal/domain/monitor/group.go`): three hashes, frame cleaning, message normalization and the join order, with `grouping` vectors produced by a separate implementation from the spec. The spec gains an "Issues" section.
- Migration 00048: `app_issues`, `app_issue_hashes`, `app_issue_hours`, `app_issue_installations` (by day, 90 days) and `app_error_events` (by retention class and day); `monitor_deletions`; installation indexes on logs and sessions; `monitor_issue_created`, a definer function so the worker never reads app names; `purge_organization` skips day partitions. `migrate partitions`, the partition gauge and the backup exclusions cover the new tables.
- Worker, on its own `monitor` queue: drains the inbox every 5 seconds (group, open or join, count, keep at most 20 an hour, record the installation, delete), 100 new issues an app an hour then one overflow issue, `issue.created` for verified new issues, deletion requests every minute, hourly counts pruned after 90 days.
- `POST /v1/monitor/delete` on ingest-api (installation token required). `customer.v1.Monitoring` gains ListIssues, GetIssue, ListIssueEvents, SetIssueState, FindInstallations, GetInstallationRecords and DeleteInstallationRecords; new permissions `monitoring.sensitive` and `issues.manage`; user ID hashes only with `monitoring.sensitive`, audited. RPC package 0.19.0.
- `issue.created` webhook and email type; the email names the number, type and platform, never the message.
- SDKs: uncaught JavaScript (global, fatal written synchronously, promise rejections in release builds) and Dart (FlutterError, PlatformDispatcher, root isolate) handlers with stack frames; `deleteData()` in both cores and wrappers; the Kotlin core drops React Native's rethrow of a reported fatal error and the runtime frames from the test error.
- patchpilot-FE: the Issues list with filters, trend and bulk state changes; the issue page (cause chain, steps, device, state, versions, older and newer events, the audited user ID reveal, share link); Sessions and devices with search, timeline and delete; `issue.created` in webhook and email settings; device text always rendered as isolated plain text.
- Demo apps gain "Throw an uncaught error".

Gate (2026-12-31), Android emulator API 36 against the local stack: Flutter's uncaught and captured errors became issues with frames, steps and device details; React Native's captured error grouped by its cause; a fatal JavaScript error in a release build arrived on the next launch with a crashed session and, after the fix, without a native duplicate; new-issue emails reached Mailpit.

Checks (2026-12-31): full integration suite ok (249.3 s; up/down/up with 00048; new `TestMonitorIssues`, `TestMonitorIssueOverflow`); `go test ./...` ok (with `TestGroupingVectors`, `TestNewIssueEmailCarriesNoMessage`); `make lint`, `make proto-lint`, `make api-lint`, `make security` ok; `make sdk-monitor-test` ok (Kotlin 26 after the duplicate fix, Swift 25 with 1 skipped, React Native 14, Flutter 18, `flutter analyze`); demo builds for Android and the iOS simulator; patchpilot-FE `pnpm run ci` ok (20 tasks; 123 customer test files).

Found and fixed during the phase: the worker's row claims needed an UPDATE right; the organization purge walked 157 empty day partitions, long enough for the asynchronous request log to land mid-purge (partitions are skipped now); the first contract left out the ADR-0018 data wrapper (fixed in the backend).

Not done or open:
- No iOS simulator or phone run of the A2 handlers; iOS `RCTFatalException` de-duplication waits for native crashes (Release 2).
- Issue filters by update, channel, OS and device (plan §7) aren't built; the issue page counts a fixed 14 days.
- Waiting for symbol files (10 minutes) comes with A3; Hermes release errors group by value until then.
- The console screens were checked by component tests and the build, not in a signed-in browser, and no layout preview was shown first (plan §7).
- customer-api and ingest-api processes started at 12:08:50, not by this session, were found on the dev ports and replaced; all three servers are stopped now.
- Still owed from A1: the midnight and failed-insert retries, a deleted app, an automated partition-drop test, the race at the cap, the flood on a real host, the caps-versus-disk decision.

Next: review of A2, then A3 (readable code: Hermes maps by bundle digest, `symbols upload` and `symbols check`, the missing-file state).

### P14 app monitoring, phase A3: readable code (2026-12-31)

Built:
- Source maps by bundle: `POST /v1/apps/{app}/symbols`, `GET …/symbols/{bundleSha256}` and `…/complete` (token scope `symbols:write`, first map per bundle wins, audited); migration 00049 (`symbol_files`, the scope, `held_until` on the inbox).
- `internal/domain/monitor/sourcemap.go`: a VLQ parser with hard limits into a compact lookup, build paths made relative, app source text kept for excerpts; fuzzed.
- A monitoring bucket, `pp-monitor`, with its own credential (`S3_MONITOR_*`), never backed up: SeaweedFS identity and bucket in `make dev`, the unit's worker settings, `production.env.example`. Org and app purges delete its objects.
- Worker: parses uploads into lookups (rejecting with a reason), reads JavaScript bundle frames with the session's bundle's map, holds an error up to 10 minutes for a missing map, then marks it `missing` or `no_digest`.
- `customer.v1.Monitoring`: frames carry source lines (only with `include_sensitive`, audited), events say how they were read, `ListSymbolFiles`, and the Setup checklist knows the newest bundle's map. RPC package 0.20.0.
- CLI: `patchpilot symbols upload` and `symbols check`; `patchpilot bundle` composes the Hermes map and `update create` uploads it; presigned PUTs now send their signed headers; `bundle` accepts a relative `--dir`. `docs/sdk/symbols.md` covers OTA, Gradle and Xcode.
- React Native wrapper: the bundle digest (the OTA engine's launched update through a new `launchedUpdate()` accessor, or the embedded bundle's SHA-256 cached per binary). Both cores keep the session's code in later sessions of the same process.
- patchpilot-FE: source lines under frames, the missing-file notice with the upload command, a Source maps section, a fifth Setup step for React Native apps, and `symbols:write` in the token form.

Gate (2026-12-31), Android emulator against the local stack: the release build's bundle digest matched the APK's; the CLI uploaded the Gradle-composed map and it became ready; a real crash came back as `App.tsx:243:27` with its source lines; a Flutter release build's error came back with named Dart frames and its build ID. The token used was revoked.

Checks (2026-12-31): full integration suite ok (226.6 s; up/down/up with 00049; new `TestMonitorSymbols`); `go test ./...` ok; `FuzzParseSourceMap` 90 s, 6.7 million inputs under 512 MiB, no failure; `make lint`, `make proto-lint`, `make api-lint`, `make security` ok; `make sdk-monitor-test` ok (Kotlin 26, Swift 25 with 1 skipped, React Native 14, Flutter 18, `flutter analyze`); bare-rn Android release and iOS simulator builds; patchpilot-FE `pnpm run ci` ok (20 tasks; 473 customer tests).

Found and fixed: the dev SeaweedFS had no volume slots for a fourth bucket (`-volume.max` 64 to 128); the purge test raced the one-second request log batches, and now waits for them before the organization falls due; React Native maps carried build-machine paths.

Not done or open:
- The server can't check a source map against its bundle; there is no ID inside a map.
- A map uploaded after errors were grouped doesn't rewrite them.
- Obfuscated Dart and native files wait for the symbol helper (B1); no iOS simulator or phone run; the iOS Xcode phase in `docs/sdk/symbols.md` is unbuilt.
- The monitoring bucket needs a lifecycle rule before attachments (A4).
- The console's new parts were checked by component tests and the build, not in a signed-in browser.
- Still owed from A1 and A2: as listed in those entries.

Next: review of A3, then A4 (screenshot; needs the founder's phones, plan §9).

### P14 app monitoring, phase A4: screenshots (2026-12-31)

The founder asked to start phase 4 on 2026-12-31, after A3.

Built:
- Contract: `screenshot` on error records (ID, size, masks) and `POST /v1/monitor/attachments/{id}` in `monitor-v1` and `api/ingest.v1.yaml`, with decoder vectors; `startCapture`, `stopCapture`, `mask`, `unmask` and `nativeScreenshots` in the SDK API.
- Migration 00050: `app_attachments` (slots, the raw upload until the worker takes it, state), its RLS and grants; customer-api may set `capture_screenshot`. Left out of backups (`dump-db.sh`, `counts.sql`).
- ingest-api opens a slot for each kept screenshot of a verified error while the app's option is on; the upload is checked against the installation token, the JPEG signature, the app's state and a 1 GiB per 14 days cap, and fills its slot once. `Keys.Parse` reads a token's organization, app and installation from its MAC.
- Worker, on the monitor queue every 10 seconds: draws each upload again as a new JPEG (header first, at most 1,280 by 1,280, the declared size) into `pp-monitor/attachments/`, or rejects it; deletes purged screenshots, those of errors it didn't keep, those of deleted installations, and expired ones (14 days; slots 7) from the bucket and the table; app and organization purges delete them too.
- A read-only SeaweedFS identity `pp-monitor-read` (`attachments/` only) for customer-api, `MONITOR_READ_S3_*` in the unit; a 15-day TTL on `attachments/` in `make dev`, and the R2 rule named in `production.env.example`.
- `customer.v1.Monitoring`: events carry `screenshot` (state and masks) on sensitive reads; `GetScreenshot` (`monitoring.sensitive`, audited) returns the JPEG inside the answer; `SetScreenshotCapture` and `PurgeScreenshots` (`apps.manage`, audited). RPC package 0.21.0.
- Kotlin core: screenshots with errors, `attachments/` (at most 5), upload after the record is accepted; Android capture with `PixelCopy` and masking from the view tree (text including React Native's `PreparedLayoutTextView`, inputs, images; always secure fields, web views, video; `FLAG_SECURE` windows; `mask`/`unmask`). Swift core: the same, drawing the key window. React Native: `Monitor.startCapture()`/`stopCapture()`. Flutter: `MonitorScreen`, `MonitorMask`, `MonitorUnmask`, capture and masking in Dart, handed to the core as PNG.
- patchpilot-FE: the screenshot under the stack on the issue page with "Show view outline", its waiting, rejected and deleted states, and a Screenshots section on the Stability page (on or off, purge with a second press).
- Demos: a "Screenshots with errors" switch with a visible notice, a PIN field, and (Flutter) a custom-painted card number inside `MonitorMask`.
- Fixed on the way: `TestBinariesDoNotLinkOtherSurfaces` had failed since A2, because customer-api linked `ingeststore` through `domain/monitor`. ingest-api's database service moved to `internal/domain/monitor/intake`; `domain/monitor` keeps the protocol, tokens, grouping and symbols.
- ADR-0036 and the P14 security note gain A4 sections; `docs/sdk/compatibility.md`, both wrapper READMEs, and the phone script `docs/plans/a4-device-test.md`.

Gate (2026-12-31), Android emulator API 36 against the local stack, with screenshots turned on for both demo apps in the dev database: the Flutter debug build and the bare-rn release build each sent a captured error whose screenshot was stored (`ready`, 576 by 1280). In both stored images all text was covered, the PIN was masked as `secure`, and Flutter's painted card number as `custom`; layout and colors stayed visible. The React Native error waited in the inbox for its source map, as A3 does; its screenshot was stored meanwhile.

Checks (2026-12-31), after the `intake` move: full integration suite ok (214.4 s; migrations up/down/up with 00050; new `TestMonitorScreenshots`); `go test ./...` ok, including `TestBinariesDoNotLinkOtherSurfaces` (failing on HEAD before this phase), `TestReencodeScreenshot`, the token `Parse` cases and 9 new decoder vectors; `make lint`, `make api-lint`, `make proto-lint`, `make security` (no vulnerabilities, no leaks) ok; `make sdk-monitor-test` ok (Kotlin 32, Swift 30 with 1 skipped and the iOS Simulator build, React Native 14, Flutter 20, `flutter analyze`); patchpilot-FE `pnpm run ci` ok (20 tasks; 479 customer tests). `make check-generated` fails only because the regenerated code isn't committed yet.

Not done or open:
- No physical phone and no iOS run (simulator or phone); plan §9 needs the founder's phones and the script in `docs/plans/a4-device-test.md`. No capture-cost measurement on a low-end phone and no store submission with capture on.
- Android below 8 sends no screenshots. Per-app unmasking (plan §3.3) and React Native per-view mask and unmask are not built. Android switches are masked as text (over-masking).
- The demos have no web view or video screen (they'd need new dependencies), so those mask kinds were checked by code review and the Flutter test, not on a screen.
- Screenshots were turned on in the database for the gate; the console path is covered by `TestMonitorScreenshots` and component tests, not a signed-in browser. No layout preview was shown first (plan §7).
- The children's-app switch (ADR-0036 point 28) doesn't exist yet, so nothing forces capture off for such apps.
- Still owed from A1 to A3: as listed in those entries.

Next: review of A4 and the phone script, then A5 (video).

### P14 app monitoring, phase A5: frames before an error (2027-01-01)

The founder reviewed A4 and asked to start A5 on 2026-12-31.

Built:
- Contract: a `frames` member on error records (up to 30 frames of the last 30 seconds, each with its time before the error and size) and the frames bundle on the `attachments` call (`application/vnd.patchpilot.frames`, each frame a 4-byte length and a JPEG, at most 2 MiB) in `monitor-v1` and `api/ingest.v1.yaml`, with decoder vectors.
- Migration 00051: `app_attachments.kind` takes `frames`, with `frame_sizes`; raw bundles up to 2 MiB; customer-api may set `capture_video`.
- ingest-api opens a frames slot for a verified error while the app's video option is on; a slot takes only an upload of its own kind. The worker splits each bundle, checks it against the record, redraws every frame and stores the bundle; frames share the screenshot's cap, retention, purge and deletion.
- `customer.v1.Monitoring`: events carry `frames` on sensitive reads; `GetFrames` (`monitoring.sensitive`, audited) and `SetVideoCapture` (`apps.manage`, audited); `capture_video` on the setup. RPC package 0.22.0.
- Kotlin and Swift cores: an in-memory ring ticking once a second (480 pixels, quality 50) while frames are allowed and the app is in the foreground, identical frames skipped, sent with the next error as a bundle; `framesAllowed()` and `captureException(…, frames)` for wrappers. Flutter: the ring in Dart, passed through Pigeon, with overlapping ticks skipped. React Native needs nothing new beyond `startCapture()`.
- patchpilot-FE: "The 30 seconds before" under the screenshot on the issue page (newest frame first, older and newer, a thumbnail strip with seconds before the error) and a frames switch in the Screenshots and frames section.
- ADR-0036 and the P14 security note gain A5 sections; `docs/sdk/compatibility.md`, both wrapper READMEs and the phone script cover frames.

Found and fixed during the gate: the Flutter ring kept two frames 30 ms apart, because a debug build's capture takes over a second and timer ticks piled up behind it; a tick now waits for the one before.

Gate (2027-01-01), Android emulator API 36 against the local stack, frames turned on for both demo apps in the dev database: the Flutter debug build sent 8 frames and the React Native release build 11 with a captured error, both stored `ready`; frames opened from the bucket were masked like the screenshots (text, the PIN and Flutter's painted card number covered). An ANR during the first try came from the emulator starving under the integration suite (99.8% CPU pressure, before capture was on); none recurred with capture running.

Checks (2027-01-01): full integration suite ok (227.0 s; migrations up/down/up with 00051; new `TestMonitorFrames`, and `TestMonitorScreenshots` still passes); `go test ./...` ok (with `TestReencodeFrames` and 8 new decoder vectors); `make lint`, `make api-lint`, `make proto-lint`, `make security` (no vulnerabilities, no leaks) ok; `make sdk-monitor-test` ok three times in a row (Kotlin 36, Swift 33 with 1 skipped and the iOS Simulator build, React Native 14, Flutter 23, `flutter analyze`), after one test that assumed an upload order was made order-free; patchpilot-FE `pnpm run ci` ok (20 tasks; 483 customer tests).

Not done or open:
- No physical phone and no iOS run; the phone script in `docs/plans/a4-device-test.md` now has a frames row. No frame-time or battery measurement on a low-end phone, and no threshold was ever set for one (plan §9 asked for it in A0).
- Frames have no view outline. Frames were turned on in the database for the gate; the console path is covered by `TestMonitorFrames` and component tests, not a signed-in browser; no layout preview was shown first (plan §7).
- Still owed from A1 to A4: as listed in those entries.

Next: review of A5 and of Release 1 as a whole, the phone script, then Release 2 (B1, Android crashes).

### P14 app monitoring, phase B1: Android crashes (2027-01-01)

The founder asked to start the next phase after A5 was committed on 2027-01-01. B1 is Release 2's first phase: readable Java and Kotlin crashes, ANRs, and native crashes on Android 12 and later.

Built:
- Contract: "Exit records" in `monitor-v1` (the three exit reasons, the `report` member, report uploads as `application/vnd.patchpilot.anr` and `application/vnd.patchpilot.tombstone`, what the server keeps) and "Java and Kotlin, native code, obfuscated Dart" under "Symbol files", with seven decoder vectors. `api/ingest.v1.yaml` takes both report types.
- Migration 00052: `app_attachments` takes kinds `anr` and `tombstone` with no image size; `symbol_files.bundle_sha256` becomes `debug_id`, whose form depends on the kind (`js_source_map`, `r8_mapping`, `native_lines`), with first-write-wins per kind and debug ID.
- ingest-api opens a report slot for a verified exit record and accepts its upload whatever the capture options say, outside the attachment cap. The worker holds the error until its report arrives (checking every 15 seconds, at most 10 minutes), parses an ANR trace or a protobuf tombstone into threads, frames and images, deletes the report as it groups the error, then retraces JVM frames with the R8 mapping of the session's app build and reads native frames, and obfuscated Dart traces, with line tables by build ID.
- Symbol files over REST: `debugId` and a `kind` query beside the old `bundleSha256` (still accepted and returned for source maps). CLI: `patchpilot symbols upload --r8 <mapping.txt> --app-build <versionCode>` and `--native <file>…`, which converts an unstripped `.so` or a Flutter `.symbols` file to a line table on the customer's machine with Go's `debug/elf` and `debug/dwarf` (`internal/nativelines`). No separate helper binary.
- Kotlin core: `ProcessExit` and `MonitorEnvironment.exits`/`processSummary`; the session ID is written as the process state summary at every session start; at the next start exits of the saved session become `osAnr`/`osCrash` errors with their steps and a `crashed` or `abnormal` session status; a Java crash the handler saw is left out; reports wait in `attachments/` like screenshots. The Android glue reads `getHistoricalProcessExitReasons` on Android 11 and later. The Flutter plugin and the React Native module get this with no change.
- `customer.v1.Monitoring`: `IssueEvent.threads` (`ErrorThread`) and `SymbolFileInfo.kind`/`debug_id`. RPC package 0.23.0.
- patchpilot-FE: a Threads panel under the cause chain (each thread folded, the failing one marked, frames as in the cause chain), native frames shown as `module address`, and the symbol list with a Kind column and each file's debug ID.
- Demos: "Freeze for 20 seconds (ANR)" and "Native crash (SIGSEGV)" in both demo apps, through a small platform hook in each (`MainActivity` in Flutter, a legacy `DemoExits` module in React Native).
- ADR-0036 B1 notes (amending point 19: R8 keyed by app build, the CLI converts native files itself), the P14 security note (two new threat rows, "B1: what has run"), `docs/sdk/compatibility.md`, `docs/sdk/symbols.md`, both wrapper READMEs and the phone script.

Found and fixed during the gate: the worker held an error for its whole 10 minutes when the report arrived a moment after the record; it now looks again every 15 seconds.

Gate (2027-01-01), Android emulator API 36 against the local stack, Flutter debug build: a `SIGSEGV` produced a 391 KB tombstone that arrived, was parsed (40 threads, 13 images, 50 frames on the crashing thread) and deleted; a 20-second main-thread freeze killed as a background ANR came back with `MainActivity.kt:16` on the main thread, 26 threads and the session `abnormal`. The emulator showed no ANR dialog for a foreground freeze, so the ANR was produced by sending the frozen app to the background and timing out a broadcast to it. The React Native release build froze its main thread from the new module; its exits weren't recorded on this run.

Checks (2027-01-01): full integration suite ok (238.6 s; migrations up/down/up through 00052; new `TestMonitorExits`); `go test ./...` ok (report parsers, R8 retrace, line tables on a real ELF, CLI uploads, seven new vectors); 30 seconds of Go fuzzing each on the ANR/tombstone parser, the R8 parser and the line-table decoder found nothing; `make lint`, `make api-lint`, `make proto-lint`, `make security` (no vulnerabilities, no leaks) ok; `make sdk-monitor-test` ok (Kotlin 39, Swift and the iOS Simulator build, React Native 14, Flutter 23, `flutter analyze`); patchpilot-FE `pnpm run ci` ok (20 tasks).

Not done or open:
- No physical phone; the phone script has B1 rows. No foreground ANR answered through the dialog; no React Native exit record seen end to end.
- R8 and native symbolication proven by tests and integration, not on a real minified app build. R8 outlines and `rewriteFrame`, inlined native frames and C++ demangling aren't handled; obfuscated Dart type names stay obfuscated.
- A retraced JVM frame counts as the app's unless its class is under a known library package, because the server doesn't know the app's package.
- The threads panel and symbol list were checked by component tests, not in a signed-in browser, and no layout preview was shown first (plan §7).
- Still owed from A1 to A5: as listed in those entries.

Next: review of B1, then B2 (iOS crashes).

### Founder request: Sentry parity review (2027-01-01)

The founder gave read access to a Sentry organization and asked for everything Sentry does that Stability lacks, with each issue page checked too. Read-only look at one Flutter app's issues, events, releases, replays, logs, spans, alerts and dashboards, all ten issue pages included; nothing from it was copied. The comparison and the phases are in `docs/plans/sentry-parity.md`: S1 issue triage, S2 release health (B3), S3 logs (C1), S4 alerts (C2, C3), S5 mobile vitals, S6 more context and message issues, S7 code links, S8 queries and dashboards, with B2 unchanged. Continuous replay, in-app feedback and AI explanations stay "not planned" until the founder decides again.

### Sentry parity S1, slice 1: priority and sub-states (2027-01-01)

Built:
- Migration 00053: `app_issues.priority` (high, medium, low; existing test-error and overflow issues low) and `issue_substatus()`, which works out new (first seen in 7 days), regressed (in 7 days), escalating (at least 10 events in the current and previous hour and three times the 7-day two-hour average) and ongoing from the stored dates and hourly counts.
- The worker opens an issue at high priority, low for the test error and the overflow issue. Sentry gives handled errors high priority too.
- `customer.v1.Monitoring`: `Issue.priority` and `Issue.substatus`, `IssueFilter.priority` and `.substatus`, and `SetIssuePriority` (`issues.manage`, audited as `issue.priority_<priority>`). RPC package 0.24.0.
- patchpilot-FE: a priority badge and a New, Escalating or Regressed badge on each open issue (the old Regressed badge now follows the sub-state, so it shows for 7 days), Priority and Lately filters, and a Priority control on the issue page for roles that manage issues.

Checks (2027-01-01): new `TestIssueTriage` (default priorities, viewer refused, unknown value and missing issue, audit, both filters, all four sub-states, a busy week that keeps 12 events an hour from escalating) and `TestMonitorIssues` ok; `go test ./...` and `make lint` ok; patchpilot-FE `pnpm run ci` ok (20 tasks).

Not done: the badges and filters were checked by component tests only, not in a signed-in browser, and no layout preview was shown first. Sub-states are worked out when read, so a list filtered by sub-state reads hourly counts per issue; fine at today's sizes, unmeasured at large ones.

Next: S1 slice 2, assignee, comments and the activity list.

### Founder request: put every Sentry feature in the plan and build it (2027-01-01)

"Add every thing in our md file then using this to complete app monitoring tool." `docs/plans/sentry-parity.md` now holds the full catalog (issues, event data, releases, performance, replay, logs, feedback, alerts, explore, AI, integrations and settings), what PatchPilot has for each, and fourteen phases (S1 to S13 and B2). Continuous replay, in-app feedback and AI root cause are back in as S10 to S12; replay's storage and price and the AI provider need the founder's decision before their slices start. Phases are built in order, each stopping at its gate.

### Sentry parity S1, slice 2: assignee, comments and activity (2027-01-01)

Built:
- Migration 00054: `app_issues.assignee_id`, a member of the organization (foreign key to `memberships`, cleared when the membership ends), and `app_issue_activity` (comments and every state, priority and assignee change, with the actor), tenant row security like the other issue tables.
- `customer.v1.Monitoring`: `SetIssueAssignee` (`issues.manage`, audited as `issue.assign`), `ListIssueActivity`, `AddIssueComment` (anyone who reads monitoring; 1 to 4,000 characters) and `DeleteIssueComment` (the author only); `Issue.assignee_id`/`assignee_name` and the `assignee` filter (`me`, `none` or a member). State and priority changes now write activity; a state change records only the issues that changed.
- patchpilot-FE: an Assignee picker beside Priority on the issue page, "Assigned to …" on the list and an Assigned filter, and an Activity section (first seen, every change in words, comments as plain text, the last regression, a comment box, Delete on one's own comments). RPC package 0.24.0 now holds slices 1 and 2.

Checks (2027-01-01): `TestIssueTriage` extended (a viewer can't assign; someone outside the organization can't be assigned; assigned-to-me and unassigned filters; a duplicated and a no-op state change record one entry; names on activity; comment trimming, empty and missing-issue refusals; deleting someone else's comment refused; another organization gets not found; leaving clears the assignee) ok with `TestMonitorIssues`; `go build`, `go vet` ok; patchpilot-FE `pnpm run ci` ok (20 tasks), with the activity component tests.

Not done: no browser check of the issue page; no layout preview shown first.

### Sentry parity S1, slice 3: resolve in the next release, ignore until a condition (2027-01-01)

Built:
- Migration 00055: `resolved_version`, `ignore_until`, `ignore_events_left` and `ignore_until_escalating` on `app_issues`, and `app_version_key()`, which orders app versions number by number ("4.10.0" after "4.9.2"; text such as "(hotfix)" is ignored).
- The worker's per-event update: a resolved issue regresses only on a version newer than its `resolved_version` when one is set; an ignored issue comes back when its time has passed, on its last counted event, or when it is escalating. The sub-state now puts escalating before regressed, so an issue that regressed and then spikes reads escalating (00053 changed before release).
- `SetIssueState` takes `next_release`, `ignore_hours` (up to 90 days), `ignore_events` (up to a million) and `ignore_until_escalating`, refused with the wrong state; `Issue` returns the conditions.
- patchpilot-FE: a "With a condition" menu beside Resolve, Ignore and Reopen (resolve in the next release; ignore for an hour, a day, a week, 10 or 100 more events, or until it escalates), and the issue page says why a resolved or ignored issue will come back.

Checks (2027-01-01): `TestIssueTriage` extended with each condition through real events from ingest to the worker (same version with a suffix stays resolved, a newer version regresses; ignored for 2 events comes back on the second; an expired hour; not escalating stays ignored, escalating comes back; a condition on the wrong state refused); `TestMonitorIssues`, `TestMonitorExits`, `TestMonitorSymbols` ok; patchpilot-FE `pnpm run ci` ok (20 tasks).

Not done: "until N more installations" (Sentry's "users") isn't offered, because per-issue installation counts are kept by day, not as a running total.

### Sentry parity S1, slice 4: search, sort and bulk assignment (2027-01-01)

Built: `IssueFilter.search` (type, message and culprit, case-insensitive with wildcards taken literally, or an issue number with or without "#") and `IssueFilter.sort` (last seen, first seen, most events or installations in the period, priority); last seen keeps keyset paging, the other sorts page by offset in the existing token format. `SetIssueAssignee` takes 1 to 100 `numbers` and returns how many changed, recording activity only for those. patchpilot-FE: a search box and a Sort select on the Issues list, and "Assign to…" in the bar for selected issues.

Checks (2027-01-01): `TestIssueTriage` extended (search by text, by "#number", "100%_" matching nothing; most events in pages of two walking all five once; priority order; unknown sort and bad token refused; bulk assignment of three numbers, one missing, changing two) and `TestMonitorIssues` ok; patchpilot-FE `pnpm run ci` ok (20 tasks).

### Sentry parity S1, slice 5: where it happens, the events list, searchable steps (2027-01-01)

Built: `ListIssueTags` (the top five values of app version, build, OS version, device, channel, platform and each custom tag over an issue's kept events in the period, with counts and totals). patchpilot-FE: a "Where it happens" section with each value's share, an Events table loaded on request (time, version and build, device, OS, installation, verified), and a type filter and text search on the steps when there are more than five. Older and newer event were already there.

Checks (2027-01-01): `TestIssueTriage` extended (versions, device and a custom tag counted over real kept events; another organization gets not found); patchpilot-FE `pnpm run ci` ok (20 tasks) with tests for markup in tag names and values, shares, the empty state and the lazy events table.

### Sentry parity S1, slice 6: merging issues (2027-01-01)

Built: migration 00056 with `merge_issues()`, a security-definer function confined to the caller's tenant (it refuses any other organization, and every table it touches has forced row security), which moves the source issues' grouping hashes, kept events, hourly counts, daily installations and activity to the target, adds their counts and dates, records a `merge` activity entry and deletes the sources; `app_issue_merges` keeps their numbers, and `GetIssue` answers an old number with the issue it joined. The overflow issue can't take part. `MergeIssues` RPC (`issues.manage`, audited as `issue.merge`). patchpilot-FE: Merge in the selection bar (into the selected issue with the most events, after a confirmation), the merge in the activity, and an old number opens the merged issue.

Checks (2027-01-01): `TestIssueTriage` extended (merging into itself and from another organization refused; three numbers, one missing, merge two; the sum of events and the earliest first seen; the old number answers with the target; a new event of a merged issue's type joins the target through its moved hash; the activity names both numbers; one audit event); migrations up/down/up with 00056; patchpilot-FE `pnpm run ci` ok (20 tasks).

Not done: unmerge. Sentry splits an issue back by grouping hash; here a merge is final.

### Sentry parity S1, slice 7a: bookmarks and saved searches (2027-01-01)

Built: migration 00057 (`app_issue_bookmarks`, `app_saved_searches`, both one member's own and deleted when they leave). `Issue.bookmarked` and the `bookmarked_only` filter for the caller; `SetIssueBookmark`; `ListSavedSearches`, `SaveSearch` (a name and any Issues filter with its period, checked like a list request, "me" kept as "me"; at most 20 per member and app) and `DeleteSavedSearch` (the owner only). patchpilot-FE: Bookmark on the issue page, "My bookmarks" on the list, and saved searches (apply, save under a name, delete).

Checks (2027-01-01): `TestIssueTriage` extended (a bookmark is one member's; bookmarking no issue refused; removing it; saving trims the name and keeps "me"; an unknown sort refused; the 21st refused; another member sees none and can't delete one); patchpilot-FE `pnpm run ci` ok (20 tasks).

### Sentry parity S1, slice 7b: grouping rules (2027-01-01)

Built: `monitor.ParseRules`/`ApplyRules`, a line syntax of PatchPilot's own: `type:` and `message:` globs with `-> fingerprint` (1 to 8 parts, `{{default}}` allowed) give matching errors a fingerprint unless the app sent one; `module:`, `function:` and `file:` globs with `+app` or `-app` mark frames as the app's code or not, later rules winning. At most 100 rules and 8 KiB. Migration 00058 keeps the text on `app_monitoring_settings.grouping_rules`; the worker applies it to each new error before grouping (a text that no longer parses is skipped and logged). `GetGroupingRules` (anyone who reads monitoring) and `SetGroupingRules` (owners and admins, audited, refused with the line number). patchpilot-FE: a Grouping rules section on the Stability page.

Checks (2027-01-01): `TestRules` and `TestParseRulesRefuses` (globs, later frame rules winning, an app fingerprint kept, case, every refusal with its line); `TestIssueTriage` extended (a developer refused, a bad line named, two timeout types sharing one issue after a rule); patchpilot-FE `pnpm run ci` ok (20 tasks).

### Sentry parity S1, slice 7c: similar issues; S1 gate (2027-01-01)

Built: `ListSimilarIssues` (up to ten issues with the same type and the same culprit or message, saying which), and a Similar issues section on the issue page with "Merge into this issue" for roles that manage issues. ADR-0041 records S1's decisions; the P14 security note has an S1 section.

Not built: the public link to one event, left for the founder (see the security note). Without it, S1's issue triage list in `docs/plans/sentry-parity.md` is done.

S1 gate checks (2027-01-01): full integration suite ok (224.0 s; migrations up/down/up through 00058; the app-table check found `app_issue_merges` without its app lock policy, added to 00056); `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` (no vulnerabilities, no leaks) ok; patchpilot-FE `pnpm run ci` ok (20 tasks). Not run: a signed-in browser pass over the new Issues list and issue page, and no layout preview was shown first (plan §7). Next: the founder's review of S1 and B1, the public-link decision, then S2 (release health).

### Founder request: Sentry-style screens (2027-01-01)

Asked: the issue page and Issues list "exact same like Sentry" (breadcrumbs, stack trace, logs, trace preview, tags, contexts, packages, SDK, event grouping, list fields), and Explore, Dashboards and Monitors too. `docs/plans/sentry-ui-parity.md` maps every part of those screens to what PatchPilot has and what must be collected, in phases U1 to U8. Proposed for the founder's yes: Sentry's layout and controls, PatchPilot's own brand.

Also done the same day, at the founder's request: every native `<select>` in the customer console, the admin console and the public contact form replaced with the house select (a new `MenuSelect` in `@patchpilot/ui` for toolbars, `SelectField` for forms, which now takes empty values, a form name and an error state); the Issues toolbar rebuilt as one row (search taking the free width, a state switch, a Filters panel with chips for what is set, a Saved panel, period and sort). patchpilot-FE `pnpm run ci` ok (20 tasks). Not checked in a signed-in browser by me; the founder's screenshots drove the changes.

### Sentry-style screens U1: the issue page (2027-01-01)

Founder decisions the same day: "their layouts, our brand" (monitoring follows Sentry's layout, OTA Shorebird's, both in PatchPilot's brand), and the OTA side counts as complete. The U1 and U3 layout preview was shown first (a design canvas); the founder said to build U1.

Built: the worker keeps how each event was grouped (`grouping` on the stored record: the hash that matched, and each hash with the lines it came from; a device sending one is refused). Migration 00059 (`app_issue_views`): opening an issue page records the member, and `GetIssue` returns who has seen it, the last 24 hours' counts by hour, and each version's first event time. `ListIssueEvents` takes an order: latest, oldest, or recommended (the event of the last 7 days with a screenshot, threads, then the most steps). RPC package 0.25.0. patchpilot-FE: the issue page rebuilt in Sentry's order with PatchPilot's look: header with type, culprit, message, badges, first and last seen with versions and three counts; Resolve, Ignore, priority and assignee in one bar; events chart for 24 hours or 14 days with release markers (`DailyColumns` takes `labelOf` and `markers`); Recommended, Latest and Oldest; a sticky jump bar; Highlights, Stack trace (most relevant, full stack, raw, oldest first, copy), Threads, Breadcrumbs (a timeline with an icon per type, time before the error, search, type filter, last ten until asked), Screenshot and frames, Tags, Contexts cards, SDK, Event grouping, All events; a sidebar with releases, seen by, where it happens, activity and similar issues. `EventFacts` removed, its tests moved to the new sections.

Checks (2027-01-01): `TestIssuePageData` (grouping on each event, latest, oldest and recommended, an unknown order refused, 24 hourly counts, seen by in order with names, first-seen per version, a forged grouping refused); grouping vectors still pass and each hash equals the digest of its lines; full integration suite ok (239.5 s, migrations up/down/up through 00059); `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; patchpilot-FE `pnpm run ci` ok (20 tasks). Signed-in browser check in Chromium, dark theme, at 1440 and 390 px on the dev stack's StateError and ANR issues: no sideways scroll; fixed what it showed (sidebar tag cards cut off, context values breaking mid-word, breadcrumb gaps in thousands of seconds, the breadcrumb message squeezed on phones).

Not built in U1: Highlights are fixed, not picked per app; subscriptions, participants and the merged-issues list; level on issues; environment filter on the event bar; packages, culture and accessibility contexts and SDK integrations (U2); Logs (U4) and the trace preview (U5). Events kept before this change show no Event grouping section. Next: the founder's review of U1, then U2 (SDK data).

### Sentry-style screens U2, slice 1: contexts, step levels and integrations on the server (2027-01-01)

ADR-0042 records U2's decisions: known context groups only, accessibility only when the app turns it on, packages from the CLI rather than devices. monitor-v1 gains `contexts` on errors (`app`, `os`, `culture`, `accessibility`, `runtime`, each with listed members; anything else is dropped and the record stays valid), device members (`osBuild`, `kernelVersion`, `thermalState`, `screenDensity`, `processorCount`, `memoryTotalBytes`, `simulator`), a `level` on every step, `from` on screen steps, `orientation` and `device` steps, `sdk.integrations` on the batch (copied onto errors as `sdkIntegrations`, refused on a record), and the "Build packages" section for slice 2. Vectors: five new batches, and an optional `out` that checks the cleaned device, contexts, steps and integrations. Console (RPC 0.26.0): cards for each context group sent, a level column on breadcrumbs with icons for the new step types, integrations in the SDK section, numbers shown in full.

Checks (2027-01-01): `go test ./internal/domain/monitor/` with the new vectors; `TestEventContexts` (unknown group and member dropped, device numbers in full, from → to, step level, invalid integration dropped) with the other monitor integration tests; `make proto-lint`; patchpilot-FE `pnpm run ci` ok (20 tasks).

Next: slice 2, build packages from the CLI; then each SDK collects the new members.

### Sentry-style screens U2, slice 2: build packages (2027-01-01)

Built: migration 00060 (`app_build_packages`, one list per app, platform, version and build). `PUT /v1/apps/{appId}/packages` (symbols:write, at most 1 MiB and 2,000 packages, names and versions checked, duplicates removed, a new upload replaces the list, audited as `monitoring.packages`) and the `GetBuildPackages` RPC. CLI: `patchpilot monitor packages --platform --app-version --app-build --lockfile …` reads pubspec.lock, package-lock.json (v2 and v3), yarn.lock (v1 and Berry) and Podfile.lock. RPC package 0.27.0. Console: a Packages section with search on the issue page, and the command to run when a build has no list. Guide: `docs/sdk/symbols.md`, "Packages of a build".

Checks (2027-01-01): `TestReadLockfile` and `TestReadLockfileRefuses`; `TestBuildPackages` (a token without the scope 403, another organization 404, duplicates removed, an empty list, a direction override, 2,001 packages and a body over 1 MiB refused, another build and a non-member not found, a second upload replacing the first) with `TestEveryAppTableFollowsItsApp`; `make api-lint`, `make proto-lint`; patchpilot-FE `pnpm run ci` ok (20 tasks).

Next: slice 3, the Kotlin core collects the new members.

### Sentry-style screens U2, slice 3: the SDKs collect; U2 gate (2027-01-01)

Built: the Kotlin core takes device members of any kind, context and state providers read outside its lock when an error is captured, the batch's integrations (its own, the platform's and the wrapper's, at most 32), `from` on screen steps, `level` on log steps, and orientation and device steps; options `accessibilityContext` (off by default; the core drops accessibility unless it is on) and the wrapper's `integrations` and `runtime`. Android: device (OS build, kernel, locale, time zone, screen size and density, processors, total memory, emulator), contexts (app name, package, start time and memory, theme, locale, time zone, calendar, 24-hour clock, accessibility, ART), state (free memory and storage, battery, charging, orientation, network only with ACCESS_NETWORK_STATE), steps for orientation, battery low, power and thermal warnings. The Swift core mirrors it with a public `MonitorValue`; iOS reads device details, contexts (UIKit traits and accessibility on the main thread only), state and orientation and thermal steps. Flutter passes `accessibilityContext`, its integrations and a runtime context (Flutter version when the tool provides it, Dart's version, the build mode) through Pigeon; React Native passes the same through its TurboModule (React Native version, Hermes or JSC and its version). Docs: each SDK README, `docs/sdk/compatibility.md`; ADR-0042 corrected: an older server refuses a step with `level` or `from`, so U2 SDKs need a U2 server.

Checks (2027-01-01): `make sdk-monitor-test` ok (Go vectors; Kotlin 40 tests; Swift 34, 1 skipped as before; iOS simulator build; React Native 15; Flutter 24 and analyze clean); the bare-rn demo's Android build with the new spec through codegen. Emulator: the Flutter demo (accessibilityContext on) sent a test error whose stored event has every new group, device member, state member and 12 integrations, and the issue page shows them (signed-in Chromium, 1440 and 390 px, no sideways scroll). Found on the way: the local ingest service still ran pre-U2 code and refused those errors, which is what led to the ADR correction. Not run: the React Native iOS build, and an iPhone or iOS simulator run of the new iOS readers.

U2 gate checks (2027-01-01): full integration suite ok (220.3 s, migrations up/down/up through 00060); `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; new `FuzzDecodeBatch` (seeded with every vector batch; never panics, kept contexts hold only known groups and members) 30 s, about 2.25 million inputs, clean; patchpilot-FE `pnpm run ci` ok (20 tasks). Next: the founder's review of U2, then U3 (the Issues list: page filters, view tabs, the query language), whose layout was previewed with U1.

### Sentry-style screens U3: the Issues list (2027-01-01)

The founder reviewed U2 and asked for U3 the same day. The layout follows the U3 preview shown with U1.

Built: ADR-0043. `IssueFilter.query` takes the Issues query: `is:`, `assigned:`, `priority:`, `level:` (fatal when unhandled, error when handled), `platform:`, `type:`, `message:`, `culprit:`, and on the period's kept events `release:`, `build:`, `channel:`, `device:`, `os:` and any custom tag; `!` negates, quotes keep spaces, free words match type, message, culprit or number, `#12` is issue 12. At most 500 characters and 20 terms; a bad term is refused with a message naming it. S1's filter fields become the same terms, so old saved searches still work. `ListIssues` now reads the terms as two JSON parameters in one fixed query (`jsonb_to_recordset`) instead of one parameter per field. Migration 00061: `app_issues.reviewed_at` and a `reviewed` activity kind. `MarkIssuesReviewed` (issues.manage, audited as `issue.reviewed`); `Issue.for_review`; `SuggestIssueSearch` (up to ten values of an event key, or the custom tag keys, from the newest 5,000 kept events of the period). Every listed issue now carries its last 24 hours; `addCounts` fills daily and hourly counts for the list and the issue page, and `IssueHourly` is gone. RPC package 0.28.0.

patchpilot-FE: the Issues list rebuilt in Sentry's layout with PatchPilot's look. Page filters for channel (from the app's kept events) and period; view tabs (Prioritized, For review, Regressed, Escalating, Ignored, Resolved, then the member's saved views, with Save view and delete); one search box holding the query as removable chips, with suggestions for keys and values (values from `SuggestIssueSearch` for event keys and tags), Enter to add typed text and Backspace to edit the last chip; the API's reason shown under the box when it refuses a query. Columns: issue (level mark, type, culprit, message, number, Unhandled, lately, For review, state, last and first seen, versions), last 24 hours or the period as a graph, events, installations, priority, assignee with initials. Mark reviewed joins the bulk actions. The list's query, sort, period, channel, graph and verified switch live in the page URL. The Filters and Saved popovers (`saved-searches.tsx`) are replaced.

Checks (2027-01-01): `TestParseIssueQuery`, `TestParseIssueQueryRefuses` and `TestFilterQueryKeepsOlderFields` (keys, aliases, negation, quotes and escapes, LIKE escaping, number terms, every refusal, S1 fields as terms, the JSON sent); `TestIssueQuery` (level, custom tags and their negation, device, channel, release, OS and build on events, text and number, for review before and after a mark, the activity entry, assigned by me, email, ID and `is:assigned`, a viewer's own `assigned:me`, four bad queries refused, a viewer and another organization refused on Mark reviewed, suggestions for device, tag keys and a tag's values, an issue key refused for suggestions, another organization's suggestions not found, a saved search keeping its query, a bad saved query refused, hourly on the list); `TestIssuePageData` and `TestIssueTriage` still pass. patchpilot-FE `pnpm run ci` ok (20 tasks; new tests for the query helpers, the search box, the views and the list's URL). Signed-in browser check in Chromium, dark theme, at 1440 and 390 px on the dev stack: no sideways page scroll; key and value suggestions from real events; picking `device:sdk_gphone64_arm64` filtered the list and updated the URL. Fixed from it: long messages now clamp to one line, and the Priority column says "High" rather than "High priority".

Not built in U3: counts on the view tabs, `key:[a,b]` lists, time ranges and numeric comparisons in the query, channel-scoped counts (`app_issue_hours` has no channel).

U3 gate checks (2027-01-01): full integration suite ok (227.3 s, migrations up/down/up through 00061); `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; patchpilot-FE `pnpm run ci` ok (20 tasks). Next: the founder's review of U3, then U4 (Logs on the issue), which needs S3, the Logs product, first.

### Sentry-style screens U4: Logs, and Logs on the issue page (2027-01-01)

The founder reviewed U3 and asked for U4 the same day. U4 needed S3 (Logs) first; both are built here. ADR-0044.

Built: `ListLogs` (the app's log lines in 1 to 90 days, default 1, newest first, keyset paging, 1 to 200 a page) taking a Logs query with the Issues query's syntax and limits: `severity` (or `level`), `logger`, `release`, `build`, `channel`, `device`, `os`, `platform`, `screen`, `session` (a UUID), `installation` (a 16-character short ID), any other key as an attribute, free words over the message. `ListEventLogs`: a kept error's session lines from 15 minutes before it to a minute after, at most 200. Both need `monitoring.read`. The Issues and Logs parsers share the tokenizer and `queryTerm`. No migration: `app_log_records` and its indexes already hold everything. RPC package 0.29.0.

patchpilot-FE: a Logs screen in Stability (the nav now reads Issues, Logs, Sessions and devices): search with key suggestions, today or the last 7, 14 or 30 days, a Live switch that asks again every five seconds on the first page, 50 lines a page; each line opens to its attributes, session (which narrows the list to it), installation (a link to Sessions and devices), release, channel, screen, device, SDK and token state. Query and period live in the URL. The issue page gains a Logs section after Breadcrumbs (and in the jump bar) with a link to all of the session's lines. The search box is now `QuerySearchBox`, shared by Issues and Logs with its keys as a prop; Logs asks the API for no value suggestions.

Checks (2027-01-01): `TestParseLogQuery` and `TestParseLogQueryRefuses`; `TestLogs` (every column key, an attribute and its negation, a number attribute as text, text and quoted text, session and installation, paging, three bad queries and 91 days refused, another organization not found; on the issue page the session's lines inside the window only, another issue's number giving none, a bad event ID and another organization not found); patchpilot-FE tests for the rows, the Logs screen (search, period, session narrowing, paging, Live with fake timers, a refused query, empty and failed loads, the URL) and the issue section. Signed-in browser check in Chromium, dark theme, at 1440 and 390 px, after sending four log lines and an error in one session to the local ingest: no sideways page scroll on the Logs screen or the issue page; fixed what it showed (a closed line's logger and message on separate lines, the session ID centred on phones).

Not built in U4: value suggestions for logs, a volume chart by severity, full-text indexes (ADR-0044 says when to revisit).

U4 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; patchpilot-FE `pnpm run ci` ok (20 tasks). Full integration suite: one failure, `TestRPCsAreRateLimitedPerIdentity` ("call over the limit: err = nil"), which U4 doesn't touch; it passed twice when run alone with `TestLogs`. The limiter is fixed-window, so a window boundary inside the test's loop is the likely cause; not changed here. Next: the founder's review of U4, then U5 (trace preview), which needs S5 tracing in the SDKs first.

### Sentry-style screens U5, slice 1: span records and intake (2027-01-01)

The founder reviewed U4 and asked for the U5 preview and then U5. Preview: two frames added to the Stability preview canvas, "Trace preview on the issue page (U5)" (a waterfall of the event's trace with the error marked, a link to the full trace, and the empty state when tracing is off) and "Trace page (U5)" (the trace's facts, the waterfall, and a side panel for the chosen span with its data, errors and logs). U5 builds S5's tracing first, so ADR-0045 records the contract (accepted after the founder's review of the preview and slice 1): a `span` record kind, fixed ops and statuses, known `data` members only, one trace per screen, `trace` on logs and errors, per-trace sampling in the SDK at an app's rate (default 0, tracing off), spans using at most 40% of the daily cap.

Built: monitor-v1 "Span" (and `trace` on Log and Error, `capture.traces` in the config answer); decoder `Span` with its checks, unknown data members dropped, the description cleaned and redacted; two vector batches (a valid trace whose `out` checks the cleaned description, data and error trace; twelve invalid spans and trace references). Migration 00062: `app_spans` partitioned by retention class and day with forced row security, tenant, purge and app-live policies, a trace index and an installation index; `trace_id` and `span_id` on `app_log_records` and `app_error_events`; `app_monitoring_settings.trace_sample_rate` (0 to 1, default 0); `span` allowed in `monitor_ingest_daily`. Intake stores spans and log trace IDs, counts spans against the daily cap with a 40% share, and sends `capture.traces`; the worker copies an error's trace into its kept event; installation deletion removes spans; `migrate partitions` and the partition metrics know the three span tables. `api/ingest.v1.yaml` gains `capture.traces`.

Checks (2027-01-01): `go test ./internal/domain/monitor/` with the new vectors; `TestSpanIntake` (rate 0 by default and 0.25 once set, two spans stored and an unknown op invalid, the HTTP span's data cleaned to its known members, the log's and the error's trace stored, spans counted, the span share refusing a span while a log still fits, spans deleted with the installation).

Slice 1 checks (2027-01-01): `FuzzDecodeBatch` 20 s over the new vectors, clean; `make lint`, `make api-lint`, `make proto-lint`, `make security` ok. The first full run found `TestPartitionGaugeCoversDayTables` failing (the span tables listed in a different order in the metrics list; fixed) and `TestMonitorExits` counting 3 held errors instead of 2; that test passed three times alone and in the second full run. Second run: `go test ./...` ok, full integration suite ok (213.2 s, migrations up/down/up through 00062).

Next in U5: slice 2, the SDKs (a trace per screen in the Kotlin and Swift cores, taps as `ui.action`, HTTP spans from an OkHttp interceptor, a URLSession wrapper, a Flutter `http` client and a React Native `fetch` wrapper, `trace` on logs and errors, sampling at `capture.traces`); slice 3, `GetTrace`, the trace sample rate setting and the console's trace preview and trace page.

### Sentry-style screens U5, slice 2: traces in the SDKs (2027-01-01)

The founder reviewed the preview and slice 1 and asked to go on.

Built: a `Tracer` in the Kotlin and Swift cores (one trace per screen from `addScreen`, ended by the next screen or the background and started again on return to the foreground; taps as `ui.action` spans; HTTP calls as `http.client` spans under the tap when they start within a second of it, else under the screen; the root and a tap lasting until the last call started within a second of them ends; sampling per trace at the saved answer's `capture.traces`; `trace` on logs and errors, also for unsampled traces). New calls in both cores and every wrapper: `addTap(target)` (a `tap` step only with the taps option, and the label in the span only then) and `recordHttp(...)` (query and fragment removed in the core). Swift adds `PatchPilotMonitor.data(for:session:)`; React Native adds `Monitor.fetch`, `Monitor.recordHttp` and `urlParts` (host without user or port, path without query or fragment); Flutter adds `Monitor.addTap` and `Monitor.recordHttp` through Pigeon (regenerated, formatted to the committed style). The Kotlin core keeps no dependencies and the Flutter plugin no `http` dependency, so their READMEs show an OkHttp interceptor and a `package:http` client calling `recordHttp`. ADR-0045 decisions 4 and 10 now say this, and that `custom` spans aren't in the SDK API yet; monitor-v1 "Device SDK" gains the two calls and a "Traces" section; `docs/sdk/compatibility.md` says U5 SDKs need a U5 server.

Checks (2027-01-01): Kotlin 44 JVM tests (new `TraceTest`: a screen with a tap and calls, the window, parents, durations, statuses, unknown methods, an unsampled trace, nothing outside a trace) and the Android library build; Swift 38 tests, 1 skipped as before (`TraceTests` mirrors them, plus URLError failures), and the iOS Simulator build; React Native 17 (URL parts, taps, recorded calls, the fetch wrapper's status, abort and missing fetch); Flutter 25 and `flutter analyze` clean. With the core published to Maven Local, the Flutter demo's debug APK and the bare-rn demo's Android debug build (codegen for the new TurboModule methods) both build. Not run: the wrappers' iOS native code in an app build, and any device or emulator run with tracing on.

Next in U5: slice 3, `GetTrace` and the event's trace IDs on the API, the trace sample rate setting, and the console's trace preview and trace page.

### Sentry-style screens U5, slice 3: trace API and console; U5 gate (2027-01-01)

The founder reviewed slice 2 and asked to commit and go on.

Built: migration 00063 (partial indexes on `trace_id` for kept errors and log lines). `GetTrace` (a trace's spans in tree-ready order, at most 1,000 with a truncated flag, its kept errors with issue numbers, at most 100, and its log lines, at most 200; an unknown trace is empty; `monitoring.read`); `SetTraceSampleRate` (0 to 1, apps.manage, audited as `monitoring.trace_rate`); `trace_sample_rate` on `GetMonitoringSetup`; `trace_id` and `span_id` on `IssueEvent` (read from the stored record) and `LogRecord`. RPC package 0.30.0.

patchpilot-FE: a shared `TraceWaterfall` (spans in tree order with depth, one time axis with ticks, a bar per span coloured by op, failed spans red with their status in words, a dashed line per error, selectable rows on the trace page); a Trace preview section on the issue page after Logs (and "Trace" in the jump bar) with the trace's length, span and error counts and "View full trace", and the empty states for an event without a trace and an unsampled trace; a Trace page (`stability/traces/[traceId]`) with the trace's facts, the waterfall, and for the chosen span (the failed one first) its details and data, the errors in it linked to their issues and its log lines; a Tracing section on the Stability page to set the rate (Off, 1, 10, 25, 50 or 100%) for owners and admins, read-only for others. `LogRows` gains a compact layout for narrow panels.

Checks (2027-01-01): `TestTraces` (a viewer, another organization and out-of-range rates refused, the rate in the setup, the audit, the config answer, two spans with parent, data, release, device and installation, the error with its span and issue number, the log with its span, an unknown trace empty, a bad ID refused, another organization not found, the trace IDs on the issue's event and on the log line); patchpilot-FE tests for the waterfall (tree order, orphans, length, durations, status, error line, selection), the issue section (link, counts, no trace, unsampled), the trace page (facts, the failed span first, errors linked, logs, picking the root, empty and failed loads) and the setting. Signed-in browser check in Chromium, dark theme, at 1440 and 390 px after sending one trace (a screen, a tap, three HTTP calls, a log and an error) to the local ingest: no sideways scroll on the issue page or the trace page; fixed what it showed (a failed span's status badge cutting its description to "PO…", a log line squeezed to one letter in the span panel). On the way, the local customer-api turned out to be an old process that a restart by name had missed; restarts now go by the port's PID.

Not built in U5: `custom` spans in the SDK API, app start spans (mobile vitals, S5), trace headers to the app's servers, and a device or emulator run with tracing on.

U5 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (231.3 s, migrations up/down/up through 00063); patchpilot-FE `pnpm run ci` ok (20 tasks). SDK checks as in slice 2. Next: the founder's review of U5, then U6 (Explore), which needs a layout preview first.

### Sentry-style screens U6: Explore (2027-01-01)

The founder reviewed U5 and asked for all of U6. Layout preview first: the "Explore (U6)" frame on the Stability preview canvas (dataset tabs, Visualize, Group by, Period, a filter box, a chart of the top groups over time, a table with shares, Saved queries and Save query). ADR-0046.

Built: migration 00064 (`app_explore_queries`: a member's saved queries, forced row security with tenant, purge and app-live policies). `RunExplore` over four datasets (errors from kept events, logs, spans, sessions up to 8 days) with fixed measures (count, installations; spans avg, p50, p95, max of the duration; sessions crash-free percent), one group-by field from a fixed list or a tag (errors) or attribute (logs), filters in the Issues query's syntax with each dataset's keys (logs take the Logs query), hourly buckets for periods up to 2 days and daily otherwise, the top 50 groups and the top 5 as series, a 5-second statement timeout that answers with how to narrow the query. Four fixed queries in `db/queries/explore.sql`, one per dataset. `ListExploreQueries`, `SaveExploreQuery` (20 per app, checked as a run would be), `DeleteExploreQuery`. RPC package 0.31.0.

patchpilot-FE: an Explore screen in Stability (the nav now reads Issues, Logs, Explore, Sessions and devices): dataset tabs, Visualize, Group by with a custom tag or attribute key, Period within what the dataset keeps, the shared search box with each dataset's keys (value suggestions for errors), a line chart of the top 5 groups (empty buckets 0 for counts, gaps for durations and rates), and a table of the top 50 with value, rows and share; the note that kept errors are thinned by sampling and caps; Saved queries (open, delete) and Save query; the whole query in the URL. `LineChart` gains `labelOf` for hourly axes.

Checks (2027-01-01): `TestCheckExplore` and `TestCheckExploreRefuses` (every dataset's terms, tags and attributes, refusals for dataset, measure, period, group, key, value, free text on sessions, term count); `TestExplore` (errors by type, installations, fatal by tag, by level with device and release filters; logs by severity and by attribute; slowest and average HTTP spans, spans by status; crash-free and by status for sessions; hourly and daily intervals with series; five bad specs; another organization; saved queries private to their member, a bad one refused, deletion only by its owner); patchpilot-FE tests for the fields (formatting, buckets, periods), the results (chart readout, gaps, zero fill, shares, the thinned-errors note) and the page (default run, measure, group, custom tag, period, dataset switch, URL, a refused query, saved queries). Signed-in browser check in Chromium, dark theme, at 1440 and 390 px on the dev app's spans (p95 by description), errors (by type over 14 days) and sessions (crash-free by release): no sideways page scroll. Seen and left: on phones the shared line chart's date labels crowd at 14 days (the same chart as Insights).

Not built in U6: more than one group-by field, arithmetic between measures, value suggestions for logs, spans and sessions, and dashboard widgets from saved queries (U7).

U6 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (239.5 s, migrations up/down/up through 00064); patchpilot-FE `pnpm run ci` ok (20 tasks). Next: the founder's review of U6, then U7 (Dashboards), which needs a layout preview first.

### Sentry-style screens U7: Dashboards (2027-01-01)

The founder reviewed U6 and asked for U7. Layout preview first: the "Dashboard (U7)" frame on the Stability preview canvas (number tiles, a line, bars and tables in a four-column grid, page filters, Duplicate, Edit and Add widget). ADR-0047.

Built: migration 00065 (`app_dashboards`: name, default period, widgets as one checked JSON array, a version for concurrent edits, who saved it last; forced row security with tenant, purge and app-live policies). `ListDashboards`, `GetDashboard`, `CreateDashboard` (from the Mobile session health, Errors overview or App performance template, or from given widgets for a blank dashboard or a duplicate; 50 per app), `UpdateDashboard` (refused as a conflict when the version read is stale), `DeleteDashboard`; editing needs `issues.manage` and is audited. Each widget (number, line, bar or table; quarter, half or full width; up to 24) is checked as an Explore query with the dashboard's period capped to what its dataset keeps. RPC package 0.32.0.

patchpilot-FE: a Dashboards screen in Stability (the nav now reads Issues, Logs, Explore, Dashboards, Sessions and devices, and wraps on phones) listing the app's dashboards with New dashboard (a template or a blank one); a dashboard page with period, release, channel and platform filters in the URL that every widget's query takes, widgets in a four-column grid that each run their own Explore query (a failed one fails alone), and for roles that manage issues Edit (rename, default period, add a widget with its own title, kind, width and Explore query, move, resize, remove), Save (with the stale-version message and a reload), Duplicate and Delete. Explore gains Add to dashboard. `BarList` gains `format`; `exploreSeries` is shared by Explore and line widgets.

Checks (2027-01-01): `TestDashboardTemplatesAreValid` (every template passes the same checks as a save), `TestCheckDashboard` (a good dashboard, no widgets, and refusals for name, period, count, repeated ID, kind, width, a bad widget query, a missing title and an unknown dataset; a sessions widget on a 90-day dashboard allowed); `TestDashboards` (three templates, a viewer, an unknown template, a bad widget and another organization refused on create; everyone lists and reads; another organization and an unknown ID not found; a save bumping the version, a stale save aborted, a viewer's save refused; a duplicate; deletion by a developer, refused to a viewer; the audit trail); patchpilot-FE tests for the widget (spec with filters, number, bars, table, empty, failed), the list (template create and navigation, viewers without New dashboard), the page (filters into every widget and the URL, the full edit flow and the saved body, the conflict message, duplicate, delete, viewers without Edit) and Add to dashboard. Signed-in browser check in Chromium, dark theme, at 1440 and 390 px after making the Errors overview and Mobile session health dashboards from the UI: fixed a 2 px sideways scroll on phones (the five-link Stability nav now wraps) and the width menus crowding quarter-width widgets in edit mode. The duplicate dashboards the screenshot runs made in the dev app were removed.

Not built in U7: dragging widgets on a free grid, filters saved with a dashboard, and a mobile vitals template (S5).

U7 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (241.7 s, migrations up/down/up through 00065); patchpilot-FE `pnpm run ci` ok (20 tasks). Next: the founder's review of U7, then U8 (Monitors: alert rules, channels, history, guardrail), which needs a layout preview first.

### Sentry-style screens U8: Monitors (2027-01-01)

U7 committed and pushed; the founder asked for U8. Layout preview first: the "Monitors list", "Create monitor" and "Monitor and history" (U8) frames on the Stability preview canvas. Built with the defaults the preview proposed (Slack by incoming webhook, a pause-only guardrail, monitors kept but not checked while monitoring is off). ADR-0048.

Built: migration 00066 (`app_monitors` with a version for concurrent edits, `app_monitor_firings` kept 90 days, `app_monitor_issue_sends` for per-issue quiet periods, `slack_channels` with the URL sealed, `slack_deliveries`; `monitor_fire()` queues one `monitor.fired` event for a monitor's own email, webhook and Slack targets; `monitor_pause()` is the release guardrail). Explore's run queries move to `db/queries/explore_run.sql`, shared by customer-api and the worker. `ListMonitors`, `GetMonitor`, `CreateMonitor`, `UpdateMonitor` (stale version aborted, kind fixed), `DeleteMonitor`, `ListMonitorFirings` (paged, one monitor or all), `GetMonitorTargets`; `ListSlackChannels`, `CreateSlackChannel`, `DeleteSlackChannel` on the Webhooks service. Issue monitors fire per issue on new, regressed, escalating, seen N times in T hours (from `app_issue_hours`, not sampled events) or N installations in T days, filtered by priority, platform and unhandled. Number monitors read a sessions, spans or logs measure over 5 minutes to 24 hours with critical, warning and resolve levels and a minimum sample. The worker's `monitor_alerts` job runs every minute on the monitoring queue, after the inbox; `slack_dispatch` posts to Slack with the email retry schedule. RPC package 0.33.0.

patchpilot-FE: a Monitors screen in Stability (the nav gains Monitors) with Rules (status in words, condition, who hears, last fired, Create monitor for roles that manage issues) and History tabs; a four-step editor (what to watch, when to fire, who to tell, name and quiet period) with the measure's last 2 days charted against the levels; a monitor page with its status, chart, history, details, Mute, Edit and Delete. Settings > Webhooks gains Slack channels.

Checks (2027-01-01): `TestMetricLevel` (levels, the minimum sample, easing from critical to warning, resolve levels, no rows); `TestAlertEmailsDescribeEachKindOfEvent` gains an issue firing and a critical firing with a paused update, and `TestSlackTextEscapesAndLinks`; `TestMonitors` (a developer creates, a viewer and another organization are refused, ten bad rules and targets refused; Slack channels refused to a developer and to other hosts, the URL sealed; a save bumping the version, a stale save aborted, a kind change refused; an issue monitor emailing once for a new issue and holding it in its quiet period; a crash-free monitor waiting for its minimum sample, going critical, pausing the production deployment with an audited system pause, posting to Slack, then resolving; history, paging and the list for a viewer; tenancy, deletion with its history, and 5 audited changes and 3 denials); `TestEveryAppTableFollowsItsApp` caught a missing app-live policy on `app_monitor_issue_sends`, now added. patchpilot-FE tests for the rules (conditions, statuses, targets, firings, the draft round trip and its problems), the list and history, the editor (create with targets, the local and API refusals, editing at the version read) and the monitor page (details, mute, viewers), and Slack channels. Signed-in browser check in Chromium at 1440 and 390 px after creating an issue monitor from the editor and a number monitor through the API, no sideways scroll on any screen: fixed the filter hint inheriting the monospace font and the issue monitor's Active badge reading as a warning.

Not built in U8: a Slack app with sign-in, number monitors over errors, a test send for Slack channels, and alert rules on deployments' own events (the existing webhooks and email alerts cover them).

U8 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (238.1 s, migrations up/down/up through 00066); patchpilot-FE `pnpm run ci` ok (20 tasks). U8 is the last phase of `docs/plans/sentry-ui-parity.md`. Next: the founder's review of U8.

### Sentry parity S2: Release health (2027-01-01)

U8 committed and pushed; the founder asked for S2. Layout preview first: the "Releases (S2)" and "Release health (S2)" frames on the Stability preview canvas. The founder chose the three recommendations: 90 days of daily counters, exact crash-free installations (one row per installation a day), and errored sessions marked by ingest. ADR-0049.

Built: migration 00067 (`errored` on `app_sessions`; `app_release_dirty_days`; `app_release_days` by day, version, platform, channel and OTA update with sessions, errored, abnormal, crashed and a session length histogram; `app_release_installations`; forced row security with tenant, purge and app-live policies). Ingest marks the sessions of accepted errors errored and queues the days a batch's sessions started on, in the batch's transaction. The worker's `release_health` job (every minute) claims dirty days and recounts each from the session rows (verified installations, no debug builds; the last 8 days only), drops counters past 90 days, and installation deletion queues that installation's days for a recount. `ListReleaseHealth` (releases with sessions in a 1 to 90 day period, by platform and channel, with adoption over the last 24 hours and the adopted, low adoption or replaced stage) and `GetReleaseHealth` (days, OTA updates, new issues, estimated median and p90 session length). RPC package 0.34.0.

patchpilot-FE: a Releases tab in Stability (after Issues) listing releases with stage, adoption, crash-free sessions (marked "below median" in words under the app's median) and installations, sessions, new issues and first seen, with period, platform, channel and sort in the URL; a release page with crash-free sessions and installations against a release to compare with, adoption, session length, a daily crash-free chart with the compared release dashed, how sessions ended, the split by OTA update and its new issues.

Checks (2027-01-01): `TestDurationPercentile`, `TestReleaseStages`, `TestCheckHealthFilter`; `TestReleaseHealth` (ingest marking the errored session and the day; the recount; two releases with their sessions, errored, crashed, crash-free installations, adoption, stages and new issues; platform, channel and period filters; another organization not found; the release page's days, store build split, new issues and session length; a later batch ending a counted session as crashed, counted once; deleting an installation recounting its day without it). patchpilot-FE tests for the rules (stages, rates, median, lengths, URL state, sorting), the list (stages, rates, the median note, the platform filter into the request and URL) and the release page (comparison, lengths, how sessions ended, OTA split, new issues, not found). Signed-in browser check in Chromium at 1440 and 390 px on the dev app's one verified session (31 December), no sideways scroll: aligned the Channel filter's label with the selects and gave Low adoption an outlined badge instead of one that read as a warning.

Not built in S2: a link to the store release (needs `store.read`), release stages from store rollout data, and charts of sessions or installations per release over time.

S2 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (238.9 s, migrations up/down/up through 00067); patchpilot-FE `pnpm run ci` ok (20 tasks). Next: the founder's review of S2, then S5 (mobile vitals), which needs a layout preview first.

### Sentry parity S5: Mobile vitals and performance issues (2027-01-01)

The founder asked for the whole remaining S series in one run, to review at the end: each phase's preview frames are published as it starts and built straight after; S10 replay uses masked frames (decided); S12 is skipped for now; phases that need a physical phone are built and simulator-tested with a device script. ADR-0050; preview: "Performance (S5)" on the Stability preview canvas.

Built, server: frame counts (`frames.total`, `frames.slow`, `frames.frozen`) on `ui.load` spans, kept only as a consistent set; at intake, frozen frames on a screen, a cold start of 5 s or more and 5 or more identical HTTP calls under one parent become handled errors with mechanism `performance` (which an SDK can't send) and a fingerprint naming the finding, so they group, count, alert and show like any issue, at medium priority and outside the record count; `GetVitals` (app starts overall and by release, screens with loads and frames, HTTP calls by host with failures, 1 to 30 days, release and platform, Explore's 5-second limit). Protocol: monitor-v1 "Span" documents the members, the starts and the findings; two vectors for frame counts. RPC package 0.35.0.

Built, SDKs: the Kotlin and Swift cores' tracers count frames per screen and send `app.start.cold` and `app.start.warm` spans as children of the first screen's `ui.load` (a start waits for a screen; over a minute is dropped); public `recordFrames` and `recordAppStart`; a `nativeFrames` option. Android: cold start from the process start to the first activity's first draw, warm start when an activity is created with none left, frames from `FrameMetrics` (Android 7+). iOS: cold start from the kernel's process start time to the first `CADisplayLink` frame, prewarmed launches skipped, frames from `CADisplayLink`. Flutter: Dart frame timings reported through a new pigeon `recordFrames`, native counting off. React Native uses the platform counts. Device script: `docs/plans/s5-device-test.md`.

patchpilot-FE: a Performance tab in Stability (after Releases) with app starts by release, screens with load times and slow and frozen frame rates, and HTTP calls with timing and failures; period, platform and release in the URL; an empty state that says where tracing is turned on.

Checks (2027-01-01): `TestFindPerformance`, the two frame-count vectors, `TestVitals` (frame counts kept, three performance issues at medium priority outside the count, a repeat joining its issue, starts by release, screens, calls, filters, tenancy); Kotlin `framesAndAppStartsGoOnTheScreenLoad`, Swift `testFramesAndAppStartsGoOnTheScreenLoad`, Flutter `countFrames`; patchpilot-FE tests for the rules and the page. `make sdk-monitor-test`: Kotlin 45 tests, Swift 39 (1 skipped), the Android and iOS simulator builds, React Native 17, Flutter 26 and analyze, all passing. Signed-in browser check at 1440 and 390 px on the dev app's U5 traces, no sideways scroll.

Not built in S5: time to full display, main-thread I/O and image decoding issues (need a profiler, S13), frame delay totals. Not run: the device script.

S5 gate checks (2027-01-01): `go test ./...`, `make lint`, `make api-lint`, `make proto-lint`, `make security` ok; full integration suite ok (280.9 s, migrations up/down/up through 00067); `make sdk-monitor-test` ok; patchpilot-FE `pnpm run ci` ok (20 tasks). Next: S6.

### Sentry parity S6, slice a: messages, extra data, view hierarchy, country, device class, connectivity, scrubbing rules (2027-01-01)

ADR-0051; preview: "More context (S6)" on the Stability preview canvas. U2 already added locale, time zone, accessibility, theme and app memory contexts; this slice adds the rest of S6 except app attachments and the Dart obfuscation map (slice b).

Built, server: errors take `level` (five values), `extra` (20 flat keys, strings cleaned and redacted), `viewHierarchy` (a fixed-shape tree, 1,000 views and 30 levels, read only with `monitoring.sensitive`) and mechanism `message`; `country` and `device.class` are the server's. Message issues open at low priority for debug and info, medium for warning. Ingest looks up the batch's country (`GEOIP_COUNTRY_FILE`, as delivery-api does) and keeps it with errors when the app records country. Migration 00068: `scrub_rules` per app; `GetScrubRules` and `SetScrubRules` (owners and admins, audited); ingest applies text and key rules to errors, logs and spans. Explore's errors gain `country` and the five levels; the issue tag breakdown gains device class, country and level; the issue event gains level, extra, view hierarchy and country. Protocol: monitor-v1 documents the members, the shrink order (view hierarchy first) and device class; the U2 vector's device now has its class. RPC package 0.36.0.

Built, SDKs: `captureMessage(message, level)` and `setExtra(key, value)` in the Kotlin and Swift cores and the Flutter and React Native wrappers (pigeon regenerated); the native view tree with the screenshot option (Android density-independent points and resource names, iOS points and accessibility identifiers, never text); `network` steps when the connection changes (Android `registerDefaultNetworkCallback`, iOS `NWPathMonitor`).

patchpilot-FE: the issue page's Highlights and tags gain level, country and device class; Additional data and View hierarchy sections (collapsible tree, hidden views marked) with jump-bar entries; Scrubbing rules on the Stability page beside Grouping rules.

Checks (2027-01-01): `TestDeviceClass`, `TestErrorExtrasAndViews`, `TestScrubRules`; `TestMoreContext` (scrubbing rules: who may set them, a refused line, applied to a message, tags and extra; message issues at low and medium priority; an unknown level invalid; country SE with the lookup and none with the app's setting off; device class; the view hierarchy only with a sensitive read; tag breakdown and Explore by level in SE); Kotlin `messagesCarryTheirLevelAndExtraData`, Swift `testMessagesCarryTheirLevelAndExtraData`, React Native "messages and extra data are checked, then passed through"; patchpilot-FE tests for the extra sections and the scrubbing rules editor.

Not built in slice a: app attachments and the Dart obfuscation map (slice b), a Flutter widget tree.

### Sentry parity S6, slice b: app attachments and the Dart obfuscation map (2027-01-01)

ADR-0051 §3 and §9. This slice finishes S6.

Built, server: migration 00069 adds attachment kind `file` with a name and a content type, and symbol kind `dart_obfuscation`. An error may list up to 3 `attachments`; each gets a slot on the existing upload route, as `application/vnd.patchpilot.file`, without a capture option and within the app's attachment cap. The worker stores a file only when it matches its type (`CleanFile`: UTF-8 text, JSON that parses, PNG or JPEG drawn again, at most 4,096 pixels a side) and otherwise marks it rejected. `IssueEvent.files` lists each file's state on sensitive reads, and `GetAttachedFile` returns one (needs `monitoring.sensitive`, audited). `patchpilot symbols upload --native … --dart-obfuscation-map map.json` uploads Flutter's map for the build ID of each symbols file. The worker renames an obfuscated Dart exception's type and frame names before grouping. RPC package 0.37.0; the customer REST contract gains the `dart_obfuscation` kind, the ingest contract gains the file upload type, and monitor-v1 documents both.

Built, SDKs: `addAttachment(name, bytes, contentType)` in the Kotlin and Swift cores (files go with the next error only, are kept with the other attachments and are cleared by data deletion and refused consent), and in the Flutter wrapper (pigeon regenerated) and the React Native one (bytes as base64).

patchpilot-FE: an Attachments section on the issue page (name, type, size, state, download for ready files) with a jump-bar entry, and the "Dart obfuscation map" kind in the symbol file list.

Checks (2027-01-01): `TestCleanFile` and `TestDartMap`; the CLI native upload test with a map (uploads for the build ID, a bad map refused before any request, the flag refused without `--native`); `TestAttachedFiles` (slots without a capture option, a zip and four files invalid, a text file and JSON ready, broken JSON rejected, no slot gives 404, files only on sensitive reads, a viewer refused, a rejected file not found, reads audited); `TestMonitorExits` now ships a map and a broken one and checks the obfuscated Dart error is renamed; Kotlin `appFilesGoWithTheNextErrorOnly`, Swift `testAppFilesGoWithTheNextErrorOnly`, the Flutter and React Native pass-through tests; patchpilot-FE tests for the Attachments section and the symbol kind label.

Not built: an inline preview of attached files (download only), a Flutter widget tree, and iOS Flutter deobfuscation (B2 brings iOS Dart traces).

Browser check of S6 (2027-01-01): dev database migrated to 00069 and customer-api, worker and ingest restarted on this code. One error with level, extra data, a view tree and a text file was sent to the dev Flutter app through local ingest (issue #8, installation `browser-check-s6`). Signed in as the dev owner at 1440 and 390 px, the issue page (Highlights with level, country and device class; Additional data; View hierarchy; Attachments after "Show user IDs, source and screen") and the Stability page's Scrubbing rules showed no horizontal overflow, and long keys, values and file names wrapped.

### Sentry parity S7: code links, release commits, suspect commits, ownership rules, tracker links (2027-01-01)

ADR-0052; preview: "Code links (S7)" on the Stability preview canvas. Everything here works without a third-party credential. OAuth integrations (commit sync, PR comments, status sync, creating issues by API) need registered apps and stored tokens, which need the founder's approval, so they aren't built.

Built, server: migration 00070 adds code mappings, ownership rules (with each member's ID resolved at save), auto-assign and tracker targets to the app's monitoring settings, plus `app_release_commits`, `app_issue_links`, a `link` activity kind, a nullable activity actor for assignments by rules, and `issue_auto_assign`. `GetCodeSettings` is readable by anyone who reads monitoring. `SetCodeSettings` is for owners and admins, audited, with every line checked and ownership emails that must be members. `PUT /v1/apps/{appId}/commits` needs `symbols:write`, and `patchpilot monitor commits` reads git since the previous tag and never sends emails. `GetReleaseCommits` returns one build's commits, or the newest upload for a version. `GetIssueCode` returns suspect commits ranked by the highest stack frame whose file a commit changed (through code mappings, or by path suffix, with Dart `package:` files read as `lib/`), the suggested owner and the issue's links. `AddIssueLink` and `RemoveIssueLink` are for members who triage, audited and recorded in the activity. The worker assigns a new issue to its owner when the app turns auto-assign on. RPC package 0.38.0.

patchpilot-FE: Code links on the Stability page (three rule texts and auto-assign). On the issue page, "Open in repository" on mapped in-app frames (GitHub, GitLab and Bitbucket URL forms), and a Code section with suspect commits, the owner with "Assign to", prefilled "Create GitHub/GitLab/Jira issue" links, and linked issues with add and remove. Commits on the release page, and activity lines for rule assignments and link changes.

Checks (2027-01-01): `TestParseCodeMappings`, `TestOwnership`, `TestParseTrackers` and `TestSuspectCommits`; CLI `TestMonitorCommitsReadsGitSinceTheLastTag` (a real git repository, a tag, no email sent) and `TestParseGitLog`; `TestCodeLinks` (who may set code settings, a bad mapping, a non-member owner and a Linear tracker refused; commits uploaded and a short SHA refused; a version's newest upload; a new issue assigned to its owner with an empty actor; suspects and owner; links refused for viewers and http, a duplicate refused, added, removed, two activity entries, four audited changes); patchpilot-FE tests for the link helpers, the settings editor, the Code section, release commits and the activity lines.

Not built: OAuth integrations, teams as owners, blame-based suspects, Linear prefilled links.

### Sentry parity S8: custom metrics (2027-01-01)

ADR-0053; preview: "Custom metrics (S8)" on the Stability preview canvas. Explore (U6) and dashboards (U7) already covered the rest of S8.

Built, server: a `metric` record kind (counter, distribution or gauge, a value, an optional unit and up to 10 tags), checked at decode and with scrubbing rules applied to its tags. Migration 00071 adds `app_metrics`, partitioned like spans, with the `metric` ingest kind. Metrics are refused, like spans, once the day's records reach 40% of the cap, and are deleted with an installation's data. `dropped.rateLimited` is accepted. Explore gains a `metrics` dataset (name, type, unit, release, build, channel, device, OS, platform and tags; count, installations, sum, avg, min, max, p50, p95 and last), dashboards and number monitors can use it, and `ListMetricNames` lists the last 30 days' metrics. RPC package 0.39.0; monitor-v1 documents the record and the SDK calls.

Built, SDKs: `increment`, `distribution` and `gauge` in the Kotlin and Swift cores (checked before sending, at most 120 a minute, the rest counted as `rateLimited` when the next minute starts), the Flutter wrapper (pigeon regenerated) and the React Native one.

Fixed on the way: a trailing `*` in a scrubbing rule matched nothing (S6a), so `secret-*` left the rest of the word. It now takes the rest of the word, and a `*` inside a pattern is unchanged. ADR-0051 and the console's help say so.

patchpilot-FE: a Metrics dataset in Explore with a picker of the app's metric names; custom metric values are shown in the app's own units (not as durations) in Explore, dashboards and monitors; number monitors can watch metrics.

Checks (2027-01-01): `TestMetricRecords` (valid records, tag redaction, seven invalid forms, scrubbed tags) and a trailing-wildcard case in `TestScrubRules`; `TestCustomMetrics` (8 accepted and 2 invalid, a scrubbed tag not kept, p95 by release with a tag filter, a counter's sum, a gauge's last value, count by name, a sessions measure refused, metric names with type and unit, a number monitor on a metric); Kotlin `metricsAreCheckedAndCappedPerMinute`, Swift `testMetricsAreCheckedAndCappedPerMinute`, and the Flutter and React Native pass-through tests; patchpilot-FE tests for the metric name picker, unit-aware formatting and the dataset list.

Browser check of S7 and S8 (2027-01-01): dev database migrated to 00071 and services restarted on this code. Seeded on the dev Flutter app: 65 metrics through local ingest, one build's commits (4.2.0, 412) inserted directly, and code settings saved through `SetCodeSettings` as the dev owner. At 1440 and 390 px, with no horizontal overflow: Code links on the Stability page; the issue page's Code section (a suspect commit through the code mapping, the owner from the rule with "Assign to", GitHub and Jira create links, the link form) and one "Open in repository" frame link; the release page's Commits; Explore's Metrics with the metric picker, p95 by `tag:plan`. Fixed from the screenshots: Explore's subtitle now names metrics, and the rule editors turn off font ligatures, which drew `=>` as an arrow.

### B2: iOS crashes, hangs and dSYMs (2027-01-01) — awaiting device test

ADR-0054; preview: "Symbol files (B2)" on the Stability preview canvas; device test: `docs/plans/b2-device-test.md`.

Built, SDK: on iOS 14 and later the Swift core subscribes to MetricKit (`MetricKitExits`). `MetricKitReports` turns each crash diagnostic into an unhandled `osCrash` error and each hang into an `osHang` `AppHang`: the attributed thread's frames as a `native` exception, other threads, and images with UUID, name and base, with `inApp` for the app's own binaries. The core keeps its last 10 sessions, puts each report under the one it came from, ends a crashed session as `crashed`, and skips a crash a wrapper already recorded as fatal. The `metricKit` integration is listed.

Built, server and CLI: `patchpilot symbols upload --dsym` reads `.dSYM` bundles or Mach-O files, thin or universal (`nativelines.FromMachO`: LC_UUID, DWARF or the symbol table, addresses relative to `__TEXT`), and uploads `native_lines` for iOS. The API now takes `native_lines` for iOS, and the worker applies line tables to native frames of iOS errors. monitor-v1 documents iOS crashes and hangs and the iOS line tables.

patchpilot-FE: every app now lists its symbol files. React Native keeps "Source maps", and other apps get "Symbol files" with an empty state that shows the R8, native and dSYM commands. Before, native Android and iOS apps couldn't see their uploads.

Checks (2027-01-01): `TestFromMachOKeysByUUIDWithOffsetsFromText` (a real darwin/arm64 Mach-O: UUID, offsets, lookup); CLI `TestSymbolsUploadDSYMConvertsEachArchitecture`; `TestIOSCrashSymbols` (an iOS line table uploaded and ready, an iOS `osCrash` record with an image accepted, its frame resolved to `main.main` in `main.go`); Swift `MetricKitTests` (a crash with signal, termination reason, a three-frame chain, two images with bases and `inApp`, a thread; a hang's message; bad payloads and future times) and `testOSReportsGoToTheirSessionAndEndItAsCrashed`; `xcodebuild` for the iOS simulator with the MetricKit subscriber; patchpilot-FE test for the native symbol files empty state.

Not verified here: MetricKit delivery on a device, which the simulator doesn't do. B2 stays "awaiting device test" until the founder runs `docs/plans/b2-device-test.md`.

### Sentry parity S9: build sizes (2027-01-01)

ADR-0055; preview: "Build sizes (S9)" on the Stability preview canvas. Distribution isn't hosted: store releases (P10) reach Play internal testing and TestFlight.

Built: `internal/buildsize` reads an `.apk`, `.aab` or `.ipa` and gives the download and install size, sizes by category (Android code, native libraries, resources, assets, Flutter, signature; iOS code, frameworks, extensions, assets, Flutter, signature) and the 50 largest files. `patchpilot monitor size --file` uploads that summary to `PUT /v1/apps/{appId}/sizes` (`symbols:write`, audited). Migration 00072 adds `app_build_sizes`, one row per platform, version and build. `ListBuildSizes` returns the newest 100 with each platform's previous build. RPC package 0.40.0. patchpilot-FE: a Sizes page in the Stability nav lists builds with their change in size (red when a build grew) and shows the picked build's categories against the previous build and its largest files.

Checks (2027-01-01): `TestAnalyzeAPK` and `TestAnalyzeAABAndIPA`; CLI `TestMonitorSizeUploadsOnlyTheSummary` (the archive's contents never sent, a missing file refused); `TestBuildSizes` (a token without `symbols:write` refused, a negative size refused, a replacing upload, newest first with the platform's previous build, an iOS build with none, four audited uploads); patchpilot-FE tests for the size helpers and the Sizes page.

Browser check of S9 and B2 (2027-01-01): dev database migrated to 00072 and services restarted. Two Android size summaries were inserted for the dev Flutter app. At 1440 and 390 px, with no horizontal overflow: the Sizes page (the builds table with the change, categories against the previous build, the largest files) and the Stability page's Symbol files empty state for a non-React Native app. Fixed from the screenshots: at 390 px the platform and install columns fold under the build, category bars share one track length, and file names wrap instead of breaking mid-word.

Gates for S8, B2 and S9 (2027-01-01): `make lint test proto-lint api-lint security integration` passed (integration 246.8 s with B2, 227.2 s with S9); `make sdk-monitor-test` passed (Kotlin 48, Swift 45 with 1 skipped, the iOS simulator build, React Native 20, Flutter 28 and analyze); patchpilot-FE `pnpm run ci` passed (20 of 20 tasks).

### Sentry parity S10: session replay (2027-01-01)

ADR-0056; preview: "Session replay (S10)" on the Stability preview canvas. The founder's choice: masked frames, capped, off by default.

Built, server: migration 00073 adds the replay sample rate (`SetReplaySampleRate`, owners and admins, audited), which the config answer sends as `capture.replays`. Attachment slots of kind `replay` name their session, segment and frame times, and `replay` is added to the ingest tally kinds. A `replay` record (`segment` 0 to 59 and A5's `frames` member) opens a slot only for a verified installation with video on and a rate above 0. The bundle is uploaded as `application/vnd.patchpilot.replay` and counts against a replay cap per plan over 14 days. The worker draws the frames again as it does A5's. `ListReplays`, `GetReplay` (segments and the session's errors) and `GetReplayFrames` (sensitive, audited) serve the console, and issue events now carry their `session_id`. RPC package 0.41.0; monitor-v1 documents the record and the upload.

Built, SDKs: the Kotlin and Swift cores draw each session once under the rate and, while frames are allowed, keep the frame tick's frames for replay. They send a segment at 30 frames or 30 seconds and at background, at most 60 per session. `replayActive()` and `addReplayFrame()` serve wrappers, and the Flutter wrapper hands its Dart frames over while the core records (pigeon regenerated). React Native apps record through the native capture.

patchpilot-FE: a Session replay setting on the Stability page, with a warning when frames before errors are off; a Replays page in the Stability nav (recorded sessions with length, release and errors); a player that fetches frames a segment at a time, with play and pause, a scrubber, error marks and the session's errors linked to their issues; and "Watch the session replay" on an issue event whose session was recorded, opening at the error's moment.

Checks (2027-01-01): `TestSessionReplay` (who sets the rate and its range; at rate 0 no slot and a `409`; the config answer's rate; two segments stored and listed with the session's error; frame times; frames for the owner and refused for a viewer; a replay slot refused as frames; a session without a replay not found; the event's session ID); Kotlin `aSampledSessionSendsReplaySegmentsAndAnUnsampledOneNone`, Swift `testASampledSessionSendsReplaySegments` and `testAnUnsampledSessionRecordsNoReplay`, Flutter "frames go to the replay only while the core records"; patchpilot-FE tests for the replay helpers, the setting, the list, the player and the issue link.

Not built: rage and dead taps (taps have no positions yet), a view-tree recording.

Browser check of S10 (2027-01-01): dev database migrated to 00073 and services restarted. On the dev Flutter app, frames before errors were turned on and the replay rate set to 100%, then a session of three segments (30 real JPEG frames) and one error were sent through local ingest and stored by the worker. At 1440 and 390 px, with no horizontal overflow: the Replays list, the player (frames load, play advances, the error marked at 0:49 and linked to its issue), the issue page's "Watch the session replay" link, and the Session replay setting. Afterwards the dev app's replay rate was set back to 0; frames before errors stay on.

Gates for S10 (2027-01-01): backend gate passed (integration 240.8 s); `make sdk-monitor-test` passed (Kotlin 49, Swift 47 with 1 skipped, the iOS simulator build, React Native 20, Flutter 29 and analyze); patchpilot-FE `pnpm run ci` passed (20 of 20 tasks) after the player's effect stopped setting state while it runs.

### Sentry parity S11: user feedback (2027-01-01)

ADR-0057; preview: "User feedback (S11)" on the Stability preview canvas.

Built, server: a `feedback` record kind (message, optional name and email, the error record it is about), checked, trimmed and redacted. Migration 00074 adds `app_feedback` and the `feedback` ingest kind. Feedback is deleted with the installation's data and after 90 days by the daily retention job. `ListFeedback` filters by status or issue, with contacts only on a sensitive read, audited. `SetFeedbackStatus` is for triagers, audited. RPC package 0.42.0; monitor-v1 documents the record and the calls.

Built, SDKs: `captureFeedback` and `lastErrorId` in the Kotlin and Swift cores (the last fatal error's ID is saved so a crash dialog at the next start can name it), the React Native wrapper, and the Flutter wrapper (pigeon regenerated) with `showMonitorFeedback(context)`, a Material dialog that sends the message with the optional name and email and, when asked, the last error.

patchpilot-FE: a Feedback page in the Stability nav (open or resolved, "Show names and emails" for members who may see them, Resolve and Reopen for triagers, the issue each message is about), and a User feedback section on the issue page.

Checks (2027-01-01): `TestUserFeedback` (three accepted, a blank message and a bad email invalid; linked to its issue; a card number redacted; no contacts without a sensitive read; a viewer refused contacts; the issue's feedback with contacts for the owner; resolving by a viewer refused, a bad status refused; open and resolved lists; deletion with the installation's data); Kotlin `feedbackNamesTheLastErrorAndLeavesOutABadEmail`, Swift `testFeedbackNamesTheLastErrorAndLeavesOutABadEmail`, the Flutter dialog widget test, the React Native feedback test; patchpilot-FE tests for the feedback list and the inbox.

### Sentry parity S13: UI profiling on Android (2027-01-01)

ADR-0058; preview: "Profiling (S13)" on the Stability preview canvas. S12 (AI root cause) was skipped by the founder's decision.

Built, server: a `profile` record kind (trace ID, distinct frames, samples of frame indexes), checked. Migration 00075 adds the profile sample rate (`SetProfileSampleRate`, owners and admins, audited, sent as `capture.profiles`) and `app_profiles`, partitioned like spans (with its partitions registered), plus the `profile` ingest kind. Profiles share the spans' cap share and are deleted with the installation's data. `GetProfiles` returns the newest 50 of a screen or all, and the 25 functions with the most self time across the newest 200; `GetPerformanceProfile` returns one profile's frames and samples. RPC package 0.43.0; monitor-v1 documents the record.

Built, SDK: the Kotlin core's `Profiler` samples the main thread every 10 ms on a daemon thread when a sampled screen trace starts and is drawn under the rate, for at most 10 seconds, and sends the profile when the next screen starts or the app goes to the background. Android passes its main thread; other platforms pass none and profile nothing.

patchpilot-FE: a Profiles section on the Performance page (functions by self time with their share, the newest profiles with a screen filter, and one profile as a flame graph with the app's frames highlighted), and a Profiling setting beside Tracing on the Stability page that warns when tracing is off.

Checks (2027-01-01): `TestSelfTimes` (self time with capped gaps, four invalid profiles); `TestProfiles` (who sets the rate, the config answer's rate, a stack index past the frames invalid, the newest profile and self times, a 31-day request refused, one profile's frames and samples, deletion with the installation's data); Kotlin `aProfiledScreenSendsTheMainThreadSamplesWithItsTrace` (a real thread sampled, its `Thread.sleep` frame in the profile, the trace ID and screen) and the Android library build; patchpilot-FE tests for the flame graph rules, the Profiles section and the setting.

Not built: iOS profiles (they need Mach thread sampling), Dart and Hermes frames, continuous profiling outside traces, R8 names in profiles.

Browser check of S11 and S13 (2027-01-01): dev database migrated to 00075 and services restarted. One error, a Checkout profile (60 samples) and two feedback messages (one with a name and email about the error) were sent to the dev Flutter app through local ingest. At 1440 and 390 px, with no horizontal overflow: the Feedback page (open list, "Show names and emails", the linked issue), the issue page's User feedback section, and the Performance page's Profiles (self time, the profile list, the flame graph). Fixed from the screenshots: numbers in the Performance tables (S5) no longer wrap at 390 px.

Gates for S11 and S13 (2027-01-01): backend gate passed for S11 (integration 227.2 s). For S13, lint, unit tests, proto and API lint and security passed; the first integration run failed `TestMonitorExits` and `TestRPCsAreRateLimitedPerIdentity`, both of which passed alone twice and in a full rerun (227.9 s), so they look timing-dependent under load and are worth watching. `make sdk-monitor-test` passed (Kotlin 51, Swift 48 with 1 skipped, the iOS simulator build, React Native 21, Flutter 30 and analyze). patchpilot-FE `pnpm run ci` passed (20 of 20 tasks).

### P13 Track B slices B1 to B3: signed UI screens on the devices and in the console (2027-01-01)

The founder asked for all of P13 ("start p13 full") before signing off ADR-0035. Built without stopping between slices; ADR-0035 has an amendment for what changed.

B1, parsers and renderers:
- Kotlin (`Screen.kt`, common code) and Swift (`Screen.swift`) parsers and resolvers that mirror `internal/signing/ui.go`; `screen(id)` and `screenFailure(id)` on both SDKs. 8 vectors added (59 now) for null members, exponent integers, decode-before-check order and deep nesting. The resolved form (`toJson()`, `json()`, Go's `ResolvedJSON`) is pinned by `docs/spec/vectors/ui-v1-resolved.json`, byte for byte in all three.
- Renderers: `patchpilot-ui` (Compose Multiplatform 1.11.1; 1.12 needs compileSdk 37 in apps, 1.13 Kotlin 2.4 on iOS), `PatchPilotUI` (SwiftUI), and the Flutter `PatchPilotScreen` widget fed by a new Pigeon call. None scrolls by itself; each falls back when a custom component isn't registered.
- Demos: `examples/data-demo/resources/ui/promo.json` (binds `home.title`, the promo image, a navigate and a call button) goes into every demo revision; the Android, iOS and Flutter demos draw it.

B2, tooling:
- Migration 00076: the worker keeps a verified JSON resource with a top-level `ui` member (at most 256 KiB) in `data_screen_docs`, while it already holds the bytes. No storage credential changed.
- Drafting a revision refuses a `ui/<id>.json` a device would refuse, with the failure class. `GetRevision` returns each screen's resolved form or failure (RPC package 0.44.0). The console's Revisions tab previews each screen, lists what each tap does and names required custom components.
- Signing and rollout steps stay in the CLI (ADR-0005); `patchpilot ui validate` and the `data resource add` check were already there from B0.

B3, docs: the public data docs have a Signed UI screens section and limit; the site's platform table has a UI updates column (Flutter, Kotlin, Swift, KMP). SDK READMEs, `docs/spec/ui-v1.md` (resolved form), the security note and `CHANGELOG-sdk.md` are updated.

Checks (2027-01-01):
- `go test ./internal/signing` ok (59 vectors, resolved form); `FuzzParseScreen` 20 s, 1.35 million inputs, no failure; `make lint`, `make test`, `make proto-lint api-lint`, `make security` ok; `make integration` ok (257.8 s, migrations through 00076).
- `make sdk-data-test` ok: Kotlin 55 data tests (JVM, Android host, iOS simulator), `patchpilot-ui` 5 (headless desktop Compose) and store 4; Swift all suites; Flutter 18; React Native data 5. `patchpilot-ui` compiled for Android, iosArm64 and iosSimulatorArm64; `PatchPilotUI` built for the iOS simulator.
- `TestDataScreens` (integration): refusals for a binding to an int, a screen under another id, plain JSON under `ui/` and a missing image; a screen document outside `ui/` accepted; the exact resolved JSON from `GetRevision`.
- patchpilot-FE `pnpm run ci` ok (20 tasks), with `screen-rules.test.ts`, `screen-preview.test.tsx`, the data docs and platform table tests.
- Emulator and simulator run against the local stack: Kotlin demo on the Android emulator showed the built-in fallback (`missing`) before the revision and the signed screen after Refresh, and a Remind me tap reached the app as `Call(name=remind, args={days=3})`. Swift demo on the iPhone 18 Pro simulator drew the same screen (taps not driven: no tap command). Flutter demo on the emulator drew it, a Shop the sale tap arrived as `navigate /sale`, and `change.sh`'s second revision changed the bound title to "Summer sale"; on the simulator the Flutter demo applied the revision and started drawing the signed section (below the fold).
- Browser check, signed in, Chromium at 1440 and 390 px: the Kotlin demo app's Revisions tab previews `ui/promo.json` with its taps listed; no sideways scroll. The dev database's three demo screen documents were backfilled by hand (they were uploaded before 00076).

Not built or not run: a KMP demo screen; React Native rendering; fuzzing of the Kotlin and Swift parsers; physical phones; real images in the console preview (the console doesn't download resource files).

Open: founder and external security sign-off on ADR-0035 and its amendment; publishing `patchpilot-ui`, `PatchPilotUI` and the Flutter changes (F14); physical-phone run.

