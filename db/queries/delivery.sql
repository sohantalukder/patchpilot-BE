-- The public delivery check (ADR-0015), as pp_delivery_api inside the tenant
-- context of the request's organization ID. Read-only.

-- name: FindChannel :one
SELECT id FROM channels WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND name = sqlc.arg(name);

-- name: LatestPublished :one
SELECT s.deployment_id, s.generation, s.action, s.basis_points, s.envelope, s.expires_at,
       d.state, d.update_id, d.rollout_seed
FROM deployment_steps s
JOIN deployments d ON d.org_id = s.org_id AND d.id = s.deployment_id
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.platform = sqlc.arg(platform)
  AND s.runtime_id = sqlc.arg(runtime_id) AND s.channel_id = sqlc.arg(channel_id) AND s.status = 'published'
ORDER BY s.generation DESC LIMIT 1;

-- name: SignedUpdate :one
SELECT payload, envelope FROM updates
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND status = 'signed';

-- name: RootsAfter :many
SELECT version, envelope, expires_at FROM app_roots
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND version > sqlc.arg(version)
ORDER BY version LIMIT 32;

-- name: LatestRootExpiry :one
SELECT expires_at FROM app_roots
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
ORDER BY version DESC LIMIT 1;

-- name: RuntimeExists :one
SELECT EXISTS (
    SELECT 1 FROM runtimes
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND id = sqlc.arg(runtime_id)
);

-- AppPlatformExists checks the target of a data SDK session batch, which names no runtime (ADR-0039).
-- name: AppPlatformExists :one
SELECT EXISTS (
    SELECT 1 FROM app_platforms
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
);

-- InsertEvents stores one batch (ADR-0017 §2–§3). Events naming anything but
-- one of the app's signed updates are dropped; event IDs already stored are
-- skipped. Every UTC day that gained an event is marked for the rollup worker
-- in the same statement. Empty strings in update_ids and errors mean NULL.
-- country is kept only when the app records country (on by default).
-- name: InsertEvents :one
WITH batch AS (
    -- Set-returning functions in one select list advance together, row by row.
    SELECT unnest(sqlc.arg(event_ids)::uuid[]) AS event_id, unnest(sqlc.arg(types)::text[]) AS type,
           NULLIF(unnest(sqlc.arg(update_ids)::text[]), '')::uuid AS update_id, NULLIF(unnest(sqlc.arg(errors)::text[]), '') AS error,
           unnest(sqlc.arg(occurred)::timestamptz[]) AS occurred_at
), ins AS (
    INSERT INTO device_events (org_id, app_id, event_id, installation_id, platform, runtime_id, channel, type, update_id, error, occurred_at, os_version, sdk_version, country, app_version)
    SELECT sqlc.arg(org_id), sqlc.arg(app_id), b.event_id, sqlc.arg(installation_id), sqlc.arg(platform), sqlc.narg(runtime_id),
           sqlc.arg(channel), b.type, b.update_id, b.error, b.occurred_at, sqlc.narg(os_version), sqlc.narg(sdk_version),
           CASE WHEN EXISTS (SELECT 1 FROM apps a WHERE a.org_id = sqlc.arg(org_id) AND a.id = sqlc.arg(app_id) AND a.record_country)
                THEN sqlc.narg(country)::text END AS country, sqlc.narg(app_version)
    FROM batch b
    WHERE b.update_id IS NULL OR EXISTS (
        SELECT 1 FROM updates u
        WHERE u.org_id = sqlc.arg(org_id) AND u.app_id = sqlc.arg(app_id) AND u.id = b.update_id AND u.status = 'signed'
    )
    ON CONFLICT DO NOTHING
    RETURNING occurred_at
), marked AS (
    INSERT INTO telemetry_dirty_days (org_id, app_id, day)
    SELECT DISTINCT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, (occurred_at AT TIME ZONE 'UTC')::date FROM ins
    ON CONFLICT DO NOTHING
)
SELECT count(*) FROM ins;

-- The data check (ADR-0028 §7).

-- name: FindDataSchema :one
SELECT id FROM data_schemas
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND name = sqlc.arg(name) AND major = sqlc.arg(major);

-- name: LatestPublishedData :one
SELECT s.deployment_id, s.generation, s.action, s.basis_points, s.envelope, s.expires_at,
       d.state, d.revision_id, d.rollout_seed
FROM deployment_steps s
JOIN deployments d ON d.org_id = s.org_id AND d.id = s.deployment_id
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.platform = sqlc.arg(platform)
  AND s.schema_id = sqlc.arg(schema_id) AND s.channel_id = sqlc.arg(channel_id) AND s.status = 'published'
ORDER BY s.generation DESC LIMIT 1;

-- name: SignedDataRevision :one
SELECT payload, envelope FROM data_revisions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND status = 'signed';

-- name: LiveProductionStoreReleases :many
-- /v1/store/check (ADR-0031): releases serving production users, completed or rolling out.
SELECT version, build, in_app_priority FROM store_releases
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND track = CASE WHEN sqlc.arg(platform)::text = 'ios' THEN 'app_store' ELSE 'production' END
  AND status IN ('completed', 'in_progress')
LIMIT 50;
