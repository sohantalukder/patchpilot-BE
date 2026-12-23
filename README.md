# patchpilot

Working name for a multi-tenant mobile OTA and release management service. Not production ready. Scope, architecture and milestones are in `IMPLEMENTATION_PLAN.md`, `docs/adr/` and `docs/PROGRESS.md`.

## Local development

Requirements: Go 1.27.5, a Docker-compatible runtime with Compose (the project uses Colima), and `staticcheck` and `govulncheck` installed with `go install` at the versions in `docs/adr/0002-modular-go-monolith-and-surfaces.md`.

```sh
make dev          # Postgres 18 and Valkey on 127.0.0.1:55432 / :56379
make migrate      # apply migrations to the dev database as pp_owner
make build        # bin/customer-api, admin-api, delivery-api, worker, migrate
APP_ENV=development \
DATABASE_URL='postgres://pp_customer_api:pp_customer_api-local-dev-only@127.0.0.1:55432/patchpilot?sslmode=disable' \
  ./bin/customer-api   # :8080, /healthz and /readyz
make ci           # lint, race tests, govulncheck, build, integration
make help         # all targets
```

Each binary connects as its own database role (see `.env.example`). The local passwords contain `local-dev-only`; config validation refuses them, and anything weaker than `sslmode=verify-full`, when `APP_ENV` is `staging` or `production`.
