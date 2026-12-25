-- Release health reads and telemetry controls for the customer API (ADR-0017
-- §7–§9), as pp_customer_api in the tenant context. Reads come from rollups only.

-- name: AppUsage :many
SELECT day, platform, update_id, installs FROM telemetry_daily_installs
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day >= sqlc.arg(since)::date
ORDER BY day, platform, update_id NULLS FIRST;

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
