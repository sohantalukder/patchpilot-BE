-- Tenancy baseline: schema privileges, the first tenant tables, forced
-- row-level security, and grants for the runtime roles (ADR-0004).
-- Runtime roles are infrastructure: local compose creates them in
-- infra/docker/postgres/init.sql, production provisioning creates them the same way.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
    r text;
BEGIN
    FOREACH r IN ARRAY ARRAY['pp_customer_api', 'pp_admin_api', 'pp_delivery_api', 'pp_worker'] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r) THEN
            RAISE EXCEPTION 'required role % does not exist; create runtime roles before migrating', r;
        END IF;
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r AND (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb)) THEN
            RAISE EXCEPTION 'role % must be NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB', r;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker;

CREATE TABLE organizations (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY organizations_tenant ON organizations
    USING (id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (id = NULLIF(current_setting('app.org_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE (name) ON organizations TO pp_customer_api;

-- Append-only for runtime roles: no UPDATE or DELETE grant exists.
-- Actor columns are added with identities in P2.
CREATE TABLE audit_events (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id      uuid NOT NULL REFERENCES organizations (id),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    action      text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 100),
    outcome     text NOT NULL CHECK (outcome IN ('success', 'denied', 'failure')),
    request_id  text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 64)
);
CREATE INDEX audit_events_org_time ON audit_events (org_id, occurred_at DESC);

ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_events FORCE ROW LEVEL SECURITY;
CREATE POLICY audit_events_tenant ON audit_events
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

GRANT SELECT, INSERT ON audit_events TO pp_customer_api;

-- +goose Down
DROP TABLE audit_events;
DROP TABLE organizations;
REVOKE USAGE ON SCHEMA public FROM pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker;
GRANT USAGE ON SCHEMA public TO PUBLIC;
