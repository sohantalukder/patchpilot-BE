# patchpilot-BE

Backend for PatchPilot (working name), a multi-tenant mobile OTA and release management service. Not production ready. Scope, architecture and milestones are in `IMPLEMENTATION_PLAN.md`, `docs/adr/` and `docs/PROGRESS.md`.

The web frontends (customer dashboard, staff admin dashboard, public site) live in [patchpilot-FE](https://github.com/sohantalukder/patchpilot-FE) and talk to this backend only through the REST contracts in `api/` (ADR-0009).

## Layout

| Path | Contents |
|---|---|
| `api/` | OpenAPI 3.1 contracts, the source of truth for every REST surface |
| `cmd/` | one binary per surface: `customer-api`, `admin-api`, `delivery-api`, `worker`, `migrate` |
| `internal/platform/` | config, logging, HTTP baseline, database helpers, service runner |
| `internal/transport/<surface>/` | generated server for that surface's contract (`api.gen.go`, never hand-edited) |
| `db/migrations/` | Goose SQL migrations |
| `tests/integration/` | tests against real Postgres as the runtime roles |
| `infra/docker/` | local-only Postgres and Valkey |

## Local development

Requirements: Go 1.27.5, Node 26 (for the OpenAPI linter only), a Docker-compatible runtime with Compose (the project uses Colima), and `staticcheck` and `govulncheck` installed with `go install` at the versions in `docs/adr/0002-modular-go-monolith-and-surfaces.md`.

```sh
make dev          # Postgres 18 and Valkey on 127.0.0.1:55432 / :56379
make migrate      # apply migrations to the dev database as pp_owner
make build        # bin/customer-api, admin-api, delivery-api, worker, migrate
APP_ENV=development \
DATABASE_URL='postgres://pp_customer_api:pp_customer_api-local-dev-only@127.0.0.1:55432/patchpilot?sslmode=disable' \
  ./bin/customer-api   # :8080, /healthz and /readyz
make node-deps    # pinned Redocly CLI for contract linting
make ci           # lint, race tests, govulncheck, build, contract lint, generated-code check, integration
make help         # all targets
```

To change an API: edit `api/<surface>.v1.yaml`, run `make generate api-lint test`, commit the contract and the regenerated code together, then sync the contract into `patchpilot-FE`.

Each binary connects as its own database role (see `.env.example`). The local passwords contain `local-dev-only`; config validation refuses them, and anything weaker than `sslmode=verify-full`, when `APP_ENV` is `staging` or `production`.
