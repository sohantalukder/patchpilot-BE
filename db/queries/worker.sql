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
