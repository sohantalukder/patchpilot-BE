-- Trust roots and updates for the customer API (ADR-0014). Runs inside the
-- tenant context set by the authorization gate and still filters by org_id.

-- name: GetLatestRoot :one
SELECT version, envelope, payload_sha256, expires_at, created_at
FROM app_roots WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
ORDER BY version DESC LIMIT 1;

-- name: ListRoots :many
-- Every root version of the app, newest first. Not paged: an app rotates its
-- root rarely, so 100 versions is years of rotations.
SELECT version, envelope, expires_at, created_at
FROM app_roots WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
ORDER BY version DESC LIMIT 100;

-- name: InsertRoot :exec
INSERT INTO app_roots (org_id, app_id, version, envelope, payload_sha256, expires_at, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(version), sqlc.arg(envelope), sqlc.arg(payload_sha256),
        sqlc.arg(expires_at), sqlc.arg(created_by_type), sqlc.arg(created_by));

-- name: GetRuntimeInputs :one
SELECT id, inputs FROM runtimes
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND id = sqlc.arg(id);

-- name: ListArtifactsByID :many
SELECT id, kind, content_type, sha256, size_bytes, status FROM artifacts
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: LockAppUpdates :exec
-- Serializes update numbering of one app until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('updates:' || sqlc.arg(app_id)::uuid::text, 0));

-- name: InsertUpdate :one
-- The number is the next one for the app and platform; callers hold LockAppUpdates.
INSERT INTO updates (id, org_id, app_id, platform, runtime_id, format, payload, payload_sha256, artifact_count, created_by_type, created_by, number)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(runtime_id), sqlc.arg(format),
        sqlc.arg(payload), sqlc.arg(payload_sha256), sqlc.arg(artifact_count), sqlc.arg(created_by_type), sqlc.arg(created_by),
        (SELECT coalesce(max(u.number), 0) + 1 FROM updates u WHERE u.org_id = sqlc.arg(org_id) AND u.app_id = sqlc.arg(app_id) AND u.platform = sqlc.arg(platform)))
RETURNING created_at, number;

-- name: InsertUpdateArtifacts :exec
INSERT INTO update_artifacts (org_id, app_id, update_id, path, artifact_id)
-- Two set-returning calls in one select list advance together (PostgreSQL 10+).
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(update_id), unnest(sqlc.arg(paths)::text[]), unnest(sqlc.arg(artifact_ids)::uuid[]);

-- name: GetUpdate :one
SELECT * FROM updates
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: LockUpdate :one
SELECT * FROM updates
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id)
FOR UPDATE;

-- name: ListUpdates :many
-- One page, newest first by (created_at, id). search matches the number,
-- status or format.
SELECT id, platform, runtime_id, format, status, payload_sha256, artifact_count, root_version, signed_at, created_by_type, created_at, number
FROM updates WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR number::text ILIKE sqlc.arg(search)::text
       OR status ILIKE sqlc.arg(search)::text OR format ILIKE sqlc.arg(search)::text)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: ListUpdateArtifacts :many
SELECT ua.path, a.id, a.kind, a.sha256, a.size_bytes, a.status
FROM update_artifacts ua JOIN artifacts a ON a.org_id = ua.org_id AND a.app_id = ua.app_id AND a.id = ua.artifact_id
WHERE ua.org_id = sqlc.arg(org_id) AND ua.update_id = sqlc.arg(update_id)
ORDER BY ua.path;

-- name: MarkUpdateSigned :execrows
UPDATE updates
SET status = 'signed', envelope = sqlc.arg(envelope), root_version = sqlc.arg(root_version),
    signer_keyids = sqlc.arg(signer_keyids), signed_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'draft';
