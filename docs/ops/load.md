# Runbook: load runs

P12 slice 4, risk R14. Scripts: `tests/load/` (`make load`). Results are written to `bin/load/` (not committed); `python3 bin/load/summary.py bin/load/*.json` prints the table below.

## How it runs

`tests/load/run.sh` copies the dev database to a scratch database, starts the `delivery-api:unit` and `customer-api:unit` images against it with the unit's limits (1 CPU, 256 MiB, read-only root, no capabilities), runs k6 from a container on the same network, then removes the containers and drops the scratch database. The dev database is never written to.

- Update checks: 50 live code deployment steps from the dev data (10% rollouts), each request from a random installation, so about one in ten gets an update with signed download URLs.
- Event batches: 5 `session_start` events each, with OS and SDK version, to the same targets. Every accepted event is a row in `device_events`.
- Customer API: `GET /v1/apps` with an `apps:read` API token minted in the scratch copy, as the CLI calls it.
- Each request carries a random `X-Forwarded-For` address from a trusted proxy subnet, as a CDN would send it, so no per-address limit applies. Rate limits are covered by the integration tests, not here.
- Each rate is a 30 s constant-arrival-rate stage. Thresholds: p95 under 1 s, under 1% failed.

Rates: `DELIVERY_RATES=400,800,1600 CUSTOMER_RATES=100,200,400 make load` (defaults 100,200,400 and 50,100,200).

## Results, 2026-12-28

Apple M4 laptop, Colima VM with 4 CPUs and 6 GB. Postgres, Valkey, k6 and the API share those 4 CPUs; each API container is capped at 1.

| Stage (requests/s) | Requests | Failed | Median | p95 | p99 | Max |
|---|---|---|---|---|---|---|
| Update check 400 | 12,001 | 0% | 0.8 ms | 1.8 ms | 8.3 ms | 74 ms |
| Update check 800 | 24,001 | 0% | 0.6 ms | 0.8 ms | 1.4 ms | 12 ms |
| Update check 1,600 | 48,001 | 0% | 0.6 ms | 3.0 ms | 130 ms | 341 ms |
| Event batch 400 | 12,001 | 0% | 1.0 ms | 1.4 ms | 3.5 ms | 31 ms |
| Event batch 800 | 24,001 | 0% | 0.8 ms | 1.2 ms | 4.4 ms | 24 ms |
| Event batch 1,600 | 48,002 | 0% | 0.8 ms | 8.3 ms | 27 ms | 70 ms |
| Customer API 100 | 3,001 | 0% | 2.9 ms | 4.4 ms | 5.8 ms | 24 ms |
| Customer API 200 | 6,001 | 0% | 2.0 ms | 3.2 ms | 4.0 ms | 12 ms |
| Customer API 400 | 12,001 | 0% | 1.0 ms | 1.4 ms | 3.0 ms | 29 ms |

No iterations were dropped, no container restarted or ran out of memory. 420,020 device events were stored during the delivery stages. Memory after the runs: delivery-api 118 MiB, customer-api 45 MiB, of 256 MiB each.

## What the numbers mean

- One delivery-api with 1 CPU served 1,600 update checks and 1,600 event batches (8,000 events) a second with no errors. At 1,600 checks a second the p99 rose to 130 ms, the first sign of saturation. Plan on about 800 checks a second per CPU with room to spare.
- An app whose devices check at start and every few hours makes far fewer than one request per device per minute, so 800 a second is roughly hundreds of thousands of active installations. That estimate depends on how often apps check; measure it in the pilot.
- Event ingest writes a row per event. At 8,000 events a second the table grows by about 700 million rows a day; the 90-day retention and the 64 KiB batch cap keep a pilot far below that, but R14 (one Postgres table for telemetry) still applies at scale.
- Every check and API call reads Postgres. There is no cache, so a hold or withdrawal applies to the next check.

## Limits

- One laptop VM, warm caches, a small database (a few hundred apps). A production host with real network, TLS at the edge and a larger `device_events` table will be slower. Re-run on the first real host before pilots, with the edge in front.
- The edge (Caddy), TLS and the CDN were not in the path.
- k6 ran on the same VM as the services it loaded, so the highest stages partly measure k6's own CPU use.
- No soak test: each stage lasted 30 s.
