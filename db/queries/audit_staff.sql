-- The staff audit log (P9.3), for staff admins and security.

-- name: StaffListAudit :many
-- One page, newest first by (occurred_at, id). search matches who acted, the
-- action in words ("staff.role_grant" reads "staff role grant") or the target type.
SELECT * FROM (
    SELECT e.id, e.occurred_at, e.action, e.outcome, e.target_type, e.target_id, e.request_id,
           coalesce(nullif(i.display_name, ''), i.email, 'System')::text AS actor_name
    FROM staff.audit_events e
    LEFT JOIN staff.identities i ON i.id = e.actor_id
    WHERE (sqlc.narg(before_time)::timestamptz IS NULL
           OR (e.occurred_at, e.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
) x
WHERE sqlc.arg(search)::text = '' OR x.actor_name ILIKE sqlc.arg(search)::text
   OR translate(x.action, '._', '  ') ILIKE sqlc.arg(search)::text OR x.target_type ILIKE sqlc.arg(search)::text
ORDER BY x.occurred_at DESC, x.id DESC
LIMIT sqlc.arg(max_rows);