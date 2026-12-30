# P9.8 security note: outbound egress and staff ingress

Scope: ADR-0024, `infra/deploy/compose.yaml`, `infra/deploy/egress/squid.conf`, `infra/deploy/egress-allowlist.txt`, the `http://admin.` rule in `infra/deploy/Caddyfile`, `infra/deploy/check.sh` (`make deploy-check`).

## Who may reach what

| Container | Networks | Outbound |
|---|---|---|
| edge (Caddy) | edge, internet | anywhere (ACME, OCSP); it terminates public traffic already |
| egress (Squid) | outbound, internet | anywhere, but only on behalf of the rules below |
| customer-api (+ customer-web in its namespace) | backend, edge, outbound | through the proxy, port 3128: allowlisted hosts on 443 |
| admin-api (+ admin-web in its namespace) | backend, edge, outbound | through the proxy, port 3128: allowlisted hosts on 443 |
| worker | backend, outbound (`172.30.11.10`) | port 3128 as above; port 3129: any public address on 443 (alert webhooks, P9.6) |
| delivery-api | backend, edge | none |
| ingest-api | backend, edge | none |
| public-web | edge | none |
| migrate, Postgres, Valkey | backend | none |

Allowlist (local): `api.paddle.com`, `sandbox-api.paddle.com`. Production adds the customer and staff IdP hosts and the exact R2 endpoint.

## Threats and controls

- **A compromised service sends data out.** Only the edge and the proxy have a route out. delivery-api, public-web and the data stores have none and can't resolve outside names. The three services that need egress get only the allowlist, and only HTTPS.
- **SSRF through the webhook sender.** Port 3129 accepts only the worker's fixed address and refuses loopback, RFC 1918, CGNAT, link-local (169.254.169.254 metadata), documentation, multicast and reserved ranges, and IPv6 loopback, ULA, link-local and multicast, after resolving the name. Plain HTTP and ports other than 443 are refused on both ports.
- **Allowlist widened by a suffix.** The file takes exact hosts. A leading dot (`.r2.cloudflarestorage.com`) would reach other tenants' buckets on a shared provider; the file header and the runbook say so.
- **Staff host exposed on a public listener.** Caddy's automatic redirect answered `admin.` on the public HTTP port with a 308 naming the staff host and port. Fixed with an explicit `http://admin.{$DOMAIN}` site that drops the connection.
- **Proxy tampering.** The config and allowlist are mounted read-only; the image is pinned by digest; the container runs as its own non-root user with a read-only root, no capabilities and `no-new-privileges`; no port is published.

## Evidence (2026-12-25, local unit on Colima, Docker 29.5.2)

- `make deploy-config`: compose valid, Caddyfile valid, `squid -k parse` clean (exit 0).
- Unit started with fresh Go images (`docker compose build` of the five Go services) and the existing web images, because the patchpilot-FE checkout had an uncommitted lockfile change that stopped the web build (`pnpm install --frozen-lockfile` failed on `@sohantalukder/patchpilot-rpc`). Networking doesn't depend on the web image contents.
- `make deploy-check`: 42 checks, 0 failed. Staff ingress: `admin.` dropped on the public HTTPS and HTTP ports (no redirect); served on the staff port (200); staff `GetMe` 401 without a session; admin RPC 404 on `api.`, `app.` and `updates.`; `/healthz` 404 on the staff port; no container except the edge publishes a port; the staff port is bound to loopback. Egress: no direct route from customer-api, admin-api, delivery-api, worker, public-web, customer-web or admin-web; delivery-api can't reach 1.1.1.1 by address; delivery-api and public-web can't reach the proxy; the proxy allows `sandbox-api.paddle.com` and `api.paddle.com` (200 through the tunnel), refuses `example.com` (CONNECT 403), a literal address of an allowed host (CONNECT 403) and plain HTTP (403); the webhook port lets the worker reach `example.com`, refuses customer-api, plain HTTP, `169.254.169.254`, `10.1.2.3`, `localtest.me` (resolves to 127.0.0.1) and `postgres:5432`.
- Go client through the proxy: customer-api started with `OIDC_ISSUER_URL=https://sandbox-api.paddle.com` (it serves an OIDC discovery document): `/v1/auth/login` answered 302 and Squid logged `TCP_TUNNEL/200 CONNECT sandbox-api.paddle.com:443` from customer-api's address. With `https://example.com`: login 503, customer-api logged `discovery: Get "https://example.com/.well-known/openid-configuration": Forbidden`, Squid logged `TCP_DENIED/403`.
- Network flags after start: `backend`, `edge`, `outbound` internal; `internet` holds only `egress` and `edge`.
- Public routes unchanged: `app.` 200, `api.` REST 401 without a token, `www.` 200, `updates.` OpenAPI 200, `/healthz` 404.

## Limits and residual risk

- Docker can't filter by domain, so the proxy is the only domain control, and the edge has unrestricted egress.
- The proxy sees host names and addresses, not content. An allowed provider can still carry data to an attacker's account there (their own Paddle key).
- One allowlist for three services: admin-api can reach Paddle's API (no key), customer-api can reach the R2 host (it holds a staging-write credential anyway).
- Services on `backend` and `edge` can still reach each other's ports, including admin-api's, since they share networks with Postgres and the edge. admin-api answers only to staff sessions; splitting this needs a network per service.
- The webhook port checks addresses from Squid's DNS cache and connects from the same cache. A DNS answer that changes between the two is unlikely to matter, but the gap exists.
- The Paddle API is reached only through the tunnel; Paddle's inbound webhooks come through the edge as before.
- `WEBHOOK_PROXY_URL` is set for the worker but nothing reads it until P9.6. That slice's HTTP client must use it explicitly (`Proxy: http.ProxyURL(...)`), not `HTTPS_PROXY`.
- Not done: a production run, per-service allowlists, alerts on proxy denials (they are in the egress container's log only).
