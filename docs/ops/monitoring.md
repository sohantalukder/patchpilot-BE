# Runbook: metrics and alerts

P12 slice 3. Config: `infra/deploy/monitoring/`. Services: `prometheus`, `alertmanager`, `blackbox` and `node-exporter` in `infra/deploy/compose.yaml`.

## What is measured

Each Go binary serves `GET /metrics` on `METRICS_ADDR` (`:9464` in the unit), a listener separate from its main router. The edge routes nothing to it, and `make deploy-check` confirms `/metrics` answers 404 on every public host. Labels are route patterns and status classes, never paths, IDs or tenants.

| Metric | From | Meaning |
|---|---|---|
| `patchpilot_http_requests_total{service,route,method,code}` | every API | requests by route pattern and status class |
| `patchpilot_http_request_duration_seconds{service,route}` | every API | latency histogram |
| `patchpilot_db_pool_*` | every binary | pgx pool size, in use, waits |
| `patchpilot_jobs{state}` | worker | River jobs per state (available, retryable, discarded, ...) |
| `patchpilot_jobs_discarded_last_hour` | worker | jobs that gave up after every retry in the last hour |
| `patchpilot_backup_last_success_timestamp_seconds` | worker, from `ops.backup_runs` | when the last backup finished |
| `patchpilot_ratelimit_fallback_total` | delivery-api, ingest-api | rate-limit checks answered locally because Valkey failed |
| `patchpilot_monitor_records_total{result}` | ingest-api | monitor records by result: accepted, duplicate, invalid, refused |
| `patchpilot_monitor_partition_days_ahead{table}` | ingest-api, from the system catalogs | days ahead of today (UTC) the newest day partition covers; -1 when there is none |
| `up`, `probe_success`, `probe_ssl_earliest_cert_expiry` | Prometheus, blackbox | scrape health, `/readyz` from inside the unit, public hosts through the edge |
| `node_*` | node-exporter | host disk and memory |

The delivery API has no response cache, so there is no cache metric. Valkey has no exporter: when it fails, the delivery API counts fallbacks and the other APIs answer 503 on rate-limited calls, which the error-rate alert catches.

## Alerts

Rules are in `infra/deploy/monitoring/rules.yml`. Thresholds are starting points for one host and few customers; change them after a month of real traffic.

| Alert | Fires when | First check |
|---|---|---|
| Watchdog | always | nothing: it feeds the external heartbeat |
| ServiceDown | a binary's metrics listener is unreachable for 2 min | `docker compose ps`, the service's logs |
| ServiceNotReady | an API's `/readyz` fails for 2 min | Postgres (runbook, "Health") |
| PublicEndpointDown | a public host fails through the edge for 3 min | edge logs, certificates, the upstream service |
| CertificateExpiresSoon | a public certificate expires within 14 days | Caddy renews at 30 days, so renewal is failing: edge logs, DNS, port 80 |
| HighErrorRate | over 5% of a service's requests are 5xx for 5 min | the service's logs by request ID |
| SlowRequests | p95 latency over 2 s for 10 min | DB pool, host CPU, a slow route in the histogram |
| RateLimiterFallback | the delivery API fell back to local limits in the last 5 min | Valkey container and memory |
| DatabasePoolExhausted | a service uses every pool connection for 5 min | slow queries, `pg_stat_activity` |
| JobBacklog | over 500 jobs waiting for 15 min | worker logs, staff console Jobs |
| JobsFailing | a job was discarded in the last hour | staff console Jobs, the job's last error |
| DiskFilling | under 15% of the root disk free | `docker system df`, Prometheus data (2 GB cap), Postgres size |
| MemoryLow | under 10% of memory available for 10 min | `docker stats` |
| BackupMissing | no successful backup in 26 hours | `systemctl status patchpilot-backup`, `docs/ops/backup.md` |
| MonitorPartitionsLow | a monitoring table has day partitions for fewer than 3 days ahead, or ingest-api reports none, for 1 h | `make partitions`, `systemctl status patchpilot-partitions` (runbook, "Monitoring partitions") |

## Where alerts go

Set in the env file (`production.env.example`, "Monitoring"):

- `ALERT_SLACK_WEBHOOK_URL`: every alert, firing and resolved, to a Slack-compatible incoming webhook.
- `ALERT_HEARTBEAT_URL`: the Watchdog alert, once a minute, to an external heartbeat monitor (any service that alarms when pings stop, for example a dead man's switch check with a 5 minute grace). This is the uptime check from outside: if the host, Docker, Prometheus or Alertmanager dies, the pings stop. Point the same service, or a second one, at `https://updates.<domain>/openapi.yaml` and `https://app.<domain>/` to catch DNS and network failures between customers and the host.

Both requests leave through the egress proxy, so add their hosts to the allowlist (runbook, "Adding an egress allowlist entry"). Without them, alerts are only visible in Alertmanager.

`/readyz` stays internal (ingress map): the public uptime checks use pages that reveal nothing about the database.

## Looking at it

Prometheus and Alertmanager are on the staff listener only, behind basic auth (`OPS_USER`, `OPS_PASSWORD_HASH`):

- `https://prometheus.<domain>:<ADMIN_PORT>` for graphs, targets (Status, Targets) and rules.
- `https://alerts.<domain>:<ADMIN_PORT>` for firing alerts and silences.

Reach them the same way as the staff console: an SSH tunnel to the host's loopback staff port, with the hosts pointed at 127.0.0.1. Locally: `https://prometheus.localhost:8444`, user `ops`, password `ops-local-dev-only`.

Prometheus keeps 15 days or 2 GB, whichever comes first.

## Local check

After `make deploy-up` and `make local-ca`, wait one scrape (30 s) and run `make deploy-check`. Its monitoring section checks that the ops hosts need the password and are absent from the public port, that `/metrics` is not public, that public-web can't reach Prometheus, that all 13 targets are up and every probe succeeds, that the 14 rules loaded, and that Alertmanager holds the Watchdog alert from Prometheus.

## Limits

- One Prometheus on the same host it watches. A dead host is only noticed through the heartbeat.
- No log-based alerts (egress proxy denials, security events); logs stay in the database and container logs (R16).
- Any service on the backend network can read Prometheus; they already hold database credentials, so this adds little.
- The metrics listener binds every interface of its container, so services on the edge network could scrape it. The edge never routes to it.
