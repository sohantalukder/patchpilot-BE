-- Release health reads and telemetry controls for the customer API (ADR-0017
-- §7–§9), as pp_customer_api in the tenant context. Reads come from rollups only.

-- name: AppUsage :many
SELECT day, platform, update_id, installs FROM telemetry_daily_installs
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, platform, update_id NULLS FIRST;

-- name: AppDelivery :many
-- Every update's funnel added up per day and platform: the app's delivery.
SELECT day, platform, sum(downloaded)::int AS downloaded, sum(download_failed)::int AS download_failed, sum(started)::int AS started,
       sum(healthy)::int AS healthy, sum(rolled_back)::int AS rolled_back
FROM telemetry_daily_funnel
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
GROUP BY day, platform
ORDER BY day, platform;

-- name: AppRuntimeUsage :many
SELECT day, runtime_id, installs FROM telemetry_daily_runtimes
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, runtime_id;

-- name: AppRuntimeLabels :many
-- Each runtime that reported in the period, with the store versions built on it, newest first.
SELECT r.id, r.platform, r.framework_version,
       coalesce(array_agg(rel.version ORDER BY rel.created_at DESC) FILTER (WHERE rel.id IS NOT NULL), '{}')::text[] AS versions
FROM runtimes r
LEFT JOIN releases rel ON rel.org_id = r.org_id AND rel.app_id = r.app_id AND rel.runtime_id = r.id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id)
  AND r.id IN (SELECT runtime_id FROM telemetry_daily_runtimes t
               WHERE t.org_id = sqlc.arg(org_id) AND t.app_id = sqlc.arg(app_id) AND t.day >= sqlc.arg(since)::date)
GROUP BY r.id, r.platform, r.framework_version;

-- name: AppDimensions :many
SELECT day, platform, dimension, value, installs FROM telemetry_daily_dimensions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, platform, dimension, value;

-- name: AppErrors :many
SELECT day, platform, kind, error, installs FROM telemetry_daily_errors
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, platform, kind, error;

-- name: UpdateFunnel :many
SELECT day, platform, downloaded, download_failed, started, healthy, rolled_back FROM telemetry_daily_funnel
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND update_id = sqlc.arg(update_id)
ORDER BY day, platform;

-- name: AppComputedAt :one
SELECT computed_at FROM telemetry_app_status WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- name: UpdateExists :one
SELECT EXISTS (SELECT 1 FROM updates WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id));

-- name: SetDeploymentGuardrail :execrows
UPDATE deployments SET guardrail_max_rollback_bp = sqlc.narg(max_rollback_bp), guardrail_min_starts = sqlc.arg(min_starts)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- DeleteInstallationEvents removes one installation's raw events and marks
-- each UTC day it touched for the rollup worker, returning how many went.
-- name: DeleteInstallationEvents :one
WITH gone AS (
    DELETE FROM device_events e
    WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.installation_id = sqlc.arg(installation_id)
    RETURNING e.occurred_at
), marked AS (
    INSERT INTO telemetry_dirty_days (org_id, app_id, day)
    SELECT DISTINCT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, (occurred_at AT TIME ZONE 'UTC')::date FROM gone
    ON CONFLICT DO NOTHING
)
SELECT count(*) FROM gone;

-- name: DeleteInstallationHash :exec
-- The installation's first-seen record goes with its events (founder decision 2026-12-26).
DELETE FROM telemetry_installations
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sha256(convert_to(sqlc.arg(installation_id)::text, 'UTF8'));

-- name: AppReach :many
SELECT day, active_7d, active_28d, new_installs FROM telemetry_daily_reach
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day;

-- name: UpdateProblemCounts :many
-- Installations per problem for one update, among those seen since the plan's window began.
SELECT problem::text AS problem, count(*)::int AS installations
FROM update_device_status
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND update_id = sqlc.arg(update_id)
  AND problem IS NOT NULL AND last_seen >= sqlc.arg(since)::timestamptz
GROUP BY problem
ORDER BY count(*) DESC, problem;

-- name: ListProblemDevices :many
-- One update's installations with a problem, newest first, optionally one
-- problem or problem family (download., rollback., stuck.) and an installation ID prefix.
SELECT installation_id, platform, runtime_id, channel, problem::text AS problem, tries, first_seen, last_seen,
       coalesce(os_version, '')::text AS os_version, coalesce(sdk_version, '')::text AS sdk_version
FROM update_device_status
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND update_id = sqlc.arg(update_id)
  AND problem IS NOT NULL AND last_seen >= sqlc.arg(since)::timestamptz
  AND (sqlc.narg(problem)::text IS NULL OR problem = sqlc.narg(problem) OR problem LIKE sqlc.narg(problem) || '.%')
  AND (sqlc.narg(prefix)::text IS NULL OR installation_id LIKE sqlc.narg(prefix) || '%')
  AND (sqlc.narg(after_time)::timestamptz IS NULL OR (last_seen, installation_id) < (sqlc.narg(after_time), sqlc.narg(after_id)::text))
ORDER BY last_seen DESC, installation_id DESC
LIMIT sqlc.arg(max_rows);

-- name: InstallationTimeline :many
-- One installation's raw events, newest first.
SELECT e.event_id, e.type, e.update_id, u.number AS update_number, e.error, e.platform, e.runtime_id, e.channel, e.occurred_at, e.os_version, e.sdk_version
FROM device_events e
LEFT JOIN updates u ON u.org_id = e.org_id AND u.app_id = e.app_id AND u.id = e.update_id
WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.installation_id = sqlc.arg(installation_id)
  AND e.occurred_at >= sqlc.arg(since)::timestamptz
ORDER BY e.occurred_at DESC, e.event_id DESC
LIMIT sqlc.arg(max_rows);

-- name: RuntimeLabels :many
-- The given runtimes with the store versions built on each, newest first.
SELECT r.id, r.platform, r.framework_version,
       coalesce(array_agg(rel.version ORDER BY rel.created_at DESC) FILTER (WHERE rel.id IS NOT NULL), '{}')::text[] AS versions
FROM runtimes r
LEFT JOIN releases rel ON rel.org_id = r.org_id AND rel.app_id = r.app_id AND rel.runtime_id = r.id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id) AND r.id = ANY (sqlc.arg(ids)::uuid[])
GROUP BY r.id, r.platform, r.framework_version;

-- name: LiveAppsLastReport :many
-- Apps with a live rollout and when their devices last reported anything
-- (NULL: no raw event in the 90 days they are kept).
SELECT a.id, a.name,
       (SELECT max(e.occurred_at) FROM device_events e WHERE e.org_id = a.org_id AND e.app_id = a.id)::timestamptz AS last_report
FROM apps a
WHERE a.org_id = sqlc.arg(org_id)
  AND EXISTS (SELECT 1 FROM deployments d WHERE d.org_id = a.org_id AND d.app_id = a.id AND d.state = 'active')
ORDER BY a.name;

-- name: AppHours :many
SELECT day, hour, sessions FROM telemetry_hourly_sessions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, hour;
