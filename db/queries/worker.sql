-- Artifact verification for the worker (ADR-0013). The worker sets the tenant
-- context from the job's organization ID, so RLS applies to it too.

-- name: GetArtifact :one
SELECT id, org_id, app_id, kind, content_type, sha256, size_bytes, status, upload_expires_at
FROM artifacts WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: MarkVerified :execrows
UPDATE artifacts
SET status = 'verified', media_type = sqlc.arg(media_type)::text, bytecode_version = sqlc.narg(bytecode_version), verified_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'verifying';

-- name: MarkRejected :execrows
UPDATE artifacts SET status = 'rejected', reject_reason = sqlc.arg(reason)::text
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'verifying';

-- name: ExpireArtifact :execrows
UPDATE artifacts SET status = 'expired'
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'awaiting_upload' AND upload_expires_at <= now();

-- name: InsertSystemAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES (sqlc.arg(org_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.arg(request_id), 'system', 'artifact', sqlc.arg(artifact_id)::uuid);

-- Telemetry rollups (ADR-0017 §5). ClaimDirtyDay and the platform totals use
-- the worker's cross-tenant policies; everything else runs in the tenant
-- context of the claimed day's organization. Days are UTC.

-- name: ClaimDirtyDay :one
SELECT org_id, app_id, day FROM telemetry_dirty_days ORDER BY marked_at LIMIT 1 FOR UPDATE SKIP LOCKED;

-- name: DeleteDirtyDay :exec
DELETE FROM telemetry_dirty_days WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- name: DeleteDayInstalls :exec
DELETE FROM telemetry_daily_installs WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- InsertDayInstalls counts each installation once, under the update its last session of the day ran.
-- name: InsertDayInstalls :exec
INSERT INTO telemetry_daily_installs (org_id, app_id, day, platform, update_id, installs)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), last.platform, last.update_id, count(*)
FROM (
    SELECT DISTINCT ON (installation_id) installation_id, platform, update_id
    FROM device_events
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type = 'session_start'
      AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
      AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
    ORDER BY installation_id, occurred_at DESC, event_id DESC
) last
GROUP BY last.platform, last.update_id;

-- name: DeleteDayRuntimes :exec
DELETE FROM telemetry_daily_runtimes WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- InsertDayRuntimes counts each installation once, under the runtime its last session of the day ran. Data SDK
-- sessions name no runtime and aren't counted here (ADR-0039).
-- name: InsertDayRuntimes :exec
INSERT INTO telemetry_daily_runtimes (org_id, app_id, day, platform, runtime_id, installs)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), last.platform, last.runtime_id, count(*)
FROM (
    SELECT DISTINCT ON (installation_id) installation_id, platform, runtime_id
    FROM device_events
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type = 'session_start'
      AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
      AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
    ORDER BY installation_id, occurred_at DESC, event_id DESC
) last
WHERE last.runtime_id IS NOT NULL
GROUP BY last.platform, last.runtime_id;

-- name: DeleteDayDimensions :exec
DELETE FROM telemetry_daily_dimensions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- InsertDayDimensions counts each installation once per dimension, under its last session's OS version, SDK version,
-- channel, country and app version that day ('' when the event did not say).
-- name: InsertDayDimensions :exec
INSERT INTO telemetry_daily_dimensions (org_id, app_id, day, platform, dimension, value, installs)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), last.platform, d.dimension, d.value, count(*)
FROM (
    SELECT DISTINCT ON (installation_id) installation_id, platform, os_version, sdk_version, channel, country, app_version
    FROM device_events
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type = 'session_start'
      AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
      AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
    ORDER BY installation_id, occurred_at DESC, event_id DESC
) last
CROSS JOIN LATERAL (VALUES ('os', coalesce(last.os_version, '')), ('sdk', coalesce(last.sdk_version, '')), ('channel', last.channel),
                         ('country', coalesce(last.country, '')), ('app_version', coalesce(last.app_version, ''))) AS d (dimension, value)
GROUP BY last.platform, d.dimension, d.value;

-- name: DeleteDayErrors :exec
DELETE FROM telemetry_daily_errors WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- InsertDayErrors counts the installations that reported each failed-download or rollback reason that day.
-- name: InsertDayErrors :exec
INSERT INTO telemetry_daily_errors (org_id, app_id, day, platform, kind, error, installs)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), platform,
       CASE type WHEN 'update_download_failed' THEN 'download_failed' ELSE 'rolled_back' END,
       coalesce(error, CASE type WHEN 'update_download_failed' THEN 'network' ELSE 'unhealthy' END),
       count(DISTINCT installation_id)
FROM device_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type IN ('update_download_failed', 'update_rolled_back')
  AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
  AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
GROUP BY 4, 5, 6;

-- name: DeleteDayFunnel :exec
DELETE FROM telemetry_daily_funnel WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- name: InsertDayFunnel :exec
INSERT INTO telemetry_daily_funnel (org_id, app_id, update_id, day, platform, downloaded, download_failed, started, healthy, rolled_back)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), update_id, sqlc.arg(day), platform,
       count(DISTINCT installation_id) FILTER (WHERE type = 'update_downloaded'),
       count(DISTINCT installation_id) FILTER (WHERE type = 'update_download_failed'),
       count(DISTINCT installation_id) FILTER (WHERE type = 'update_started'),
       count(DISTINCT installation_id) FILTER (WHERE type = 'update_healthy'),
       count(DISTINCT installation_id) FILTER (WHERE type = 'update_rolled_back')
FROM device_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type <> 'session_start'
  AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
  AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
GROUP BY update_id, platform;

-- name: TouchAppStatus :exec
INSERT INTO telemetry_app_status (org_id, app_id, computed_at) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), now())
ON CONFLICT (org_id, app_id) DO UPDATE SET computed_at = excluded.computed_at;

-- name: UpsertPlatformDay :exec
INSERT INTO telemetry_platform_daily (day, active_installs, apps, orgs, computed_at)
SELECT sqlc.arg(day)::date, coalesce(sum(installs), 0), count(DISTINCT (org_id, app_id)), count(DISTINCT org_id), now()
FROM telemetry_daily_installs WHERE day = sqlc.arg(day)::date
ON CONFLICT (day) DO UPDATE
SET active_installs = excluded.active_installs, apps = excluded.apps, orgs = excluded.orgs, computed_at = excluded.computed_at;

-- Guardrails (ADR-0017 §8).

-- name: GuardedDeployments :many
SELECT d.id, d.update_id, d.guardrail_max_rollback_bp::integer AS max_rollback_bp, d.guardrail_min_starts AS min_starts,
       (SELECT min(s.published_at) FROM deployment_steps s
        WHERE s.org_id = d.org_id AND s.deployment_id = d.id AND s.status = 'published')::timestamptz AS since
FROM deployments d
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id) AND d.state = 'active' AND d.guardrail_max_rollback_bp IS NOT NULL;

-- name: GuardrailCounts :one
SELECT coalesce(sum(started), 0)::bigint AS started, coalesce(sum(rolled_back), 0)::bigint AS rolled_back
FROM telemetry_daily_funnel
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND update_id = sqlc.arg(update_id)
  AND day >= (sqlc.arg(since)::timestamptz AT TIME ZONE 'UTC')::date;

-- name: PauseGuardedDeployment :execrows
UPDATE deployments SET state = 'paused'
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'active' AND guardrail_max_rollback_bp IS NOT NULL;

-- name: InsertDeploymentAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES (sqlc.arg(org_id), sqlc.arg(action), 'success', sqlc.arg(request_id), 'system', 'deployment', sqlc.arg(deployment_id)::uuid);

-- Retention (ADR-0017 §9): the worker's delete policy only reaches events received over 90 days ago.
-- name: DeleteExpiredEvents :execrows
DELETE FROM device_events
WHERE ctid = ANY (ARRAY(SELECT ctid FROM device_events WHERE received_at < now() - interval '90 days' LIMIT 5000));

-- Usage ledger (ADR-0019 §2), in the tenant context of a claimed telemetry day:
-- one row per installation and update that reported healthy that day, for
-- updates with a published activate step in the app. A row never changes.
-- name: InsertDayLedger :exec
INSERT INTO usage_ledger (org_id, app_id, installation_id, update_id, month, recorded_at)
SELECT e.org_id, e.app_id, e.installation_id, e.update_id,
       date_trunc('month', min(e.received_at) AT TIME ZONE 'UTC')::date, min(e.received_at)
FROM device_events e
WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.type = 'update_healthy'
  AND e.occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
  AND e.occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
  AND EXISTS (
      SELECT 1 FROM deployments d
      JOIN deployment_steps s ON s.org_id = d.org_id AND s.deployment_id = d.id
      WHERE d.org_id = e.org_id AND d.app_id = e.app_id AND d.update_id = e.update_id
        AND s.status = 'published' AND s.action = 'activate'
  )
GROUP BY e.org_id, e.app_id, e.installation_id, e.update_id
ON CONFLICT DO NOTHING;

-- Billing events (ADR-0019 §6). These use the worker's cross-tenant billing policies.

-- name: LockBillingEvent :one
SELECT event_id, event_type, occurred_at, payload, status FROM billing_events WHERE event_id = sqlc.arg(event_id) FOR UPDATE;

-- name: FinishBillingEvent :exec
UPDATE billing_events SET status = sqlc.arg(status), error = sqlc.narg(error), attempts = attempts + 1, processed_at = now()
WHERE event_id = sqlc.arg(event_id);

-- name: PendingBillingEvents :many
SELECT event_id FROM billing_events WHERE status = 'pending' AND received_at < now() - interval '1 minute'
ORDER BY received_at LIMIT 100;

-- name: PlanByPrice :one
SELECT id, code, version FROM plans WHERE provider_price_id = sqlc.arg(price_id) AND status = 'published';

-- UpsertSubscription keeps the newest state Paddle reported. Another
-- subscription of the same organization replaces it only while live, so a
-- late cancel of an old subscription can't undo a new one. A subscription
-- never moves between organizations (unique provider ID).
-- name: UpsertSubscription :execrows
INSERT INTO subscriptions (org_id, plan_id, status, provider_subscription_id, provider_customer_id, period_start, period_end,
                           past_due_since, cancel_at, provider_updated_at)
VALUES (sqlc.arg(org_id), sqlc.arg(plan_id), sqlc.arg(status), sqlc.arg(provider_subscription_id), sqlc.arg(provider_customer_id),
        sqlc.narg(period_start), sqlc.narg(period_end),
        CASE WHEN sqlc.arg(status)::text = 'past_due' THEN sqlc.arg(provider_updated_at)::timestamptz END,
        sqlc.narg(cancel_at), sqlc.arg(provider_updated_at))
ON CONFLICT (org_id) DO UPDATE SET
    plan_id = EXCLUDED.plan_id, status = EXCLUDED.status, provider_subscription_id = EXCLUDED.provider_subscription_id,
    provider_customer_id = EXCLUDED.provider_customer_id, period_start = EXCLUDED.period_start, period_end = EXCLUDED.period_end,
    past_due_since = CASE WHEN EXCLUDED.status = 'past_due' THEN coalesce(subscriptions.past_due_since, EXCLUDED.past_due_since) END,
    cancel_at = EXCLUDED.cancel_at, provider_updated_at = EXCLUDED.provider_updated_at, updated_at = now()
WHERE subscriptions.provider_updated_at < EXCLUDED.provider_updated_at
  AND (subscriptions.provider_subscription_id = EXCLUDED.provider_subscription_id OR EXCLUDED.status IN ('active', 'trialing', 'past_due'));

-- name: OrgOfSubscription :one
SELECT org_id FROM subscriptions WHERE provider_subscription_id = sqlc.arg(provider_subscription_id);

-- name: OrgOfTransaction :one
SELECT org_id FROM billing_transactions WHERE provider_transaction_id = sqlc.arg(provider_transaction_id);

-- name: UpsertTransaction :execrows
INSERT INTO billing_transactions (provider_transaction_id, org_id, provider_subscription_id, status, currency, total_minor,
                                  invoice_number, billed_at, provider_updated_at)
VALUES (sqlc.arg(provider_transaction_id), sqlc.arg(org_id), sqlc.narg(provider_subscription_id), sqlc.arg(status), sqlc.arg(currency),
        sqlc.arg(total_minor), sqlc.narg(invoice_number), sqlc.narg(billed_at), sqlc.arg(provider_updated_at))
ON CONFLICT (provider_transaction_id) DO UPDATE SET
    status = EXCLUDED.status, currency = EXCLUDED.currency, total_minor = EXCLUDED.total_minor,
    provider_subscription_id = EXCLUDED.provider_subscription_id, invoice_number = EXCLUDED.invoice_number,
    billed_at = EXCLUDED.billed_at, provider_updated_at = EXCLUDED.provider_updated_at
WHERE billing_transactions.provider_updated_at < EXCLUDED.provider_updated_at AND billing_transactions.org_id = EXCLUDED.org_id;

-- name: UpsertAdjustment :execrows
INSERT INTO billing_adjustments (provider_adjustment_id, org_id, provider_transaction_id, action, status, currency, total_minor, provider_updated_at)
VALUES (sqlc.arg(provider_adjustment_id), sqlc.arg(org_id), sqlc.arg(provider_transaction_id), sqlc.arg(action), sqlc.arg(status),
        sqlc.arg(currency), sqlc.arg(total_minor), sqlc.arg(provider_updated_at))
ON CONFLICT (provider_adjustment_id) DO UPDATE SET
    status = EXCLUDED.status, total_minor = EXCLUDED.total_minor, provider_updated_at = EXCLUDED.provider_updated_at
WHERE billing_adjustments.provider_updated_at < EXCLUDED.provider_updated_at;

-- name: InsertBillingAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES (sqlc.arg(org_id), sqlc.arg(action), 'success', sqlc.arg(request_id), 'system', 'organization', sqlc.arg(org_id)::uuid);

-- name: LiveSubscriptions :many
SELECT provider_subscription_id FROM subscriptions WHERE status <> 'canceled' ORDER BY provider_updated_at LIMIT 1000;

-- name: DeleteExpiredRequestLogs :execrows
DELETE FROM ops.request_logs WHERE id = ANY (ARRAY(SELECT id FROM ops.request_logs WHERE occurred_at < now() - interval '14 days' LIMIT 5000));

-- name: DeleteExpiredAppLogs :execrows
DELETE FROM ops.app_logs WHERE id = ANY (ARRAY(SELECT id FROM ops.app_logs WHERE occurred_at < now() - interval '14 days' LIMIT 5000));

-- name: DeleteExpiredCrashes :execrows
DELETE FROM ops.crashes WHERE id = ANY (ARRAY(SELECT id FROM ops.crashes WHERE occurred_at < now() - interval '90 days' LIMIT 5000));

-- Ticket attachments (ADR-0023), under the tenant context.

-- name: GetTicketAttachmentForCheck :one
SELECT id, size_bytes, sha256, content_type, state FROM ticket_attachments WHERE org_id = $1 AND id = $2;

-- name: MarkAttachmentReady :execrows
UPDATE ticket_attachments SET state = 'ready', verified_at = now() WHERE org_id = $1 AND id = $2 AND state = 'pending';

-- name: MarkAttachmentRejected :execrows
UPDATE ticket_attachments SET state = 'rejected', reject_reason = $3 WHERE org_id = $1 AND id = $2 AND state = 'pending';

-- name: InsertAttachmentAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES (sqlc.arg(org_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.arg(request_id), 'system', 'ticket_attachment', sqlc.arg(attachment_id)::uuid);

-- name: InsertDayInstallations :exec
-- Records each installation that reported on the day with that day as its
-- first, keeping an earlier first day if one is known (late events move it back).
INSERT INTO telemetry_installations (org_id, app_id, installation_hash, first_day)
SELECT DISTINCT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sha256(convert_to(installation_id, 'UTF8')), sqlc.arg(day)::date
FROM device_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
  AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
  AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
ON CONFLICT (org_id, app_id, installation_hash) DO UPDATE SET first_day = EXCLUDED.first_day
WHERE telemetry_installations.first_day > EXCLUDED.first_day;

-- name: UpsertReach :exec
-- A day's sessions count toward the 7- and 28-day reach of that day and the
-- 27 after it, so a recompute refreshes every day from it to today. Days whose
-- 28-day window reaches past the raw events still kept (90 days after receipt,
-- up to 7 days after they happened) keep the totals they have.
INSERT INTO telemetry_daily_reach (org_id, app_id, day, active_7d, active_28d, new_installs)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, t.day,
       count(DISTINCT e.installation_id) FILTER (WHERE e.occurred_at >= (t.day - 6)::timestamp AT TIME ZONE 'UTC')::int,
       count(DISTINCT e.installation_id)::int,
       (SELECT count(*) FROM telemetry_installations i
        WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.first_day = t.day)::int
FROM (SELECT d::date AS day FROM generate_series(sqlc.arg(day)::date, least(sqlc.arg(day)::date + 27, (now() AT TIME ZONE 'UTC')::date), interval '1 day') d
      WHERE d::date >= (now() AT TIME ZONE 'UTC')::date - 55) t
LEFT JOIN device_events e ON e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.type = 'session_start'
  AND e.occurred_at >= (t.day - 27)::timestamp AT TIME ZONE 'UTC'
  AND e.occurred_at < (t.day + 1)::timestamp AT TIME ZONE 'UTC'
GROUP BY t.day
ON CONFLICT (org_id, app_id, day) DO UPDATE
SET active_7d = EXCLUDED.active_7d, active_28d = EXCLUDED.active_28d, new_installs = EXCLUDED.new_installs;

-- name: DeleteDayHours :exec
DELETE FROM telemetry_hourly_sessions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- name: InsertDayHours :exec
-- App starts per UTC hour of the day.
INSERT INTO telemetry_hourly_sessions (org_id, app_id, day, hour, sessions)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), extract(hour FROM occurred_at AT TIME ZONE 'UTC')::smallint, count(*)::int
FROM device_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND type = 'session_start'
  AND occurred_at >= sqlc.arg(day)::date::timestamp AT TIME ZONE 'UTC'
  AND occurred_at < (sqlc.arg(day)::date + 1)::timestamp AT TIME ZONE 'UTC'
GROUP BY 4;

-- name: DeleteOldHours :execrows
DELETE FROM telemetry_hourly_sessions WHERE day < (now() AT TIME ZONE 'UTC')::date - 56;

-- Sealing-key rotation (docs/ops/key-rotation.md): every sealed value, and a
-- rewrite, in the row's tenant context, that only lands if nobody changed the
-- value meanwhile.

-- name: ListSealedWebhookSecrets :many
SELECT id, org_id, secret_sealed FROM webhook_endpoints ORDER BY id;

-- name: ResealWebhookSecret :execrows
UPDATE webhook_endpoints SET secret_sealed = @sealed WHERE id = @id AND secret_sealed = @old;

-- name: ListSealedStoreCredentials :many
SELECT id, org_id, credential_sealed FROM store_connections WHERE credential_sealed IS NOT NULL ORDER BY id;

-- name: ResealStoreCredential :execrows
UPDATE store_connections SET credential_sealed = @sealed WHERE id = @id AND credential_sealed = @old;

-- Organization purge (ADR-0038). DueOrganizationDeletions uses the worker's
-- read policy on organization_deletions; the key lists run in the tenant context.

-- name: DueOrganizationDeletions :many
SELECT org_id FROM organization_deletions
WHERE purged_at IS NULL AND restored_at IS NULL AND delete_after <= now()
ORDER BY delete_after LIMIT 10;

-- name: OrganizationArtifactKeys :many
SELECT id, sha256 FROM artifacts WHERE org_id = sqlc.arg(org_id);

-- name: OrganizationAttachmentIDs :many
SELECT id FROM ticket_attachments WHERE org_id = sqlc.arg(org_id);

-- name: PurgeOrganization :exec
SELECT purge_organization(sqlc.arg(org_id)::uuid);

-- App purge (ADR-0040). DueAppDeletions uses the worker's apps_purge_due
-- policy; the key list runs in the tenant context.

-- name: DueAppDeletions :many
SELECT org_id, id FROM apps WHERE delete_after IS NOT NULL AND delete_after <= now()
ORDER BY delete_after LIMIT 10;

-- name: AppArtifactKeys :many
-- shared is true when an artifact of another app in the organization has the
-- same bytes: verified objects are stored per organization by hash.
SELECT a.id, a.sha256,
       EXISTS (SELECT 1 FROM artifacts o WHERE o.org_id = a.org_id AND o.app_id <> a.app_id AND o.sha256 = a.sha256)::boolean AS shared
FROM artifacts a WHERE a.org_id = sqlc.arg(org_id) AND a.app_id = sqlc.arg(app_id);

-- name: PurgeApp :exec
SELECT purge_app(sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid);

-- name: InsertScreenDoc :exec
-- A verified JSON resource that looks like a ui-v1 screen (ADR-0035).
INSERT INTO data_screen_docs (org_id, artifact_id, doc) VALUES (sqlc.arg(org_id), sqlc.arg(artifact_id), sqlc.arg(doc))
ON CONFLICT DO NOTHING;
