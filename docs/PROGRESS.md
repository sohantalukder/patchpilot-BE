# PatchPilot progress tracker

Status values: NOT STARTED, IN PROGRESS, BLOCKED, VERIFIED. VERIFIED needs recorded evidence and founder review.

## Milestones

| Milestone | Status | Depends on | Notes |
|---|---|---|---|
| P0 Discovery, architecture, policy, threat model | VERIFIED (founder approved gate 2026-12-23) | none | ADRs 0001–0008 accepted |
| P1 Repository and secure local platform | IN PROGRESS: every slice verified locally and GitHub Actions green in both repos (2026-12-24); awaiting founder gate review | P0 approved | FE CI never ran its checks before 2026-12-24 (`pnpm ci` bug, fixed) |
| P2 Identity, organizations, RBAC | IN PROGRESS: P2.1–P2.5 verified locally, GitHub Actions green in both repos; awaiting founder gate review | P1 (founder decision) | Production IdP decision still open; local work uses Keycloak |
| P3 Apps, releases, compatibility, CLI | IN PROGRESS: all four plan items implemented and verified locally (2026-12-24); gate review pending | P2 (founder decision: started with P1/P2 gates open) | ADR-0012 |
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
Status: IN PROGRESS. Slices 1 and 2 implemented and verified locally; stopped for review.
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
Status: IN PROGRESS. P2.1–P2.5 implemented and verified locally (P2.5 on 2026-12-24); GitHub Actions green in both repos. Stopped for the P2 gate review.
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
- [ ] Founder gate review.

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
Status: IN PROGRESS. Implemented and verified locally on 2026-12-24; stopped for the P3 gate review.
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
- [ ] founder gate review.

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
| R2 | Custom protocol (ADR-0005) has a design flaw | Medium | Critical | Test vectors, fuzzing, external review before P6; prefer real TUF if clients exist | founder + reviewer | Open |
| R3 | RN bundle hooks change between minors | Medium | Medium | Support one pinned line; integration test per RN upgrade | founder | Open |
| R4 | No physical Android device; iPhones offline; Apple developer membership unconfirmed | High | High for P6 | Acquire devices before P6 | founder | Open |
| R5 | Go and container runtime missing locally | n/a | n/a | Installed 2026-12-23 (Go 1.27.5, Colima) | founder | Closed |
| R6 | Payment provider won't onboard a Bangladesh-based seller | Unknown | High for P8 | Confirm with Paddle early; alternatives in ADR-0007 | founder | Open |
| R7 | Solo founder bandwidth vs scope (plan estimates 4–8 months for RN MVP with a small team) | High | High | Strict milestone gates, narrow slices | founder | Open |
| R8 | Cross-tenant bug in a new route | Medium | Critical | Cross-tenant test required per route; RLS backstop | dev | Open |
| R9 | Service-held delegated deployment key misuse | Low | High | Scoped delegation, KMS logs, revocation (T13) | dev | Open |
| R10 | Trademark conflict on "PatchPilot" | Unknown | Medium | Trademark search before public launch | founder | Open |
| R11 | TypeScript 7 incompatible with Next.js 16.5 | Medium | Low | openapi-typescript 7.13 requires TypeScript ^5, so clients use 5.9.3; Next.js check in slice 3 | dev | Open |
| R12 | Local S3 emulator choice (MinIO status changed) | n/a | n/a | SeaweedFS chosen 2026-12-23 | founder | Closed |
| R13 | Dev-only placeholder passwords committed in compose/init/.env.example | Low | Low | All contain `local-dev-only`, ports bound to loopback, config refuses them outside dev/test | dev | Accepted |

## Decisions needing founder approval

Decided 2026-12-23: ADRs approved, Colima, Valkey, SeaweedFS.

1. Production IdP (ADR-0003). Needed before P2.
2. Payment provider path and seller eligibility (ADR-0007). Not needed until P8.
3. Test devices and Apple Developer Program membership (ADR-0008). Not needed until P6.
4. Whether an external reviewer looks at ADR-0005 before P4 starts.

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
