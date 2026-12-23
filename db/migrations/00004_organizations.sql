-- P2.3: organizations, memberships and invitations (customer), staff roles and
-- staff audit (staff). Tenant tables follow ADR-0004: org_id on every row,
-- UNIQUE (org_id, id), forced RLS.
--
-- Two transaction-local settings besides app.org_id widen what a customer-api
-- transaction may see, and both are set by the server from verified values,
-- never from client input:
--   app.identity_id  the signed-in identity: its own memberships and the
--                    organizations they belong to (to list "my organizations"
--                    and to check membership before entering an org);
--   app.invite_hash  hex SHA-256 of a presented invitation token: that one
--                    invitation (to accept it before being a member).

-- +goose Up
CREATE TABLE memberships (
    id          uuid NOT NULL DEFAULT uuidv7(),
    org_id      uuid NOT NULL REFERENCES organizations (id),
    identity_id uuid NOT NULL REFERENCES auth.identities (id),
    role        text NOT NULL CHECK (role IN ('owner', 'admin', 'developer', 'release_manager', 'approver', 'qa', 'viewer', 'billing')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, identity_id)
);
CREATE INDEX memberships_identity ON memberships (identity_id);

ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY memberships_tenant ON memberships
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY memberships_own ON memberships FOR SELECT
    USING (identity_id = NULLIF(current_setting('app.identity_id', true), '')::uuid);

CREATE POLICY organizations_member ON organizations FOR SELECT
    USING (id IN (SELECT org_id FROM memberships
                  WHERE identity_id = NULLIF(current_setting('app.identity_id', true), '')::uuid));

CREATE TABLE invitations (
    id          uuid NOT NULL DEFAULT uuidv7(),
    org_id      uuid NOT NULL REFERENCES organizations (id),
    email       text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 320 AND email = lower(email)),
    role        text NOT NULL CHECK (role IN ('admin', 'developer', 'release_manager', 'approver', 'qa', 'viewer', 'billing')),
    token_hash  bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    invited_by  uuid NOT NULL REFERENCES auth.identities (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    accepted_by uuid REFERENCES auth.identities (id),
    revoked_at  timestamptz,
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    CHECK (accepted_at IS NULL OR revoked_at IS NULL)
);

ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations FORCE ROW LEVEL SECURITY;
CREATE POLICY invitations_tenant ON invitations
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY invitations_by_token ON invitations FOR SELECT
    USING (token_hash = decode(NULLIF(current_setting('app.invite_hash', true), ''), 'hex'));

-- Audit actors and targets. Identifiers only: no email, name or token (no PII payload).
ALTER TABLE audit_events
    ADD COLUMN actor_type  text NOT NULL DEFAULT 'system' CHECK (actor_type IN ('identity', 'api_token', 'system')),
    ADD COLUMN actor_id    uuid,
    ADD COLUMN target_type text CHECK (char_length(target_type) BETWEEN 1 AND 50),
    ADD COLUMN target_id   uuid;

GRANT SELECT, INSERT, DELETE ON memberships TO pp_customer_api;
GRANT UPDATE (role) ON memberships TO pp_customer_api;
GRANT SELECT, INSERT ON invitations TO pp_customer_api;
GRANT UPDATE (accepted_at, accepted_by, revoked_at) ON invitations TO pp_customer_api;

-- Staff roles (ADR-0003). Granting the first staff-admin is an offline,
-- audited procedure (docs/ops/staff-bootstrap.md); admin-api never lets a
-- staff member grant a role to themselves.
CREATE TABLE staff.role_assignments (
    identity_id uuid NOT NULL REFERENCES staff.identities (id),
    role        text NOT NULL CHECK (role IN ('support', 'billing', 'operations', 'security', 'staff_admin')),
    granted_by  uuid REFERENCES staff.identities (id),
    granted_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (identity_id, role),
    CHECK (granted_by IS DISTINCT FROM identity_id)
);

-- Append-only for admin-api: no UPDATE or DELETE grant.
CREATE TABLE staff.audit_events (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    actor_id    uuid REFERENCES staff.identities (id),
    action      text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 100),
    outcome     text NOT NULL CHECK (outcome IN ('success', 'denied', 'failure')),
    target_type text CHECK (char_length(target_type) BETWEEN 1 AND 50),
    target_id   uuid,
    request_id  text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 64)
);
CREATE INDEX staff_audit_events_time ON staff.audit_events (occurred_at DESC);

GRANT SELECT, INSERT, DELETE ON staff.role_assignments TO pp_admin_api;
GRANT SELECT, INSERT ON staff.audit_events TO pp_admin_api;

-- +goose Down
DROP TABLE staff.audit_events;
DROP TABLE staff.role_assignments;
ALTER TABLE audit_events DROP COLUMN target_id, DROP COLUMN target_type, DROP COLUMN actor_id, DROP COLUMN actor_type;
DROP TABLE invitations;
DROP POLICY organizations_member ON organizations;
DROP TABLE memberships;
