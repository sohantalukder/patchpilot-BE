# ADR-0011: Deploy all services as one unit

Status: Accepted (founder decision, 2026-12-24)

## Context

The founder found three separately deployed web apps hard to manage and asked for one deployment. The separation itself (customer, staff and public apps; separate staff identity; private staff ingress) stays, because it is what keeps a customer-side bug from reaching staff powers (ADR-0002, ADR-0003, ADR-0009). The options weighed were: (A) keep the apps separate and ship them as one unit, (B) merge the public site into the customer app, (C) one app with one login where admin is a role. The founder chose A.

## Decision

One `docker compose` stack, `infra/deploy/compose.yaml` in patchpilot-BE, builds and runs everything on one host with one command:

- Postgres, Valkey, the `migrate` job, customer-api, admin-api, delivery-api, worker;
- the three Next.js apps, built from a sibling patchpilot-FE checkout (`FE_DIR`);
- a Caddy edge that implements `docs/ops/ingress-map.md`.

Rules:

1. **Separate apps, separate origins.** Each app keeps its own hostname under one domain: `app.`, `api.`, `updates.`, `www.` and `admin.` (private). Cookies stay host-only, so no session crosses apps.
2. **Staff stays private.** The edge serves `admin.` only on its own listener, published on `ADMIN_PUBLISH` (default `127.0.0.1:8444`): never on the public ports. Staff reach it over a VPN or SSH tunnel to the host. admin-api has no public route at all.
3. **Web app beside its API.** Each dashboard runs in its API's network namespace and proxies `/api` to `http://127.0.0.1:<port>`. This keeps the existing rule that a production build only proxies to https or loopback, without a plaintext hop across the Docker network.
4. **Private back end.** Postgres, Valkey, the worker and migrate sit on an internal network with no published ports.
5. **No secret in images.** The private RPC package is fetched at build time through a BuildKit secret (`NPM_TOKEN`); runtime secrets come from the environment file the operator supplies.
6. **Fail closed.** Every Go binary keeps its config checks: outside development it refuses database URLs without `sslmode=verify-full` and any `local-dev-only` secret, so the local settings can't run as production by accident.

## Consequences

- One `make deploy-up` builds and starts the whole product; one `make deploy-down` stops it.
- A single host is a single point of failure, and edge-to-app traffic inside the host is plain HTTP on a private bridge network. That is accepted for the first deployments and recorded in `docs/security/deploy-single-unit.md`.
- Still needed before a production start, each a founder decision: the host, the domain and TLS certificates, the production identity provider (ADR-0003), database TLS and role passwords, backups, and how staff reach the private listener.
- Splitting the unit later (separate hosts or a managed platform) needs no code change: the services, ports and ingress rules are the same.

## Amendment 2026-12-29: `ingest-api` (ADR-0036)

The unit gains one container, `ingest-api`, which takes app monitoring records. It has its own database role and connection pool, so a flood of records can't take capacity from delivery-api's update checks. Planned, not yet built.
