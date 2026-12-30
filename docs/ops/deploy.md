# Runbook: deploy the whole product as one unit

ADR-0011, ADR-0024. Security notes: `docs/security/deploy-single-unit.md`, `docs/security/p9-egress.md`. Day-to-day operations: `docs/ops/runbook.md`. Routing rules: `docs/ops/ingress-map.md`.

## What runs

One `docker compose` project, `patchpilot-unit`, from `infra/deploy/compose.yaml`:

| Service | Built from | Reachable at |
|---|---|---|
| edge (Caddy) | `caddy:2.10.2-alpine` | public ports and the private staff port |
| customer-web + customer-api | patchpilot-FE / patchpilot-BE | `app.` (web), `api.` (REST, customer RPC) |
| admin-web + admin-api | patchpilot-FE / patchpilot-BE | `admin.` on the staff port only |
| delivery-api | patchpilot-BE | `updates.`, `events.` |
| ingest-api | patchpilot-BE | `ingest.` (app monitoring, ADR-0036) |
| public-web | patchpilot-FE | `www.` |
| worker, migrate, postgres, valkey | patchpilot-BE / pinned images | internal network only |
| egress (Squid) | `ubuntu/squid` pinned by digest | internal `outbound` network; the only way out for customer-api, admin-api and the worker (ADR-0024) |
| prometheus, alertmanager | pinned images | `prometheus.` and `alerts.` on the staff port only, with the ops password (`docs/ops/monitoring.md`) |
| blackbox, node-exporter | pinned images | internal network only |

Each web app shares its API's network namespace and proxies `/api` to loopback.

## Local check

Needs both repos checked out side by side and a token that can read the private RPC package.

```sh
NPM_TOKEN=$(gh auth token) make deploy-up      # builds and starts everything
make local-ca                                   # lets the probes trust Caddy's local CA
make deploy-config                              # validates compose, Caddy and Squid config
make deploy-check                               # live staff-ingress, egress and monitoring checks
make deploy-down                                # stops it, keeps volumes
```

Then open `https://app.localhost:8443`, `https://www.localhost:8443` and `https://admin.localhost:8444`. Certificates come from Caddy's local CA. Either accept the browser warning, or trust the CA: `docker cp patchpilot-unit-edge-1:/data/caddy/pki/authorities/local/root.crt .` and add it to your keychain.

Local mode has no identity provider, so sign-in answers 503. For sign-in work use the development stack (`make dev`, `make run-customer`, `make run-admin`, `pnpm dev`).

## Production (not done yet)

Copy `infra/deploy/production.env.example` outside the repo, fill it from the secret store, then run `make deploy-up DEPLOY_ENV=<that file>`. Before the first production start the founder must decide and provide:

1. the host and the domain (DNS for `app.`, `api.`, `updates.`, `events.`, `ingest.`, `www.`; no public record for `admin.`);
2. the production identity provider and its two clients (ADR-0003);
3. Postgres TLS and production role passwords, `pp_ingest_api` included (the binaries require `sslmode=verify-full`), and `MONITOR_KEY`;
4. how staff reach `ADMIN_PUBLISH` (VPN or SSH tunnel);
5. the backup bucket and its offline age key, and a first restore check (`docs/ops/backup.md`);
6. where images are built: on the host, or pushed to a registry.

## Known limits

- Postgres runs with a writable root filesystem and default capabilities, because its entrypoint switches user and owns its data directory. All other containers are read-only with every capability dropped (the edge keeps only `NET_BIND_SERVICE`).
- The edge runs as root inside its container (no capabilities beyond `NET_BIND_SERVICE`), so it can write its certificate volume.
- Container health checks exist only for Postgres and Valkey; the Go and web images have no shell or probe binary. The edge never forwards `/healthz` or `/readyz`.
