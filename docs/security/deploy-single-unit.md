# Single-unit deployment: security note

Applies ADR-0011. The ingress rules are `docs/ops/ingress-map.md`; this note covers what changes when every service shares one host.

| Concern | Control | Check |
|---|---|---|
| Staff app exposure | `admin.` is served only on a separate Caddy listener published on `ADMIN_PUBLISH` (default loopback). Public listeners have no `admin.` site. | `make deploy-check`: `admin.` on the public HTTPS and HTTP ports is dropped (no redirect); the private port serves it. |
| admin-api exposure | No edge route to admin-api. Its port is reachable only inside the host networks. | Caddyfile review; local check of the public hostnames. |
| Health and readiness | The edge answers `/healthz` and `/readyz` with 404 on every public hostname. | Local check. |
| RPC on device hosts | `updates.` and `events.` drop `/patchpilot.*` at the edge; the binary has no RPC (archtest). | Local check. |
| Admin RPC on the customer API host | `api.` forwards only `/v1/*`, customer and common RPC, `/openapi.yaml` and `/docs`. | Local check. |
| Outbound traffic | Only the edge and the egress proxy can reach the internet; customer-api, admin-api and the worker go through the proxy's host allowlist (ADR-0024). | `make deploy-check`; `docs/security/p9-egress.md`. |
| Data stores | Postgres and Valkey are on an internal network with no published ports. | `docker compose port` shows none. |
| Container hardening | Read-only root filesystem, all capabilities dropped, `no-new-privileges`, non-root users, memory and CPU limits, no Docker socket. | compose file review; images from P1 slice 4b. |
| Build secrets | `NPM_TOKEN` is a BuildKit secret, never a build argument or layer. | Dockerfile review; `docker history` shows no token. |
| Client addresses | `TRUSTED_PROXIES` is the edge network's subnet, so rate limits key on the real client, not on Caddy. | compose file review. |

Accepted risks for the first deployments:

- **One host.** An outage or compromise of the host affects every service. Backups and a restore drill are required before customer data goes in.
- **Plain HTTP inside the host.** Edge-to-app traffic stays on a private bridge network on the same kernel. Moving to separate hosts brings back the edge-to-origin TLS rule.
- **Local verification runs in development mode.** It proves routing, isolation and hardening, not production configuration: production needs database TLS, real secrets and the production IdP, which the binaries enforce.
