# ADR-0006: Artifact storage, jobs, cache and analytics

Status: Accepted 2026-12-23 (P0 gate approved by founder)
Date: 2026-12-23

## Decision

1. Artifacts: Cloudflare R2 through its S3-compatible API (AWS SDK for Go v2). Two private buckets per environment: `staging` (upload target, short lifecycle) and `verified` (immutable). Object key `org/{orgId}/sha256/{digest}`. Dedup is per tenant only, so one tenant can't learn that another tenant uploaded the same bytes. Separate credentials: customer-api can only create presigned PUTs to staging; the worker reads staging and writes verified; delivery-api can only presign GETs on verified. No bucket listing, no public writes.
2. Upload flow: intent (quota and size check first) → presigned PUT with exact content length, 15-minute expiry → complete → worker streams the object, hashes it with a byte limit, validates format and archive, copies to verified, records the artifact as verified. Verified artifacts are never overwritten.
3. Downloads: `download-ticket` returns a presigned GET valid for at most 15 minutes. A ticket proves nothing about content; the device verifies hashes and signatures (ADR-0005). An immutable CDN cache in front of verified objects is a later optimization after measured need.
4. Local storage emulator: SeaweedFS (Apache-2.0), chosen by the founder on 2026-12-23. It joins the compose stack when P4 needs it. An isolated R2 test bucket is an option only with founder approval because it is a cloud account.
5. Jobs: River on PostgreSQL. River's transactional insert (`InsertTx`) is the outbox: a state change and the job that follows it commit in one transaction. Jobs are at-least-once, so handlers are idempotent and keyed by a business ID. Retries are capped, dead letters are visible to operations staff, and nothing runs arbitrary code.
6. Cache and rate limits: Redis protocol via go-redis. Redis is never the source of truth for security, billing or authorization. If Redis is down, write endpoints and login fail closed on rate limiting; delivery checks fall back to an in-process limiter with lower limits. Local image is Valkey (BSD-3, chosen 2026-12-23); go-redis works with both Valkey and managed Redis. Local containers run under Colima (MIT), chosen 2026-12-23.
7. Analytics: raw events in PostgreSQL with a unique event UUID, rolled up into `daily_metrics` by a worker with checkpoints. ClickHouse only after measured need. Partition events only after measured need.

## Consequences

- R2 egress is published as free, but storage, Class A/B operations and Workers still cost money; the pilot cost model uses provider measurements.
- Presigned URLs depend on R2's S3 compatibility for conditional and length-bound uploads; P4 verifies this against R2's docs and a test bucket (with approval).

## Amendment 2026-12-29: monitoring tables are partitioned from the start (ADR-0036)

Point 7's rule, partition events only after measured need, still holds for device events. The app monitoring tables of ADR-0036 are partitioned by retention class and day from their first migration, because dropping partitions is how their retention works.
