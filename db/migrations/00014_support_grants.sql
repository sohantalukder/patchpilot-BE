-- P9.1: support access grants (ADR-0020). A support staff member asks for
-- read-only access to one organization; an owner consents for 1 to 72 hours.
-- The database admits admin-api's reads only under an active grant held by
-- the staff identity admin-api sets in app.staff_id for the transaction.

-- +goose Up
CREATE TABLE support_grants (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id       uuid NOT NULL REFERENCES organizations (id),
    staff_id     uuid NOT NULL REFERENCES staff.identities (id),
    -- Shown to the customer; customer-api can't read the staff schema.
    staff_name   text NOT NULL CHECK (char_length(staff_name) BETWEEN 1 AND 100),
    purpose      text NOT NULL CHECK (char_length(purpose) BETWEEN 10 AND 500),
    scope        text NOT NULL DEFAULT 'read' CHECK (scope = 'read'),
    status       text NOT NULL DEFAULT 'requested' CHECK (status IN ('requested', 'active', 'declined', 'revoked')),
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by   uuid REFERENCES auth.identities (id),
    decided_at   timestamptz,
    expires_at   timestamptz,
    revoked_by   uuid REFERENCES auth.identities (id),
    revoked_at   timestamptz,
    CHECK ((status = 'requested') = (decided_at IS NULL)),
    CHECK ((status IN ('active', 'revoked')) = (expires_at IS NOT NULL)),
    CHECK (expires_at IS NULL OR expires_at <= decided_at + interval '72 hours'),
    CHECK ((status = 'revoked') = (revoked_at IS NOT NULL))
);
-- One open request or grant per staff member and organization; an expired
-- active row still counts until it is revoked or a new request replaces it.
CREATE UNIQUE INDEX support_grants_open ON support_grants (org_id, staff_id) WHERE status IN ('requested', 'active');
CREATE INDEX support_grants_staff ON support_grants (staff_id, requested_at DESC);

ALTER TABLE support_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE support_grants FORCE ROW LEVEL SECURITY;
-- Customers see and decide their organization's grants.
CREATE POLICY support_grants_tenant ON support_grants TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
-- Staff see and create only their own.
CREATE POLICY support_grants_staff ON support_grants TO pp_admin_api
    USING (staff_id = NULLIF(current_setting('app.staff_id', true), '')::uuid)
    WITH CHECK (staff_id = NULLIF(current_setting('app.staff_id', true), '')::uuid AND status = 'requested');
GRANT SELECT, UPDATE (status, decided_by, decided_at, expires_at, revoked_by, revoked_at) ON support_grants TO pp_customer_api;
GRANT SELECT, INSERT (org_id, staff_id, staff_name, purpose) ON support_grants TO pp_admin_api;
-- The worker expires nothing: a grant ends at expires_at by itself.

-- True when the transaction's staff identity holds an active, unexpired grant for org.
CREATE FUNCTION support_grant_allows(org uuid) RETURNS boolean
    LANGUAGE sql STABLE SET search_path = public AS $$
    SELECT EXISTS (
        SELECT 1 FROM support_grants
        WHERE org_id = org
          AND staff_id = NULLIF(current_setting('app.staff_id', true), '')::uuid
          AND status = 'active' AND expires_at > now())
$$;
REVOKE ALL ON FUNCTION support_grant_allows(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION support_grant_allows(uuid) TO pp_admin_api;

-- The support view. Each table admits admin-api's reads only under a grant:
-- a permissive policy lets the rows in, and a restrictive one makes sure the
-- tenant policies (which trust app.org_id) can't let admin-api in on their own.
-- The organization policies applied to every role; the membership one reads
-- memberships, which admin-api must not see. Scope both to their real users.
ALTER POLICY organizations_tenant ON organizations TO pp_customer_api, pp_owner;
ALTER POLICY organizations_member ON organizations TO pp_customer_api, pp_owner;
GRANT SELECT (id, name) ON organizations TO pp_admin_api;
CREATE POLICY organizations_support ON organizations FOR SELECT TO pp_admin_api USING (support_grant_allows(id));
CREATE POLICY organizations_support_only ON organizations AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(id));

GRANT SELECT (id, org_id, name, slug, framework, created_at) ON apps TO pp_admin_api;
CREATE POLICY apps_support ON apps FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));
CREATE POLICY apps_support_only ON apps AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));

GRANT SELECT (id, org_id, app_id, name, protected) ON channels TO pp_admin_api;
CREATE POLICY channels_support ON channels FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));
CREATE POLICY channels_support_only ON channels AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));

GRANT SELECT (id, org_id, app_id, platform, channel_id, update_id, state, max_basis_points, created_at) ON deployments TO pp_admin_api;
CREATE POLICY deployments_support ON deployments FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));
CREATE POLICY deployments_support_only ON deployments AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));

GRANT SELECT (id, org_id, app_id, platform, number, status, created_at) ON updates TO pp_admin_api;
CREATE POLICY updates_support ON updates FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));
CREATE POLICY updates_support_only ON updates AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));

-- Audit: staff read the organization's recent events and record each view
-- there, so the customer sees who looked. Never actor_id or target_id.
GRANT SELECT (id, org_id, occurred_at, action, outcome, actor_type, target_type) ON audit_events TO pp_admin_api;
GRANT INSERT (org_id, action, outcome, request_id, actor_type, target_type, target_id) ON audit_events TO pp_admin_api;
CREATE POLICY audit_events_support ON audit_events TO pp_admin_api
    USING (support_grant_allows(org_id)) WITH CHECK (support_grant_allows(org_id) AND actor_type = 'system');
CREATE POLICY audit_events_support_only ON audit_events AS RESTRICTIVE TO pp_admin_api
    USING (support_grant_allows(org_id)) WITH CHECK (support_grant_allows(org_id) AND actor_type = 'system');

-- +goose Down
DROP POLICY audit_events_support_only ON audit_events;
DROP POLICY audit_events_support ON audit_events;
REVOKE SELECT, INSERT ON audit_events FROM pp_admin_api;
DROP POLICY updates_support_only ON updates;
DROP POLICY updates_support ON updates;
REVOKE SELECT ON updates FROM pp_admin_api;
DROP POLICY deployments_support_only ON deployments;
DROP POLICY deployments_support ON deployments;
REVOKE SELECT ON deployments FROM pp_admin_api;
DROP POLICY channels_support_only ON channels;
DROP POLICY channels_support ON channels;
REVOKE SELECT ON channels FROM pp_admin_api;
DROP POLICY apps_support_only ON apps;
DROP POLICY apps_support ON apps;
REVOKE SELECT ON apps FROM pp_admin_api;
DROP POLICY organizations_support_only ON organizations;
DROP POLICY organizations_support ON organizations;
REVOKE SELECT ON organizations FROM pp_admin_api;
ALTER POLICY organizations_member ON organizations TO PUBLIC;
ALTER POLICY organizations_tenant ON organizations TO PUBLIC;
DROP FUNCTION support_grant_allows(uuid);
DROP TABLE support_grants;
