# ADR-0024: Outbound egress through one allowlisting proxy, staff ingress re-checked (P9.8)

Status: Proposed 2026-12-25, for the P9 gate review.
Date: 2026-12-25

## Context

In the single-unit stack (ADR-0011) the backend network was internal, but the `edge` network was an ordinary bridge. Every container on it (customer-api, admin-api, delivery-api, public-web, and the two dashboards that share the API namespaces) could open a connection to any address on the internet. The worker sat only on the internal network, so it had no route out at all, although it calls Paddle and object storage.

What each service calls, read from the code on 2026-12-25:

| Service | Outbound calls | Where in the code |
|---|---|---|
| customer-api | Paddle API (checkout, change plan, portal, invoice link); customer IdP (OIDC discovery, token exchange, JWKS) | `internal/domain/billing/paddle.go`, `internal/domain/identity/oidc.go` |
| admin-api | staff IdP | `internal/domain/identity/oidc.go` |
| worker | Paddle API (daily reconcile); object storage (read staged, write verified, delete staged); customer alert webhooks once P9.6 lands | `internal/worker/billing.go`, `internal/worker/artifacts.go` |
| delivery-api | none: it only presigns download URLs, which needs no network | `internal/domain/delivery/delivery.go` |
| customer-api uploads | none: presigned upload URLs are computed locally | `internal/domain/tenancy/artifacts.go` |
| public-web, the dashboards, migrate, Postgres, Valkey | none | |
| edge (Caddy) | ACME and OCSP to the certificate authority in production | |

All three Go clients honour `HTTPS_PROXY`: the Paddle SDK uses `go-cleanhttp`'s pooled transport (`Proxy: http.ProxyFromEnvironment`), the AWS SDK's `BuildableClient` sets the same, and the OIDC client is an `http.Client` with the default transport.

Docker networks give a container all of the internet or none of it. They can't filter by host name, and a domain allowlist can't be expressed in iptables when the provider's addresses change (Paddle and R2 both sit behind Cloudflare).

## Options

1. **Leave the edge network open.** Nothing to run. Any compromised service, including the device-facing delivery-api, can send data anywhere.
2. **Per-service internet networks.** Give only customer-api, admin-api and the worker a non-internal network. Cuts delivery-api and the web apps off, but the three that keep egress can still reach any host.
3. **One allowlisting forward proxy.** Every network but one is internal; the services that need egress reach a proxy on an internal network, and only the proxy (and the edge) can reach the internet. The proxy allows CONNECT on port 443 to listed host names.
4. **A purpose-built egress proxy such as Stripe's Smokescreen.** Per-role allowlists and private-address blocking built in, but no maintained image (we would build and patch it), and roles need client certificates or a source-address mapping we'd write ourselves.

## Decision

Option 3, with Squid:

1. **Networks.** `backend`, `edge` and a new `outbound` network are internal. A new `internet` network carries only the edge (published ports, ACME) and the egress proxy. A container with no outbound need has no route out and can't resolve outside names.
2. **The proxy** is `ubuntu/squid` (Canonical's image, Squid 7.7 on Ubuntu 26.04), pinned by digest, run as its own non-root user with a read-only root, all capabilities dropped and no cache. It only tunnels: CONNECT to port 443, nothing else.
3. **Port 3128, the allowlist.** CONNECT to a host in the allowlist file (`EGRESS_ALLOWLIST`). Locally that is `api.paddle.com` and `sandbox-api.paddle.com`. Production adds the exact IdP and R2 hosts. A shared provider gets its exact host, never a suffix: `.r2.cloudflarestorage.com` would let a compromised service write into anyone's bucket.
4. **Port 3129, alert webhooks.** P9.6 delivers webhooks from the worker to customer-chosen HTTPS URLs, which no allowlist can name. This port admits only the worker (fixed address `172.30.11.10` on `outbound`) and allows CONNECT to any host on 443 except loopback, private, shared (CGNAT), link-local (cloud metadata), documentation, multicast and reserved ranges, IPv4 and IPv6. Squid checks every address the name resolves to and connects from the same DNS cache, so a name that resolves to an internal address is refused. P9.6 keeps its own checks in Go (HTTPS only, and refusing URLs with literal private addresses), but the proxy is the control that sees the address actually dialled.
5. **Who joins `outbound`:** customer-api, admin-api and the worker, with `HTTPS_PROXY=http://egress:3128`. The worker also gets `WEBHOOK_PROXY_URL=http://egress:3129` for P9.6. delivery-api, public-web, migrate, Postgres and Valkey are not on it and can't reach the proxy.
6. **The edge keeps direct egress.** It must reach the certificate authority, and it already faces the internet. It is on `edge` (internal) to reach the apps and on `internet` for ports and ACME.
7. **Staff ingress re-check.** Re-tested against the running unit (`make deploy-check`). One gap found and fixed: Caddy's automatic HTTP-to-HTTPS redirect answered `admin.<domain>` on the public HTTP port with a 308 to `https://admin.<domain>:8444/`, which named the staff host and port to anyone. An explicit `http://admin.{$DOMAIN}` site now drops the connection.

## Consequences

- delivery-api, the web apps and the data stores can no longer reach the internet. A compromise there can't send data out directly.
- customer-api, admin-api and the worker reach only the listed hosts. One allowlist is shared by the three: admin-api could reach Paddle's API, though it holds no Paddle key. Per-service lists need fixed addresses for each and are left until there is a host they shouldn't share.
- Adding an outbound dependency (an email provider, a new IdP host) is now a deliberate change to the allowlist file, reviewed like the ingress map. The runbook has the steps.
- The proxy is a new component and a single point of failure for billing calls, sign-in and artifact verification. It is small, has no state, restarts with the stack, and its access log goes to the container output.
- Domain allowlisting doesn't stop exfiltration through an allowed provider using an attacker's own account (an attacker's Paddle key against `api.paddle.com`). The proxy can't see inside TLS; holding that line needs TLS interception, which we don't do.
- `make deploy-check` is the repeatable check for both ingress and egress on a running local unit.
