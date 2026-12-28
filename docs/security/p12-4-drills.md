# P12 slices 3 and 4: monitoring, drills, key rotation and load

What changed for security in slices 3 and 4 (2026-12-28), and what stays open.

## Monitoring (slice 3)

- Each Go binary's `/metrics` is on a separate listener (`METRICS_ADDR`). The edge routes nothing to it; `make deploy-check` confirms 404 on `api.`, `updates.` and through `app.`, and that public-web can't reach Prometheus. Labels carry route patterns, never paths, IDs or tenants.
- Prometheus and Alertmanager are reachable only on the staff listener (`prometheus.`, `alerts.`), behind basic auth with a bcrypt hash from the env file, over an internal `ops` network shared only with the edge. They get no route out.
- Alertmanager sends alerts and the Watchdog heartbeat through the egress proxy; their hosts must be allowlisted. The webhook URLs sit in a 0700 tmpfs inside the container, not in the rendered config.
- The blackbox exporter keeps certificate checks on. Locally it trusts Caddy's local CA through the public root certificate only (`make local-ca`); it never mounts Caddy's data volume, which holds the CA's private keys.
- node-exporter reads the host's root filesystem read-only and shares the host PID namespace, so it sees host process counts. It runs without capabilities and as `nobody`.
- `/readyz` stays internal. External uptime checks use public pages and the heartbeat.

## Sealing-key rotation (slice 4)

- `sealing.New` takes previous keys that open values but never seal. Config refuses a previous key without a current one, equal to it, shorter than 32 characters, or a local development value outside local environments. Errors never echo keys (tested).
- Migration 00039 lets `pp_worker` update `webhook_endpoints.secret_sealed` and `store_connections.credential_sealed` and nothing else, and adds no policy: each rewrite runs in the row's own tenant context (`inTenant`), so the existing tenant policies limit it to that organization. The worker could already read both columns for every organization and open them, so it gains no new secret; it gains the ability to replace a sealed value. `TestSealingKeyRotation` checks that it still cannot change a webhook URL or a credential hint.
- The re-seal is optimistic (`WHERE ... AND sealed = old`), so a customer rotating a secret at the same moment wins. Values that open under no key are counted and fail the job; nothing is overwritten.
- `IDP_TOKEN_KEY` rotates by previous key alone; tokens re-seal as they are used, and sessions last at most 12 hours. Its previous key gets the same config checks as the other two.
- The reseal worker is always registered and only scheduled while rotating, so a run still queued when the previous key is removed finishes as a no-op.

## Worker crashes

River now retries a job left running after 5 minutes instead of an hour. Every job is cancelled after River's one-minute timeout, so only a dead worker leaves a job running that long. River already retried every job up to 5 times after an error, so a rerun is not new; the change is only how soon one starts after a crash. Webhook deliveries were already at-least-once (ADR-0026).

## Load (slice 4)

`docs/ops/load.md` has the numbers. The load runs used random client addresses behind a trusted proxy, as a CDN would send them; they did not test the rate limits themselves, which the integration tests cover.

## Open

- No alert on the egress proxy being down or refusing requests.
- No Valkey exporter.
- The drills and load runs used a laptop VM, not a production host. Re-run both on the first real host before pilots.
- The heartbeat and Slack delivery paths were checked for config only (`amtool check-config`); no message was sent to a real service.
