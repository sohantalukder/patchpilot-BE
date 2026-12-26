-- Store jobs (ADR-0031), as the worker. Every query but the periodic listing
-- runs in the job's tenant context.

-- name: ListStoreConnectionsToSync :many
SELECT org_id, id FROM store_connections WHERE status <> 'none' ORDER BY org_id, id;

-- name: GetStoreConnectionForJob :one
SELECT c.id, c.app_id, c.platform, c.kind, c.credential_sealed, c.credential_set_at, p.store_id
FROM store_connections c
JOIN app_platforms p ON p.org_id = c.org_id AND p.app_id = c.app_id AND p.platform = c.platform
WHERE c.org_id = sqlc.arg(org_id) AND c.id = sqlc.arg(id) AND c.status <> 'none';

-- name: GetStoreConnectionForApp :one
SELECT c.id, c.app_id, c.platform, c.kind, c.credential_sealed, c.credential_set_at, p.store_id
FROM store_connections c
JOIN app_platforms p ON p.org_id = c.org_id AND p.app_id = c.app_id AND p.platform = c.platform
WHERE c.org_id = sqlc.arg(org_id) AND c.app_id = sqlc.arg(app_id) AND c.platform = sqlc.arg(platform) AND c.status <> 'none';

-- name: RecordStoreConnectionCheck :exec
-- Only for the key that was checked: a key replaced meanwhile keeps its own status.
UPDATE store_connections SET status = sqlc.arg(status), last_error = sqlc.narg(last_error), last_checked_at = now(), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND credential_set_at = sqlc.arg(credential_set_at);

-- name: MarkStoreSynced :exec
UPDATE store_connections SET last_synced_at = now() WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: UpsertStoreReleaseIfChanged :one
-- Returns the row only when it is new or something about it changed.
INSERT INTO store_releases (org_id, app_id, platform, version, build, store_build_id, track, status, rollout_fraction,
                            phased_state, phased_day, review_state, in_app_priority, source)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(version), sqlc.arg(build), sqlc.narg(store_build_id),
        sqlc.arg(track), sqlc.arg(status), sqlc.narg(rollout_fraction), sqlc.narg(phased_state), sqlc.narg(phased_day),
        sqlc.narg(review_state), sqlc.narg(in_app_priority), sqlc.arg(source))
ON CONFLICT (org_id, app_id, platform, track, build) DO UPDATE
SET version = excluded.version, store_build_id = COALESCE(excluded.store_build_id, store_releases.store_build_id),
    status = excluded.status, rollout_fraction = excluded.rollout_fraction,
    phased_state = COALESCE(excluded.phased_state, store_releases.phased_state),
    phased_day = COALESCE(excluded.phased_day, store_releases.phased_day),
    review_state = COALESCE(excluded.review_state, store_releases.review_state),
    in_app_priority = COALESCE(excluded.in_app_priority, store_releases.in_app_priority),
    source = excluded.source, updated_at = now()
WHERE (store_releases.version, store_releases.status, store_releases.rollout_fraction, store_releases.phased_state,
       store_releases.phased_day, store_releases.review_state, store_releases.in_app_priority, store_releases.store_build_id)
      IS DISTINCT FROM
      (excluded.version, excluded.status, excluded.rollout_fraction, COALESCE(excluded.phased_state, store_releases.phased_state),
       COALESCE(excluded.phased_day, store_releases.phased_day), COALESCE(excluded.review_state, store_releases.review_state),
       COALESCE(excluded.in_app_priority, store_releases.in_app_priority), COALESCE(excluded.store_build_id, store_releases.store_build_id))
RETURNING id;

-- name: GetStoreReleaseID :one
SELECT id FROM store_releases
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND track = sqlc.arg(track) AND build = sqlc.arg(build);

-- name: SupersedeStoreReleasesW :many
UPDATE store_releases SET status = 'superseded', rollout_fraction = NULL, source = sqlc.arg(source), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND track = sqlc.arg(track)
  AND build <> ALL (sqlc.arg(keep_builds)::text[]) AND status = ANY (sqlc.arg(statuses)::text[])
RETURNING id;

-- name: KnownStoreReleaseVersion :one
-- The version a build was reported with on any track, for Play releases that carry only version codes.
SELECT version FROM store_releases
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND build = sqlc.arg(build)
ORDER BY (source = 'cli') DESC, updated_at DESC LIMIT 1;

-- name: UpdateAppStoreVersionReleaseW :many
UPDATE store_releases
SET status = sqlc.arg(status), phased_state = sqlc.narg(phased_state), source = sqlc.arg(source), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = 'ios' AND track = 'app_store'
  AND version = sqlc.arg(version) AND status <> 'superseded'
RETURNING id;

-- name: ClaimStoreActionForWorker :one
UPDATE store_actions SET state = 'executing', started_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'approved' AND runner = 'worker' AND expires_at > now()
RETURNING app_id, platform, op, request;

-- name: GetStoreActionState :one
SELECT state, runner FROM store_actions WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: FinishStoreActionW :execrows
UPDATE store_actions SET state = sqlc.arg(state), result = sqlc.narg(result), finished_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'executing';

-- name: InsertStoreAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES (sqlc.arg(org_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.arg(request_id), 'system', sqlc.arg(target_type), sqlc.arg(target_id)::uuid);
