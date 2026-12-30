# Per-service ingress map

Status: design for deployment (P1 slice 4b). No environment is provisioned; the hostnames are the plan's examples and the edge product is not chosen yet (paid infrastructure needs founder approval). Every deployment config must match this table, and each change to it needs review.

## Services

| Service | Image | Port | Reachable from | Public hostname | Edge forwards only | Never forwarded |
|---|---|---|---|---|---|---|
| Customer dashboard (Next.js, patchpilot-FE) | FE build | 3000 | Internet via CDN/WAF | `app.example.com` | all app routes; `/api/*` is proxied server-side to customer-api | n/a |
| Staff dashboard (Next.js, patchpilot-FE) | FE build | 3001 | staff only, through the identity-aware proxy or VPN | `admin.example.com` (private) | all app routes after IAP auth; `/api/*` proxied to admin-api | any request without IAP auth |
| Public site (Next.js, patchpilot-FE) | FE build | 3002 | Internet via CDN | `www.example.com` | all routes | `/api/*` (no API proxy exists) |
| customer-api | `patchpilot/customer-api` | 8080 | customer dashboard server, and CLI/CI via the edge | `api.example.com` | `/v1/*` (REST for CLI/CI), `/common.v1.*`, `/customer.v1.*` (Connect RPC, ADR-0018), `/openapi.yaml`, `/docs` | `/admin.v1.*`, `/healthz`, `/readyz` |
| admin-api | `patchpilot/admin-api` | 8081 | staff dashboard server only, on the private network | none | n/a (no public route) | everything from the public edge |
| delivery-api | `patchpilot/delivery-api` | 8082 | mobile devices via CDN/WAF | `updates.example.com`, `events.example.com` | `/v1/*`, `/openapi.yaml`, `/docs` | any `/patchpilot.*` RPC path, `/healthz`, `/readyz` |
| ingest-api | `patchpilot/ingest-api` | 8084 | app monitoring SDKs on mobile devices, via CDN/WAF | `ingest.example.com` | `/v1/monitor/*`, `/openapi.yaml`, `/docs` | any other path, `/healthz`, `/readyz`, `/metrics` |
| worker | `patchpilot/worker` | 8083 | orchestrator health probes only | none | n/a | everything |
| migrate | `patchpilot/migrate` | none | run as a one-off job before a release | none | n/a | n/a |

## Rules

- **Health probes.** `/healthz` (liveness) and `/readyz` (readiness) are for the orchestrator or load balancer only. Edges must not forward them, because readiness reveals whether the database is reachable.
- **Admin is private twice.** Public DNS never points at admin-api. The staff dashboard sits behind the identity-aware proxy, and admin-api accepts only staff sessions (ADR-0003). A staff route reachable from the Internet is an incident.
- **No RPC on device hosts.** The delivery binary has no RPC handlers (archtest), and its edge also drops `/patchpilot.*` paths as a second layer.
- **TLS** terminates at the edge with TLS 1.2+ (prefer 1.3). Edge-to-origin and service-to-database traffic is TLS as well; the binaries refuse database URLs without `sslmode=verify-full` outside development and test.
- **Rate limits and body caps** at the edge are on top of the binaries' own 1 MiB body cap. They are tuned per surface in P5 (delivery) and P2 (customer).
- **Runtime hardening** for every container:
  - read-only root filesystem, all Linux capabilities dropped, `no-new-privileges`, user 65532;
  - explicit CPU and memory limits;
  - no host mounts and no Docker socket.

  `infra/docker/image-check.sh` proves the images run under these settings.
- **Environment.** Each service gets only its own database role URL (ADR-0004) and listens on `HTTP_ADDR` (set to `:<port>` in the image). Secrets come from the secret store via workload identity, never from the image.
