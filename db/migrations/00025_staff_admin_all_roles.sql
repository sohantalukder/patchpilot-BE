-- Founder decision 2026-12-26: a staff_admin holds every staff role. Grants are
-- real rows (audited, revocable); admin-api adds them whenever it grants
-- staff_admin, and this backfills admins that exist today.

-- +goose Up
WITH granted AS (
    INSERT INTO staff.role_assignments (identity_id, role, granted_by)
    SELECT a.identity_id, r.role, NULL
    FROM staff.role_assignments a
    CROSS JOIN (VALUES ('support'), ('billing'), ('operations'), ('security')) AS r (role)
    WHERE a.role = 'staff_admin'
    ON CONFLICT DO NOTHING
    RETURNING identity_id
)
INSERT INTO staff.audit_events (actor_id, action, outcome, target_type, target_id, request_id)
SELECT NULL, 'staff_role.grant', 'success', 'staff_identity', identity_id, 'migration-00025' FROM granted;

-- +goose Down
-- Grants stay: they may have been used, and the audit trail records them. Revoke through admin-api if needed.
SELECT 1;
