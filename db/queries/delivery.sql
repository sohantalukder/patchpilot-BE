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
