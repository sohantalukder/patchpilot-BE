# patchpilot-BE

Backend for PatchPilot (working name), a multi-tenant mobile OTA and release management service. Not production ready. Scope, architecture and milestones are in `IMPLEMENTATION_PLAN.md`, `docs/adr/` and `docs/PROGRESS.md`.

The web frontends (customer dashboard, staff admin dashboard, public site) live in [patchpilot-FE](https://github.com/sohantalukder/patchpilot-FE). The API is hybrid (ADR-0010): the dashboards call Connect RPC through the `@sohantalukder/patchpilot-rpc` package, while the CLI/CI, mobile SDKs and webhooks use REST.

## Layout

| Path | Contents |
|---|---|
| `api/` | OpenAPI 3.1 contracts for the REST surfaces, served at `/openapi.yaml` and as Swagger UI at `/docs` |
| `proto/` | Connect RPC contracts for the dashboards (buf) |
| `cmd/` | one binary per surface: `customer-api`, `admin-api`, `delivery-api`, `worker`, `migrate` |
| `internal/platform/` | config, logging, HTTP and RPC baselines, database helpers, service runner |
| `internal/transport/<surface>/` | that surface's routes: generated REST server (`api.gen.go`) plus `Mount` |
| `internal/transport/status/` | `StatusService` RPC (customer and admin APIs only) |
| `internal/gen/` | Go code generated from `proto/` (never hand-edited) |
| `sdk/ts/` | the TypeScript RPC package published to GitHub Packages |
| `db/migrations/` | Goose SQL migrations |
| `tests/integration/` | tests against real Postgres as the runtime roles |
| `infra/docker/` | local stack (Postgres, Valkey, Keycloak), production `Dockerfile`, hardened image check |
| `docs/ops/ingress-map.md` | which host reaches which service, and what each edge may forward |

## Local development

Requirements: Go 1.27.5, Node 26 (for the OpenAPI linter only), a Docker-compatible runtime with Compose (the project uses Colima), and `staticcheck` and `govulncheck` installed with `go install` at the versions in `docs/adr/0002-modular-go-monolith-and-surfaces.md`.

```sh
make dev          # Postgres 18 :55432, Valkey :56379, Keycloak :58080 (customer + staff realms), SeaweedFS S3 :58333 (buckets pp-staging, pp-verified)
make migrate      # apply migrations to the local database
make run-customer # customer-api on :8080 (own terminal)
make run-admin    # admin-api on :8081 (own terminal)
make run-worker   # worker on :8083: artifact verification and upload expiry (own terminal)
make migrate      # apply migrations to the dev database as pp_owner
make build        # bin/customer-api, admin-api, delivery-api, worker, migrate
APP_ENV=development \
DATABASE_URL='postgres://pp_customer_api:pp_customer_api-local-dev-only@127.0.0.1:55432/patchpilot?sslmode=disable' \
  ./bin/customer-api   # :8080, /healthz and /readyz
make node-deps    # pinned Redocly CLI for contract linting
make security     # govulncheck, osv-scanner (Go + npm), gitleaks (git history)
make sbom         # CycloneDX SBOM per binary in bin/sbom/
make images       # distroless non-root image per binary (patchpilot/<binary>:dev)
make image-check  # run each image read-only, no capabilities, non-root, and probe it
make ci           # lint, race, security, build, SBOM, OpenAPI + proto lint, generated-code check, SDK build, integration
make help         # all targets
```

customer-api also needs its sign-in settings (the `OIDC_*` and `PUBLIC_ORIGIN` lines in `.env.example`, matching the local Keycloak realm). Sign-in starts at `/v1/auth/login` (browsers use the customer app's `/api/v1/auth/login`); local user `dev-customer` / `dev-customer-local-dev-only`. Design and threat notes: `docs/security/p2-1-customer-signin.md`.

admin-api needs the staff values listed at the end of `.env.example`, including `OIDC_REQUIRED_ACR=mfa`; it will not start without it. Local staff user: `dev-staff` / `dev-staff-local-dev-only`, plus a TOTP code. The TOTP secret is the raw string `patchpilot-staff-totp-local-dev-only` (HMAC-SHA256, 6 digits, 30 s). Design and threat notes: `docs/security/p2-2-staff-signin.md`. customer-api and admin-api also need `VALKEY_URL` (rate limits; see `.env.example`); without it they refuse to start, and when Valkey is unreachable they refuse sign-in and API calls instead of allowing them. CLI and CI calls use an organization API token created in the dashboard (`ApiTokenService`): `curl -H "Authorization: Bearer ppat_..." http://127.0.0.1:8080/v1/organizations/<orgId>`. The first staff admin is created offline: see `docs/ops/staff-bootstrap.md`. Design notes: `docs/security/p2-3-organizations.md`, `docs/security/p2-4-tokens-audit-limits.md`. After you change a realm file under `infra/docker/keycloak`, recreate Keycloak, because `make dev` keeps an existing realm: `docker compose -f infra/docker/compose.yaml up -d --force-recreate keycloak`.

Deployments (P5, ADR-0015): `patchpilot deploy create --update <id> --channel staging --max-percent 25`, then `patchpilot deploy step <deployment id> --percent 5 --key <deployment key>` for each step (scope `deployments:write`). Protected channels (production) need an approval in the dashboard by another member who signed in within 10 minutes. Devices check with `POST /v1/check` on delivery-api (`make run-delivery`, :8082).

Signing (P4, ADR-0014): keys are generated and kept by you (`patchpilot keys generate`); the API only ever receives public keys and signatures. Set up a trust root with `patchpilot root create`, `patchpilot sign --type root` and `patchpilot root push` (token scope `roots:write`), then publish with `patchpilot update create --platform android --bundle <file> --assets <dir> --key <content key>` (scopes `artifacts:write` and `updates:write`). Runbook: `docs/ops/key-rotation.md`. Protocol test vectors in Go, Kotlin and Swift: `make vectors` (needs `kotlinc` and macOS).

Artifact uploads (P4.1, ADR-0013) need a token with `artifacts:write`. The CLI or CI declares each file (`POST /v1/apps/{appId}/artifacts` with kind, SHA-256 and size), PUTs the bytes to the presigned URL it gets back, then calls `.../complete`; the worker checks the bytes and stores them immutably. The worker must be running for anything to leave `verifying`. Design and threat notes: `docs/security/p4-1-artifact-uploads.md`.

With a binary running, its API reference is at `http://127.0.0.1:<port>/docs` (customer 8080, admin 8081, delivery 8082).

To change a REST API: edit `api/<surface>.v1.yaml`, run `make generate api-lint test`, and commit the contract with the regenerated code.

The CLI (`patchpilot`, P3): `go build -o bin/patchpilot ./cmd/patchpilot`, then `bin/patchpilot login --api-url http://127.0.0.1:8080`. Usage and CI setup: `examples/bare-rn/README.md`. Fingerprint rules: ADR-0012.

To change a dashboard RPC: edit `proto/`, run `make generate proto-lint sdk test`, and commit. Then bump `sdk/ts/package.json` `version`, push a matching `sdk-vX.Y.Z` tag to publish, and bump the version in patchpilot-FE.

Tooling also needs, via `go install`: `buf` v1.76.0, `gitleaks` v8.30.1, `osv-scanner` v2.8.1 and `cyclonedx-gomod` v1.12.0 (exact module paths in `.github/workflows/ci.yml`); `make node-deps` installs the pinned Node tools for `api/` and `sdk/ts/`.

Each binary connects as its own database role (see `.env.example`). The local passwords contain `local-dev-only`; config validation refuses them, and anything weaker than `sslmode=verify-full`, when `APP_ENV` is `staging` or `production`.
