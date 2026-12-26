-- Support access grants, staff side (ADR-0020). Every query runs in a
-- transaction where admin-api has set app.staff_id (and app.request_id, for
-- the request audit trigger); the database admits organization rows only
-- under that staff member's active grant.

-- name: SupportSetStaff :exec
SELECT set_config('app.staff_id', sqlc.arg(staff_id)::text, true), set_config('app.request_id', sqlc.arg(request_id)::text, true);

-- name: SupportRequestGrant :one
INSERT INTO support_grants (org_id, staff_id, staff_name, purpose)
VALUES ($1, $2, $3, $4)
RETURNING id, requested_at;

-- name: SupportListMyGrants :many
-- One page, newest request first by (requested_at, id). search matches the
-- organization name, purpose or status.
SELECT g.id, g.org_id, o.name AS org_name, g.purpose, g.status, g.requested_at, g.decided_at, g.expires_at, g.revoked_at
FROM support_grants g
LEFT JOIN organizations o ON o.id = g.org_id
WHERE g.staff_id = sqlc.arg(staff_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (g.requested_at, g.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR o.name ILIKE sqlc.arg(search)::text
       OR g.purpose ILIKE sqlc.arg(search)::text OR g.status ILIKE sqlc.arg(search)::text)
ORDER BY g.requested_at DESC, g.id DESC
LIMIT sqlc.arg(max_rows);

-- name: SupportViewOrganization :one
SELECT id, name FROM organizations WHERE id = $1;

-- name: SupportViewApps :many
SELECT id, name, slug, framework, created_at FROM apps WHERE org_id = $1 ORDER BY name;

-- name: SupportViewChannels :many
SELECT id, app_id, name, protected FROM channels WHERE org_id = $1 ORDER BY app_id, name;

-- name: SupportViewDeployments :many
SELECT d.id, d.app_id, d.platform, d.channel_id, d.state, d.max_basis_points, d.created_at,
       coalesce(u.number, 0)::integer AS update_number, coalesce(r.number, 0)::integer AS revision_number
FROM deployments d
LEFT JOIN updates u ON u.id = d.update_id
LEFT JOIN data_revisions r ON r.id = d.revision_id
WHERE d.org_id = $1
ORDER BY d.created_at DESC
LIMIT 50;

-- name: SupportViewAudit :many
SELECT id, occurred_at, action, outcome, actor_type, target_type FROM audit_events WHERE org_id = $1 ORDER BY occurred_at DESC LIMIT 100;

-- name: SupportRecordView :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
VALUES ($1, 'support.view', 'success', $2, 'system', 'staff_identity', $3);

-- name: SupportStaffName :one
SELECT coalesce(nullif(display_name, ''), email)::text FROM staff.identities WHERE id = $1;
