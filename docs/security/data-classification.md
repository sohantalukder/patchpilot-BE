# Data classification

ASVS 5.0 V14.1.1, V14.1.2 and V8.1.2. Written in P12 (2026-12-26) from the migrations in `db/migrations` and the slice security notes. Each table belongs to one level, and a level sets the rules for every column in it unless a field rule below says otherwise.

## Levels

| Level | Meaning | Encryption at rest | Who reads it | Logs | Retention |
|---|---|---|---|---|---|
| Secret | Lets someone act as a customer, a device or PatchPilot | Hashed (SHA-256) when only a match is needed; sealed (AES-256-GCM, `internal/platform/sealing`) when the server must use the value; never stored when it doesn't need to be | The service that uses it. No role reads a sealed column back except the job that uses it | Never logged; request and response bodies that carry one are kept out of the request log (`opslog` redaction) | Until revoked or replaced |
| Confidential | Customer business data and personal data | Disk and backup encryption of the host (see `docs/ops/backup.md`) | Members of the owning organization through RLS; staff only through narrow, audited views (ADR-0020) | IDs only in audit events; bodies redacted | Customer controlled, or the fixed windows below |
| Internal | Operational records with no customer content | Same as confidential | The owning service and the staff roles named in ADR-0022 | Normal | Fixed windows below |
| Public | Published on purpose | None needed | Anyone | Normal | Kept |

## Tables by level

| Level | Tables |
|---|---|
| Secret | `auth.sessions.token_hash`, `staff.sessions.token_hash`, `auth.login_flows`, `staff.login_flows` (PKCE verifier and nonce), `api_tokens.token_hash`, `invitations` (code hash), `webhook_endpoints.secret_sealed`, `store_connections.credential_sealed`, `auth.idp_refresh_tokens.sealed`, `auth.pending_logins.refresh_token_sealed`, `contact_requests.confirm_token_hash` |
| Confidential | `organizations`, `memberships`, `email_alert_subscriptions`, `email_alert_deliveries` (recipient address and organization name), `telemetry_installations` (SHA-256 of installation IDs with their first day), `device_events` (installation ID, platform, OS major.minor, SDK version, country code, event types and times), `invitations`, `auth.identities`, `staff.identities` (email, name), `apps`, `app_platforms`, `channels`, `runtimes`, `releases`, `updates`, `update_artifacts`, `artifacts`, `app_roots`, `deployment_targets`, `deployments`, `deployment_steps`, `deployment_holds`, `data_schemas`, `data_revisions`, `device_events`, `tickets`, `ticket_messages`, `ticket_attachments`, `ticket_reads`, `support_grants`, `webhook_endpoints` (URL), `webhook_events`, `webhook_deliveries`, `store_connections`, `store_releases`, `store_actions`, `subscriptions`, `usage_ledger`, `billing_events`, `billing_transactions`, `billing_adjustments`, `audit_events`, `auth.events`, `staff.audit_events`, `contact_requests` (name, email, message, HMAC of the client address), `contact_replies` |
| Internal | `ops.request_logs`, `ops.app_logs`, `ops.crashes` (redacted, may still hold emails in bodies), `telemetry_*` rollups, `river.*` job tables, `plans` |
| Public | Verified update artifacts once deployed (signed, served to any device that asks), the OpenAPI documents, the public site |

## Planned, not migrated: app monitoring (ADR-0036)

These tables don't exist yet. They are listed so the level is fixed before the first migration. None of them is in the nightly backup or the organization export.

| Level | Tables |
|---|---|
| Confidential | `app_log_records`, `app_error_events`, `app_error_inbox` (free text from the customer's app, hashed installation and user IDs, device details, and with the options on the client address and place), `app_sessions`, `app_issue_installations`, `app_session_installations` (hashed installation IDs), `app_error_attachments` (screen pictures), `app_symbol_files` (source maps and mappings), `app_issues` (titles taken from error text), `app_issue_hashes`, `app_monitoring_settings` |
| Internal | `app_issue_hourly`, `app_sessions_hourly`, `app_ingest_hourly` (counts only) |

Planned windows: records for the plan's retention days, 90 at most; session rows 8 days; attachments 14 days; symbol files as long as their build.

## Fixed retention windows

| Data | Window | Enforced by |
|---|---|---|
| `ops.request_logs`, `ops.app_logs` | 14 days | worker retention job (ADR-0022) |
| `ops.crashes` | 90 days | worker retention job (ADR-0022) |
| `device_events` (raw telemetry) | 90 days after receipt | worker retention job and a `pp_worker` delete policy (ADR-0017) |
| `webhook_events` with their webhook and email deliveries | 45 days | worker webhook retention job (ADR-0026) |
| Login flows | 5 to 10 minutes | deleted on each new sign-in, refused once expired |
| Sessions | 8 h (staff) or 12 h (customer) absolute; rows stay revoked for audit | `GetActiveSession` checks expiry in the database clock |
| Approval requests (deployments, store actions) | 7 days, then unusable | approval queries |
| Unconfirmed contact requests | 72 hours after they were sent | worker `contact_retention` job (ADR-0033) |
| Closed contact requests and their replies | 12 months after closing | worker `contact_retention` job (ADR-0033) |
| `contact_requests.ip_hash` | cleared after 30 days | worker `contact_retention` job (ADR-0033) |
| Contact confirmation tokens | 30 minutes, single use | `contact_confirm` function (ADR-0033) |
| Backups | see `docs/ops/backup.md` | backup job |

Audit events (`audit_events`, `auth.events`, `staff.audit_events`) have no deletion window. They hold IDs and outcomes only.

## Field-level rules (V8.1.2)

Rules that go beyond "members of the organization can read and write their organization's rows":

| Field or operation | Rule | Where it is enforced |
|---|---|---|
| `store_connections.credential_sealed` | Write-only. customer-api can insert and update it but has no SELECT on the column; only the worker opens it, to call the store | column grants in migration 00026; `docs/security/p10-1-store-adapters.md` |
| `webhook_endpoints.secret_sealed` | Shown once at creation, never returned again | `internal/domain/tenancy` webhook service; ADR-0026 |
| `api_tokens.token_hash` | The token is shown once; only its hash is stored | `internal/domain/tenancy/api_tokens.go` |
| Organization owner role | Only an owner can grant or remove the owner role, and the last owner can't be removed | `internal/domain/authz` role matrix |
| Production approval switch on a store connection | Owner only | ADR-0031 |
| Approving a deployment or a store action | Never the requester; needs a sign-in less than 10 minutes old | ADR-0015, ADR-0031 |
| Staff views of customer data | Only the columns in the support views, only while a customer-granted support grant is active, and every read is audited | ADR-0020 |
| `staff.role_assignments` | staff_admin only, never on oneself | `internal/domain/staffroles` |
| Contact requests | customer-api inserts pending rows only and can't read them back; staff with the support role read confirmed ones (never the token or address hash); staff writes go through audited functions | migration 00040; ADR-0033 |
| Device events | Delivery API can insert only; it can't read back another installation's events | ADR-0017 role grants |

The integration tests for these rules are listed against V8.2.3 in `docs/security/asvs-checklist.md`.
