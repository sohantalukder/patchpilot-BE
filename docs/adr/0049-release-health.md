# ADR-0049: Release health

Status: accepted for review, 2027-01-01. Phase S2 of `docs/plans/sentry-parity.md` (was B3). Layout preview: the "Releases (S2)" and "Release health (S2)" frames on the Stability preview canvas. The founder chose the three recommendations below on 2027-01-01.

## Context

Sentry shows, per release: crash-free sessions and users, adoption, a stage, how sessions ended, session length and the issues a release brought. PatchPilot stores one row per session for 8 days (monitor-v1 "Session"), with a status that only moves up (started, ok, abnormal, crashed), its duration and its app version, build, OTA update and channel. Nothing lasts longer than 8 days, and nothing marks a session that had a handled error.

## Decision

1. **Errored sessions.** When a batch carries an error, ingest marks that error's session `errored` in the same transaction, for every error, not only the events the worker keeps. A session's health is crashed, else abnormal, else errored, else healthy. A session that never sends an end counts as healthy, as the spec says.
2. **Daily counters for 90 days.** `app_release_days` holds, per UTC day, app version, platform, channel and OTA update: sessions, errored, abnormal and crashed, and a histogram of session lengths. `app_release_installations` holds one row per installation per day, app version, platform and channel, with whether any of its sessions crashed, so crash-free installations over any period are exact. Both keep 90 days.
3. **Only real sessions count.** Sessions from verified installations, not from debug builds.
4. **Recomputed, not added to.** Ingest marks each (app, day) it touches dirty, as telemetry does (ADR-0017 §5). The worker claims dirty days and recomputes each from the session rows, so a session that moves from started to crashed is counted once, as crashed. Only the last 8 days are recomputed; older days are final. Deleting an installation's data deletes its installation rows and queues its days: days within the last 8 are recounted without its sessions, and older totals stay, as issue counts do.
5. **Adoption and stage.** Adoption is a release's share of the last 24 hours' sessions, read from the session rows. A release is adopted at 10% or more; replaced when it's under 10% and a newer version (compared number by number by `app_version_key()`) is adopted; otherwise low adoption.
6. **Session length** is the median and 90th percentile read from the histogram, interpolated within its bucket. It is an estimate and is labelled so.
7. **New issues in a release** are issues whose first app version is that release.
8. **Where it shows:** a Releases tab in Stability lists releases for a period (1 to 90 days) by platform and channel; a release's page shows its totals, a daily crash-free chart against a release to compare with, how sessions ended, the split by OTA update and its new issues. Members who read monitoring see it; the store release isn't linked, as store data needs `store.read`.

## Options not taken

- Keeping only daily distinct counts of installations: smaller, but crash-free installations over more than a day would be an estimate. The founder chose exact.
- Showing only the 8 days of session rows: no history for a release older than a week.
- Adding to the counters as records arrive: a session's status changes after it starts, and a recompute is simpler to get right.

## Consequences

- About one row per active installation per day for 90 days: roughly 1 GB for an app with 100,000 daily installations.
- Health lags ingest by the worker's cycle, a minute at most.
- A day's figures can change for 8 days as late session ends arrive.
