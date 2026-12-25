-- Artifact intents and status for the customer API (ADR-0013). Runs inside the
-- tenant context set by the authorization gate and still filters by org_id.

-- name: LockOrgArtifacts :exec
-- Serializes quota checks of one organization until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('artifacts:' || sqlc.arg(org_id)::uuid::text, 0));

-- name: ArtifactUsage :one
-- Quota use of an organization, leaving out the artifact being (re)opened.
SELECT
    count(*) FILTER (WHERE status = 'awaiting_upload')::bigint AS awaiting,
    coalesce(sum(size_bytes) FILTER (WHERE status IN ('awaiting_upload', 'verifying', 'verified')), 0)::bigint AS bytes
FROM artifacts
WHERE org_id = sqlc.arg(org_id) AND id <> sqlc.arg(except_id);

-- name: FindArtifactByDigest :one
SELECT * FROM artifacts
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND sha256 = sqlc.arg(sha256);

-- name: GetArtifact :one
SELECT * FROM artifacts
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: InsertArtifact :one
INSERT INTO artifacts (org_id, app_id, kind, content_type, sha256, size_bytes, upload_expires_at, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(kind), sqlc.narg(content_type), sqlc.arg(sha256), sqlc.arg(size_bytes),
        sqlc.arg(upload_expires_at), sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING *;

-- name: ReopenArtifact :one
-- A new intent for content that is not verified or being verified.
UPDATE artifacts
SET kind = sqlc.arg(kind), content_type = sqlc.narg(content_type), size_bytes = sqlc.arg(size_bytes), status = 'awaiting_upload',
    reject_reason = NULL, upload_expires_at = sqlc.arg(upload_expires_at)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status IN ('awaiting_upload', 'rejected', 'expired')
RETURNING *;

-- name: StartVerifying :one
UPDATE artifacts SET status = 'verifying'
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id)
  AND status = 'awaiting_upload' AND upload_expires_at > now()
RETURNING *;
