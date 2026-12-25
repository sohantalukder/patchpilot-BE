-- The staff audit log (P9.3), for staff admins and security.

-- name: StaffListAudit :many
SELECT e.id, e.occurred_at, e.action, e.outcome, e.target_type, e.target_id, e.request_id,
       coalesce(nullif(i.display_name, ''), i.email, 'System')::text AS actor_name
FROM staff.audit_events e
LEFT JOIN staff.identities i ON i.id = e.actor_id
ORDER BY e.occurred_at DESC, e.id DESC
LIMIT sqlc.arg(max_rows);
