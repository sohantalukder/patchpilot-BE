-- Artifact verification for the worker (ADR-0013). The worker sets the tenant
-- context from the job's organization ID, so RLS applies to it too.

-- name: GetArtifact :one
SELECT id, org_id, app_id, kind, sha256, size_bytes, status, upload_expires_at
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
