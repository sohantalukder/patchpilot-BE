# ADR-0009: Separate backend and frontend repositories

Status: Accepted 2026-12-23 (founder decision). Supersedes the single-repository layout in plan section 2.3 and ADR-0002 item 5 for frontends. Items 3 and 4 (copying OpenAPI contracts into the web repo) are superseded by ADR-0010: the dashboards use Connect RPC through the versioned `@sohantalukder/patchpilot-rpc` package.
Date: 2026-12-23

## Context

The plan put the Go backend and the Next.js apps in one repository. The founder wants them fully separate, with the frontends talking to the backend only through the REST APIs. The plan already requires that frontends never touch the database and that admin code never ships in the customer bundle; a repository split makes both boundaries physical.

## Decision

1. `patchpilot-BE` (this repository) is backend only: Go binaries, domain packages, migrations, OpenAPI contracts (`api/*.yaml`), worker, CLI, infrastructure and security docs. It has no frontend code and no TypeScript clients.
2. `patchpilot-FE` is frontend only: the customer dashboard, the staff admin dashboard and the public site (marketing and docs), each an independent Next.js app with its own package manifest, lockfile, environment schema and build. It holds the generated TypeScript clients.
3. The backend's `api/*.yaml` are the single source of truth. `patchpilot-FE` keeps a copy in `contracts/` together with `contracts/SOURCE`, which records the backend repository and the exact commit the copy came from. `scripts/sync-contracts.sh` refreshes the copy from a backend checkout at a given ref. Clients are generated from the copy, and CI fails if generated code is stale. Contracts change only in the backend, never in the web repo.
4. Only browser-facing contracts are copied: `customer.v1.yaml` and `admin.v1.yaml`. The delivery API is for mobile SDKs and stays out of the web repo.
5. Browsers still call their own origin; each Next.js app proxies `/api/*` to its Go API (ADR-0002 item 5, ADR-0003). The admin app and its client live in the web repo but must never be imported by the customer or public apps; slice 3 enforces this with a build-time check.
6. Each repository has its own CI, release cadence and `CLAUDE.md`. `IMPLEMENTATION_PLAN.md` and the ADRs stay in this repository; the web repo links to them.

## Consequences

- A contract change needs two steps: merge in the backend, then sync and regenerate in the web repo. Drift between the repos is visible in `contracts/SOURCE`, but no automated check compares it with backend `main` yet.
- Backend CI no longer needs Node except for the Redocly linter.
- Plan section 2.3's `apps/` and `packages/` directories now live in `patchpilot-FE`.
