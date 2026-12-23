# P1 slice 1 security and test note: Go platform baseline

Scope: Go module, five binaries (`customer-api`, `admin-api`, `delivery-api`, `worker`, `migrate`), local Postgres 18 and Valkey, first migration with database roles and forced row-level security, CI. No customer-facing features, no authentication yet (P2).

## Controls in this slice

| Control | Where | Threat (threat-model.md) | Test |
|---|---|---|---|
| Config validated at startup; unknown `APP_ENV` or missing values stop the process | `internal/platform/config` | T23, V13 | unit |
| Outside `development`: database URLs must use `sslmode=verify-full`; local placeholder passwords are rejected | `internal/platform/config` | T23 | unit |
| Server timeouts, header size cap, 1 MiB default body cap | `internal/platform/httpx` | T21 | unit |
| RFC 9457 errors; panics return a generic 500 without panic text | `internal/platform/httpx` | V4, V16 | unit |
| Server-generated request IDs; inbound IDs ignored | `internal/platform/httpx` | V16 | unit |
| `nosniff`, `no-store`, `frame-ancestors 'none'` on every API response | `internal/platform/httpx` | T05 | unit |
| Log redaction of secret-like attribute names | `internal/platform/logging` | T23 | unit |
| `/healthz` and `/readyz` reveal only a status word | `internal/platform/httpx` | V13 | unit |
| Runtime roles are `NOSUPERUSER NOBYPASSRLS`, not table owners | `infra/docker/postgres/init.sql`, migration 00001 | T22 | integration |
| Forced RLS on every table in `public` (except goose's version table); tenant context is transaction-local | migration 00001, `internal/platform/db` | T01 | integration |
| Context does not leak through pooled connections | `internal/platform/db` | T01 | integration |
| Admin, delivery and worker roles have no access to tenant tables | migration 00001 | T22 | integration |
| Audit table is append-only for runtime roles | migration 00001 | T26 | integration |
| API binaries don't import another surface's transport package | `internal/archtest` | ADR-0002 | unit |
| Migrations apply up, down and up again on a scratch database | `make integration` | V13 | integration |

## Not in this slice

Authentication, CSRF and sessions (P2), Redis-backed rate limiting (P2), OpenAPI and code generation (slice 2), frontends (slice 3), Keycloak, secret scanning, SCA and SBOM (slice 4), TLS between services (local dev runs plaintext on loopback only; non-development config refuses anything weaker than `verify-full`).
