# ADR-0053: Custom metrics from the app

Status: accepted for review, 2027-01-01. Phase S8 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01. Explore (U6, ADR-0046) and dashboards (U7, ADR-0047) already cover the rest of S8.

## Decision

1. **Record.** A new record kind `metric`: `{ "name", "type", "value", "unit", "tags" }`. `name` is 1 to 128 characters of letters, digits, `.`, `_` and `-`, starting with a letter. `type` is `counter` (a count to add, from 0 to 1e9), `distribution` (one measured value) or `gauge` (the current level). `value` is a finite number from -1e15 to 1e15. `unit` is optional: `none`, `ms`, `s`, `byte`, `kb`, `mb`, `percent` or `count`. `tags` are at most 10, with the keys and values errors take. Anything else makes the record invalid.
2. **SDKs.** `increment(name, value = 1, tags)`, `distribution(name, value, unit, tags)` and `gauge(name, value, unit, tags)` in the Kotlin and Swift cores and the Flutter and React Native wrappers. Each call is one record. A core sends at most 120 metric records a minute and counts the rest in `dropped.rateLimited`. Metrics need consent like logs do.
3. **Storage.** `app_metrics` is partitioned and protected like spans (retention by the app's plan, day partitions, tenant, purge and app-live policies), holds the session's release, build, channel, platform, device and installation, and is deleted with an installation's data. Metrics are refused, like spans, once the app's records of the day reach 40% of its ingest cap.
4. **Explore.** A `metrics` dataset: filter by `name:`, `type:`, `unit:`, release, build, channel, device, OS, platform and any tag by its own key (`plan:pro`), as errors do; group by name, type, unit, those fields and `tag:<key>`; measure `count`, `installations`, `sum`, `avg`, `min`, `max`, `p50`, `p95` and `last` (a gauge's newest value per bucket). Dashboards take metrics widgets through the same spec, and number monitors (ADR-0048) can watch a metric measure. The console offers the app's metric names, newest first, at most 200, from the last 30 days.

## Options not taken

- Aggregating on the device: fewer records, but each SDK would need the same bucketing and flush logic; raw records reuse the batch path and the server aggregates in queries.
- Sets (unique counts of a value): `installations` covers the common case (users per metric).

## Consequences

- An app that sends many metrics uses its ingest cap faster; the 120-a-minute device cap bounds one installation.
