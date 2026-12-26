-- Support access grants, customer side (ADR-0020), under the tenant policy.

-- name: ListSupportGrants :many
-- One page, newest request first by (requested_at, id). search matches the
-- staff member's name, the purpose or the status.
SELECT id, staff_name, purpose, status, requested_at, decided_at, expires_at, revoked_at
FROM support_grants
WHERE org_id = sqlc.arg(org_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (requested_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR staff_name ILIKE sqlc.arg(search)::text
       OR purpose ILIKE sqlc.arg(search)::text OR status ILIKE sqlc.arg(search)::text)
ORDER BY requested_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: ApproveSupportGrant :execrows
UPDATE support_grants
SET status = 'active', decided_by = $3, decided_at = now(), expires_at = now() + make_interval(hours => sqlc.arg(hours)::int)
WHERE org_id = $1 AND id = $2 AND status = 'requested';

-- name: DeclineSupportGrant :execrows
UPDATE support_grants
SET status = 'declined', decided_by = $3, decided_at = now()
WHERE org_id = $1 AND id = $2 AND status = 'requested';

-- name: RevokeSupportGrant :execrows
UPDATE support_grants
SET status = 'revoked', revoked_by = $3, revoked_at = now()
WHERE org_id = $1 AND id = $2 AND status = 'active' AND expires_at > now();
