# Data retention (draft)

DRAFT for legal review. Not legal advice. Not in force.

Last checked: 2026-12-28, and the app monitoring rows 2027-01-02, against the worker jobs, the SQL queries and the ADRs cited in each row. A period is listed only where code enforces it. "No window" means nothing deletes the data today.

## Periods enforced in code

| Data | Kept for | Enforced by |
|---|---|---|
| Raw device events (`device_events`: installation ID, platform, runtime, channel, OS major.minor, SDK version, event type and time) | 90 days after receipt | Daily `telemetry_retention` job, `EventRetention` in `internal/worker/telemetry.go`, `DeleteExpiredEvents` in `db/queries/worker.sql`, and a `pp_worker` delete policy in migration 00011 (ADR-0017 §9) |
| Hourly app-start counts (`telemetry_hourly_sessions`, counts only) | 56 days (8 weeks) | `DeleteOldHours` in `db/queries/worker.sql`, run by the same job (ADR-0017 amendment) |
| Request logs and app logs (`ops.request_logs`, `ops.app_logs`), from customer-api and admin-api | 14 days | Daily `ops_retention` job, `internal/worker/ops.go`, `db/queries/worker.sql` (ADR-0022 §8) |
| Crash reports (`ops.crashes`), including browser error reports from the web apps | 90 days | Same job (ADR-0022 §8) |
| Webhook events with their webhook and email alert deliveries | 45 days | Daily `webhook_retention` job, `internal/worker/webhooks.go`, `db/queries/webhooks_worker.sql` (ADR-0026) |
| Database backups | 30 days (`BACKUP_KEEP_DAYS`) | Backup job (ADR-0032 §5, `docs/ops/backup.md`) |
| Sign-in flows | 5 to 10 minutes, deleted on the next sign-in | `db/queries/auth.sql`, `db/queries/staff.sql` |
| Pending sign-ins waiting for an emailed code | 15 minutes | `auth.pending_logins`, ADR-0003 3b |
| Sessions | 12 hours (customer) or 8 hours (staff) at most; revoked rows stay for audit | `docs/security/data-classification.md` |
| Approval requests for deployments and store actions | 7 days, then unusable (rows stay) | ADR-0015, ADR-0031 |
| Rate-limit counters (keyed by a SHA-256 of the client address or token) | Twice the limit's window | `internal/platform/ratelimit/ratelimit.go` (Valkey key expiry) |
| Staged uploads of abandoned upload intents | Until the expiry job deletes them | ADR-0013; a bucket lifecycle rule on R2 is planned as a backstop |
| Monitoring logs, spans, metrics and profiles | The plan's days, at most 90 (Free 7, Starter 30, Pro and Business 90), by partition | Migration 00046 `retention_days`, `migrate partitions` (ADR-0044, ADR-0045, ADR-0053, ADR-0058) |
| Monitoring session rows | 8 days | Monitor worker (ADR-0049) |
| Release health counters, affected installations, hourly issue counts | 90 days | Monitor worker (ADR-0041, ADR-0049) |
| Screenshots, frames and app attachments | 14 days, with a 15-day bucket rule as a backstop | Monitor worker (ADR-0036 A4 and A5, ADR-0051) |
| Session replays | 14 days | Monitor worker (ADR-0056) |
| User feedback | 90 days | `expireFeedback` in the monitor worker (ADR-0057) |
| Monitor firings | 90 days | Monitor worker (ADR-0048) |
| Monitoring records waiting for consent on a device | 7 days | The SDK cores (`docs/spec/monitor-v1.md`, "Consent") |

## What the dashboard shows versus what is stored

Plans limit how far back usage and release health reads go: Free 7 days, Starter 30, Pro 90, Business 365 (`plans.retention_days`, migration 00012, ADR-0019 §4). This limits what the console returns. It does not delete data. Raw events still follow the 90-day window above, and daily rollups are kept.

## Kept with no deletion window

| Data | Why it matters | Source |
|---|---|---|
| Daily telemetry rollups (`telemetry_daily_*`, `telemetry_daily_reach`) | Counts only, no installation IDs | ADR-0017 §9 |
| `telemetry_installations` (SHA-256 of each installation ID and its first day) | Per-installation data. Deleted with an installation's data or with the app; kept otherwise | ADR-0017 amendment |
| Audit events (`audit_events`, `auth.events`, `staff.audit_events`) | IDs and outcomes only | `docs/security/data-classification.md` |
| Accounts (`auth.identities`: issuer, subject, email, name, username) | No account deletion is built | TBD |
| Organizations, members, apps, releases, updates, deployments, data schemas and revisions | Until an owner deletes the organization, then 30 days (restorable) before the daily `organization_purge` job removes every row and stored file; one record (ID, name, who, when) is kept in `organization_deletions`. Owners can export first (ADR-0025) An owner can also delete one app: 30 days (restorable), then the daily `app_purge` job removes its rows and the stored files no other app uses; its billing usage rows stay | ADR-0038, migration 00043; ADR-0040, migration 00045 |
| Verified artifacts (bundles and resource files) | Immutable by design; also copied to the backup bucket and never deleted there | ADR-0006, ADR-0032 §5 |
| Support tickets, messages and attachments | No window | ADR-0023 |
| Store connections, releases and action requests | Kept for the life of the app | ADR-0031 §8 |
| Paddle webhook payloads (`billing_events.payload`, full JSON), subscriptions, transactions | No window. Payloads may hold Paddle customer and address details | migration 00012, ADR-0019 |
| Usage ledger | Billing record | ADR-0019 |

## Deletion people can ask for today

- An organization owner or admin can delete one installation's raw events and its hash (`DeleteInstallationData`, audited). The affected days are recomputed.
- A member can be removed from an organization. Their identity row stays.
- An owner can export the organization's data (ADR-0025).

## Open for legal review

- Whether 90 days of raw device events, 14 days of request logs and 90 days of crash reports match what the privacy notice will say.
- Account deletion, organization deletion and how backups taken before a deletion are handled (backups keep 30 days of database copies; artifacts in the backup bucket are never deleted).
- A window for support tickets, store rows and Paddle webhook payloads.
- Whether audit events need a maximum age.
