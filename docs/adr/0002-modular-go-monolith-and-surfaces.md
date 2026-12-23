# ADR-0002: Modular Go monolith, separate surfaces, REST/OpenAPI and pinned versions

Status: Accepted 2026-12-23 (P0 gate approved by founder). Items 4 and 5 amended by ADR-0009 (separate frontend repo) and ADR-0010 (Connect RPC for dashboards, REST for CLI, devices and webhooks).
Date: 2026-12-23

## Context

The product has six surfaces with different trust levels: marketing/docs, customer dashboard, customer API and CLI, staff dashboard, private staff API, and public device-facing delivery and event APIs. A solo founder builds it first, so independent microservices with distributed transactions would cost more than they buy. Privilege boundaries still have to be real at deploy time.

## Decision

1. One Go module, one repository. Domain logic lives in reviewed packages under `internal/domain/*`. Each surface is a separate binary under `cmd/`: `customer-api`, `admin-api`, `delivery-api` (serves both the delivery and event routes; the edge routes `updates.` and `events.` hostnames to it), `worker`, `migrate`, `cli`.
2. Each binary registers only its own transport package. A P1 test runs `go list -deps` per binary and fails if `cmd/customer-api` or `cmd/delivery-api` imports `internal/transport/admin`, or if any API binary imports another surface's transport. Each binary gets its own config schema, database role (ADR-0004) and deployment identity.
3. Layering: transport parses and validates, then calls a domain service. The service enforces invariants and authorization. Repositories run sqlc-generated, parameterized, tenant-scoped SQL. Workers call the same domain services. No generic CRUD path skips the service layer.
4. Contracts are spec-first OpenAPI documents under `api/` (`customer.v1.yaml`, `admin.v1.yaml`, `delivery.v1.yaml`, `events.v1.yaml`). Go server interfaces come from oapi-codegen, TypeScript clients from openapi-typescript, linting from Redocly CLI. Target OpenAPI 3.1 if a P1 spike shows oapi-codegen v2.9.0 generates the needed constructs; otherwise author in 3.0.3. Conventions are in `docs/spec/rest-api-v1.md`.
5. Superseded in part by ADR-0009: frontends live in the separate `patchpilot-FE` repository. Frontends are independent Next.js apps (`apps/customer-dashboard`, `apps/admin-dashboard`, `apps/marketing`, `apps/docs`), each with its own `package.json`, lockfile, environment schema, build and image. The only shared package is `packages/design-tokens`. Browsers call their own origin; Next.js rewrites `/api/*` to the matching Go API. The Go API, not Next.js, owns OIDC callbacks and sessions (ADR-0003). Frontends never talk to the database.
6. Versions below were checked on 2026-12-23 against go.dev, proxy.golang.org, npm and upstream source. P1 pins exact versions in `go.mod` and lockfiles and re-checks for newer security patches at that time.

   | Component | Version line | Source checked |
   |---|---|---|
   | Go toolchain | go1.27.5 (released 2026-12-08, security release) | go.dev/dl JSON |
   | chi | v5.5.0 | proxy.golang.org |
   | pgx | v5.13.0 | proxy.golang.org |
   | sqlc | v1.31.1 | proxy.golang.org |
   | goose | v3.30.2 | proxy.golang.org |
   | River | v0.51.3 | proxy.golang.org |
   | oapi-codegen | v2.9.0 | proxy.golang.org |
   | go-redis | v9.24.1 | proxy.golang.org |
   | go-oidc | v3.22.0 | proxy.golang.org |
   | cobra | v1.10.2 | proxy.golang.org |
   | OpenTelemetry Go | v1.48.0 | proxy.golang.org |
   | govulncheck (x/vuln) | v1.11.0 | proxy.golang.org |
   | staticcheck | v0.8.2 | proxy.golang.org |
   | PostgreSQL | 18.x (see ADR-0004) | postgresql.org |
   | Next.js / React | 16.5.3 / 19.3.1 | npm |
   | TypeScript | 7.1.2 latest; Next.js 16.5 compatibility unverified, fall back to the newest version Next.js documents | npm |
   | TanStack Query / Tailwind | 5.108.9 / 4.3.5 | npm |
   | Redocly CLI | 2.98.0 | npm |
   | Node.js (frontends, RN tooling) | 26.x LTS (26.13.1 installed locally) | local, RN 0.89 `engines` |

## Consequences

- One deploy artifact per binary keeps privilege separation without network RPC between domains.
- Shared domain packages mean a bug in one domain package can affect every binary that links it. Code review and the import test are the mitigations.
- Generated code needs a "generated files are up to date" CI check from P1.

## Alternatives considered

- Microservices per domain: rejected for now (distributed transactions, more credentials, more ops) per plan section 2.1.
- gRPC or GraphQL: rejected; the plan requires REST/OpenAPI and generated TypeScript clients.
- Next.js API routes holding business logic: rejected; no Node.js backend.
