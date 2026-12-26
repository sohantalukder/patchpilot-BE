-- Store release adapters (ADR-0031), as customer-api in the caller's tenant
-- context. customer-api can write a sealed store key but never select it.

-- name: EnsureStoreConnection :exec
INSERT INTO store_connections (id, org_id, app_id, platform, kind, created_by)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(kind), sqlc.arg(created_by))
ON CONFLICT (org_id, app_id, platform) DO NOTHING;

-- name: LockStoreConnection :one
SELECT id, credential_set_at, status, production_approval FROM store_connections
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
FOR UPDATE;

-- name: GetStoreConnectionSettings :one
SELECT id, credential_set_at, status, production_approval FROM store_connections
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform);

-- name: ListStoreConnections :many
-- Not paged: at most one connection per platform.
SELECT id, platform, kind, credential_hint, credential_set_at, status, last_error, last_checked_at, last_synced_at,
       production_approval, created_at, updated_at
FROM store_connections WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) ORDER BY platform
LIMIT 10;

-- name: SetStoreCredential :exec
UPDATE store_connections
SET credential_sealed = sqlc.arg(credential_sealed), credential_hint = sqlc.arg(credential_hint), credential_set_at = now(),
    status = 'unchecked', last_error = NULL, last_checked_at = NULL, updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: ClearStoreCredential :exec
UPDATE store_connections
SET credential_sealed = NULL, credential_hint = NULL, credential_set_at = NULL, status = 'none', last_error = NULL,
    last_checked_at = NULL, updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: SetStoreProductionApproval :exec
UPDATE store_connections SET production_approval = sqlc.arg(production_approval), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: UpsertStoreRelease :one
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
RETURNING id;

-- name: SupersedeStoreReleases :exec
-- A release that now serves a track replaces the ones it took over from.
UPDATE store_releases SET status = 'superseded', rollout_fraction = NULL, updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND track = sqlc.arg(track)
  AND id <> sqlc.arg(keep_id) AND status = ANY (sqlc.arg(statuses)::text[]);

-- name: UpdateAppStoreVersionRelease :many
UPDATE store_releases
SET status = sqlc.arg(status), phased_state = sqlc.narg(phased_state), review_state = COALESCE(sqlc.narg(review_state), review_state),
    source = sqlc.arg(source), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = 'ios' AND track = 'app_store'
  AND version = sqlc.arg(version) AND status <> 'superseded'
RETURNING id;

-- name: ListStoreReleases :many
-- One page, most recently changed first by (updated_at, id). search matches
-- the version, build, track, status or platform.
SELECT id, platform, version, build, store_build_id, track, status, rollout_fraction, phased_state, phased_day, review_state,
       in_app_priority, source, created_at, updated_at
FROM store_releases WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (updated_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR version ILIKE sqlc.arg(search)::text OR build ILIKE sqlc.arg(search)::text
       OR track ILIKE sqlc.arg(search)::text OR status ILIKE sqlc.arg(search)::text OR platform ILIKE sqlc.arg(search)::text)
ORDER BY updated_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: InsertStoreAction :one
INSERT INTO store_actions (org_id, app_id, platform, op, request, digest, production, approval_required, runner, state,
                           requested_by_type, requested_by, requested_by_identity, expires_at)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(op), sqlc.arg(request), sqlc.arg(digest),
        sqlc.arg(production), sqlc.arg(approval_required), sqlc.arg(runner), sqlc.arg(state), sqlc.arg(requested_by_type),
        sqlc.arg(requested_by), sqlc.arg(requested_by_identity), sqlc.arg(expires_at))
RETURNING id;

-- name: GetStoreAction :one
SELECT id, app_id, platform, op, request, digest, production, approval_required, runner, state, requested_by_type,
       requested_by, requested_by_identity, decided_by, decided_at, expires_at, result, started_at, finished_at, created_at
FROM store_actions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: LockStoreAction :one
SELECT id FROM store_actions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) FOR UPDATE;

-- name: ListStoreActions :many
-- One page, newest first by (created_at, id). search matches the operation,
-- state (in words) or platform.
SELECT id, app_id, platform, op, request, digest, production, approval_required, runner, state, requested_by_type,
       requested_by, requested_by_identity, decided_by, decided_at, expires_at, result, started_at, finished_at, created_at
FROM store_actions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR translate(op, '_', ' ') ILIKE sqlc.arg(search)::text
       OR translate(state, '_', ' ') ILIKE sqlc.arg(search)::text OR platform ILIKE sqlc.arg(search)::text)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: DecideStoreAction :execrows
UPDATE store_actions SET state = sqlc.arg(state), decided_by = sqlc.arg(decided_by), decided_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'awaiting_approval' AND expires_at > now();

-- name: ClaimStoreAction :execrows
UPDATE store_actions SET state = 'executing', started_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'approved' AND runner = 'cli' AND expires_at > now();

-- name: FinishStoreAction :execrows
UPDATE store_actions SET state = sqlc.arg(state), result = sqlc.narg(result), finished_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'executing' AND runner = 'cli';
