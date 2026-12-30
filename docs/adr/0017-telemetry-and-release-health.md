# ADR-0017: Device events, rollups and release health (P7)

Status: Proposed 2026-12-25, for the P7 gate review. Builds on ADR-0006 §7 (raw events in PostgreSQL, worker rollups) and ADR-0007 §6 (telemetry privacy).
Date: 2026-12-25

## Context

After P6 a device can download, run and fall back from a signed update, but nobody can see that happen. The dashboard shows deployments, not adoption. The founder asked on 2026-12-25 for real usage charts (active installations, installations per update, platform split) right after the P6 gate. The plan's P7 also asks for release health, guardrails that can stop a rollout, and aggregate-only staff views.

## Decision

1. **Events come from the SDK, on the delivery API.** `POST /v1/events` on delivery-api (public, like `/v1/check`). A batch names org, app, platform, runtime and channel once, plus the installation ID, and carries at most 100 events in at most 64 KiB. Each event has a device-made UUID, a type, a Unix time in seconds, and, for update events, the update ID. Types:
   - `session_start`: a cold start, with the update it runs (none means the embedded bundle);
   - `update_downloaded`, `update_download_failed` (with an error code);
   - `update_started`: the first start of a downloaded update;
   - `update_healthy`: the update was promoted after `markHealthy` and the stability window;
   - `update_rolled_back`: the SDK set the update aside (error code `unhealthy` or `files_changed`).
   Error codes come from a fixed list. There is no free text, stack trace, device model, IP address or user data in an event. The server stores no client address.
2. **Validation and limits.** Strict JSON, unknown fields refused, same ID patterns as the check. The server accepts a batch only when the runtime belongs to that app and platform in that organization (else 202 with zero accepted, so a probe learns nothing). Events naming an update that isn't the app's signed update are dropped. Device times ahead of the receive time are clamped to it; events older than 7 days are dropped. Received time is stored too. Limits: 600 requests a minute per client address and 10 batches a minute per installation (Valkey, in-process fallback as for the check).
3. **Deduplication.** The primary key is (org, app, event ID), inserted with `ON CONFLICT DO NOTHING`, so a retried batch never counts twice. An event ID collision can only affect the same app.
4. **Consent.** The SDK sends events only when the embedded config says `telemetry: true` (`patchpilot embed --telemetry` writes it; without the flag, or with the field missing, it is off) and the app hasn't turned it off at run time with `setTelemetryEnabled(false)`, which also deletes queued events. The queue on the device holds at most 200 events and drops the oldest. Batches go out after an update check, in the same background call, so telemetry adds no network moment of its own.
5. **Rollups with a dirty-day checkpoint.** Ingest marks (org, app, day) dirty in `telemetry_dirty_days` in the same transaction as the events. A worker job every minute claims dirty rows with `FOR UPDATE SKIP LOCKED`, recomputes that app-day from raw events inside the tenant context, and deletes the row in the same transaction. Late events mark their old day dirty again, so a recompute is always from the raw data and idempotent. Rollups:
   - `telemetry_daily_installs` (app, day, platform, update or embedded): each installation counted once a day, under the update its last `session_start` that day ran. The rows of one day add up to that day's active installations.
   - `telemetry_daily_funnel` (app, update, day, platform): distinct installations per stage per day.
   - `telemetry_app_status` (app): when the app was last recomputed, shown as staleness.
6. **What the numbers mean.** Counts are installations (a random app-scoped ID that changes on reinstall), not people. Daily rows are not summed into "active installations over 30 days". Update funnel totals add days together, so an installation that reports the same stage on two days counts twice; the SDK sends each stage once per update, so this only happens for failed downloads, which the dashboard labels as reports. Rates show only from 500 started installations (plan §9 pilot value); below that the dashboard says "not enough data".
7. **Read API.** `customer.v1.Analytics` (Connect RPC, customer API, any member of the org): `GetAppUsage` (one app, 1 to 90 days, daily points by platform and update) and `GetUpdateHealth` (one update: funnel totals and a daily series by platform). Both return the last recompute time. Reads come only from rollups.
8. **Guardrails pause, never roll back.** A deployment can carry a guardrail: a maximum rollback rate (basis points) and a minimum number of started installations (at least 100, default 500). Setting it needs the deployment-manage role and is audited. After recomputing an app, the worker checks that app's active deployments with a guardrail: if started installations for the update since the deployment's first published step reach the minimum and rolled-back/started is above the maximum, it pauses the deployment and writes a system audit event. Pause already exists (ADR-0015 §5): nothing on devices is undone and no document is signed. Rollback stays a human, signed action. Alerts (email, Slack, webhooks) are out of P7.
9. **Retention and deletion.** Raw events are deleted 90 days after receipt by a daily worker job. A row-level policy lets `pp_worker` delete only rows older than that, in any tenant. Rollups hold no installation IDs and are kept. A customer can delete one installation's raw events (`DeleteInstallationData`, owner or admin, audited); the affected days are marked dirty and recomputed. Tier-based retention waits for P8.
10. **Staff see platform totals only.** The worker writes `telemetry_platform_daily` (day, active installations, reporting apps, reporting organizations), with no tenant IDs. The staff API can read only that table. It has no grant on events or per-app rollups.
11. **Roles.** `pp_delivery_api`: INSERT on events and dirty days, SELECT on what validation needs. `pp_worker`: read events, write rollups, pause guarded deployments, insert system audit events, claim dirty days in every tenant (dedicated policy), delete expired events (dedicated policy), read every tenant's daily installs only to write the platform totals. `pp_customer_api`: read rollups, delete one installation's events, set guardrails. `pp_admin_api`: read `telemetry_platform_daily`.

## Consequences

- A busy app writes one row per event into PostgreSQL. Partitioning or ClickHouse waits for measured need (ADR-0006 §7); the P7 load test records where it stands.
- The dashboard shows yesterday and today with up to a minute of rollup delay plus the device's own reporting delay (events go out after a check). The staleness timestamp makes this visible.
- Health depends on opt-in telemetry from devices that can lie. Events steer charts and pauses only, never billing (P8) and never anything that widens a rollout.
- A worker that can read every tenant's daily installs is a wider grant than before; it is limited to that table and to SELECT.

## Amendment 2026-12-26 (P12): Insights tab, slice 1

Founder-approved insights plan, slice 1. `GetAppUsage` now reads up to 730 days, still clipped to the plan's analytics window, so the console can show 12 months and compare with the period before. A new `GetAppInsights` returns two things over the same window. Delivery is every update's funnel added up per day and platform, read from `telemetry_daily_funnel`. Installations per runtime come from a new `telemetry_daily_runtimes` rollup (migration 00034), each installation counted once a day under the runtime of its last session that day, and labelled with the runtime's React Native version and the store versions built on it. The rollup holds no installation IDs. The migration marks every day still in the 90-day raw window dirty, so the worker fills those days; older days have no runtime breakdown.

## Amendment 2026-12-26 (P12): failed devices, insights slice 2

Each update's page lists the installations that have trouble with it. A view, `update_device_status` (migration 00035), works out each installation's state for each update from its raw events. It has `security_invoker` set, so tenant RLS on `device_events` still applies. The states are: downloads that keep failing with no success (`download.<error>`), a rollback (`rollback.<error>`), downloaded more than 7 days ago and never started (`stuck.not_started`), or first started more than a day ago and neither confirmed nor rolled back (`stuck.unconfirmed`). customer-api now reads whole raw events in its tenant. Before, it could read only the columns its deletion needed. That is a wider grant, still per organization.

Three calls are open to any member. `GetUpdateProblems` counts installations per state. `ListProblemDevices` is paged, can filter by state or family, and searches by the start of an installation ID (escaped for LIKE). `GetInstallationTimeline` returns at most 500 events. All three cover installations seen within the plan's window, capped at the 90-day raw retention. The console shows installation IDs shortened, with a copy button, only in these views (founder decision 2026-12-26). The CSV export carries full IDs and defuses spreadsheet formulas. The timeline dialog gives owners and admins the existing deletion of an installation's data.

## Amendment 2026-12-27 (P12): weekly, monthly and new installations, insights slice 4

Daily counts can't be added into weekly or monthly ones, because one installation counts on many days. The worker now keeps `telemetry_daily_reach` (migration 00036). For each app and UTC day it holds the distinct installations that started the app in the 7 and 28 days ending that day, and the installations new that day. A recompute of day D refreshes D and the 27 days after it, because D's sessions count toward each of their windows. Days whose 28-day window reaches past the raw events still kept (the last 55 days are safe) keep their totals.

New installations come from `telemetry_installations`, which stores a SHA-256 of each installation ID with the first day it reported (founder decision 2026-12-26). It is kept as long as the app and deleted with the installation's data. Installation IDs are random, so the hash can't be turned back into the ID, but it is still per-installation data, classified Confidential. Installations already reporting when the migration ran got first day `-infinity`, so they never count as new; new installations are exact from 2026-12-27.

## Amendment 2026-12-27 (P12): best time to release, insights slice 5

The worker counts app starts per app, UTC day and UTC hour in `telemetry_hourly_sessions` (migration 00037), recomputed with the other rollups and deleted after 8 weeks by the retention job, through a delete policy limited to rows that old. `GetAppInsights.hours` returns the last 28 days, or the plan's window if shorter, whatever period was asked for. The console adds them up per weekday and hour in the viewer's own time zone and names the quietest and busiest hours, so a team can roll out when the fewest people use the app. The rows hold counts only, no installation IDs.

## Amendment 2026-12-27 (P12): OS and SDK version in event batches, insights slice 6

An event batch may carry `osVersion`, the OS major and minor version with no patch level (`^[0-9]{1,3}(\.[0-9]{1,3})?$`), and `sdkVersion`, a semantic version (founder decision 2026-12-26). Both are optional, so older SDKs keep working. A batch with a malformed value is refused like any other malformed batch. They are stored on each event (`device_events.os_version`, `sdk_version`, migration 00038) and kept 90 days with it. `update_device_status` returns the latest of each per installation, and the failed-devices list, its CSV and the installation timeline show them.

Only the React Native SDK sends events; the data SDKs don't. Its 0.2.0 sets both fields from its native modules: on Android `Build.VERSION.RELEASE`, on iOS `ProcessInfo.operatingSystemVersion`, both cut to major.minor in the shared core. Device model, IP address and free text stay out, because together with an OS version they could single out a person. Deploy order: the server first (it accepts the new fields), then SDK 0.2.0. An older server refuses 0.2.0's batches as unknown fields, and the SDK drops a refused batch.

## Amendment 2026-12-28: app monitoring is a separate channel (ADR-0036)

Point 1 stands for `/v1/events`: no free text, stack trace, device model or IP address, and no client address stored. Logs, errors and crashes go to a separate ingest service and their own tables under ADR-0036, where the device model and full OS version are sent and the client address and a place can be stored when the customer turns those options on. No rollup, guardrail or ledger described here reads those tables, except the crash-free guardrail ADR-0036 plans for M4.

## Amendment 2026-12-30: daily totals by OS, SDK, channel and failure reason (insights completion, slice B)

What event batches already carry is now rolled up so the console can chart it past the 90-day raw window. No new data is collected. Migration 00041 adds `telemetry_daily_dimensions` (installations per day, platform and OS version, SDK version or channel, each installation once a day under its last session's value, `''` when the device did not say) and `telemetry_daily_errors` (installations per day, platform and failed-download or rollback reason). Both hold counts only, no installation IDs, and are kept like the other daily rollups. The worker recomputes them with each dirty day; the migration marks the days the raw events still cover. `GetAppInsights` returns them as `dimensions` and `errors`. Retention is unchanged.

## Amendment 2026-12-30: country of each event batch (founder decision)

Point 1 said the server stores no client address. It still stores none. The founder decided on 2026-12-30 that apps record the country their devices report from, on by default:

- delivery-api looks the batch's client address (the same one the rate limits use, `TRUSTED_PROXIES` rules) up in a local DB-IP Country Lite file (`GEOIP_COUNTRY_FILE`, CC BY 4.0, refreshed monthly by the operator; no hosted lookup, no call out). Private and loopback addresses have no country. The address stays in memory for the request and is not logged (ADR-0022 unchanged).
- Only the ISO 3166-1 alpha-2 code is stored, on `device_events.country` (migration 00042), next to the installation ID for the raw window of 90 days, then only in `telemetry_daily_dimensions` as counts per country.
- `apps.record_country` (default true) lets owners and admins turn it off (`SetAppCountry`, audited as `app.country_on` / `app.country_off`); ingest then stores no country. Days already stored keep theirs until the raw events expire and are kept in the daily counts.
- Without the file, nothing is recorded and delivery-api logs that at start.
- The console credits DB-IP wherever it shows countries. Customers must declare approximate or coarse location in their store privacy labels (Apple "Coarse Location", Play "Approximate location"); the SDK docs say so.

Rejected: rounding small counts (the customer already sees each installation in failed devices), city-level data, and storing the address.
