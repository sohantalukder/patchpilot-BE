-- First staff_admin bootstrap (ADR-0003 item 6). Run by two people together,
-- as the schema owner (pp_owner) over the private admin network, never through
-- admin-api. :'staff_email' is a staff identity that has already signed in to
-- admin-api once (so it exists in staff.identities). The grant and its audit
-- event commit together or not at all. A staff_admin holds every role (founder
-- decision 2026-12-26), so all five are granted, each with an audit event.
--
--   psql "$MIGRATION_DATABASE_URL" -v ON_ERROR_STOP=1 \
--        -v staff_email=first.admin@example.com -v request_id=bootstrap-YYYYMMDD \
--        -f docs/ops/staff-bootstrap.sql
BEGIN;

-- Refuse if any staff_admin already exists: later grants go through admin-api.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM staff.role_assignments WHERE role = 'staff_admin') THEN
        RAISE EXCEPTION 'a staff_admin already exists; use admin-api StaffService instead';
    END IF;
END
$$;

WITH target AS (
    SELECT id FROM staff.identities WHERE email = :'staff_email'
), granted AS (
    INSERT INTO staff.role_assignments (identity_id, role, granted_by)
    SELECT id, r.role, NULL FROM target
    CROSS JOIN (VALUES ('staff_admin'), ('support'), ('billing'), ('operations'), ('security')) AS r (role)
    RETURNING identity_id
)
INSERT INTO staff.audit_events (actor_id, action, outcome, target_type, target_id, request_id)
SELECT NULL, 'staff_role.bootstrap', 'success', 'staff_identity', identity_id, :'request_id' FROM granted;

-- Exactly one staff_admin, or roll back.
DO $$
BEGIN
    IF (SELECT count(*) FROM staff.role_assignments WHERE role = 'staff_admin') <> 1 THEN
        RAISE EXCEPTION 'bootstrap did not grant exactly one staff_admin (is the email a signed-in staff identity?)';
    END IF;
END
$$;

COMMIT;
