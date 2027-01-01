-- Dashboards, U7 (ADR-0047): an app's dashboards, shared with its members.
-- Widgets are one JSON array the service checks; version guards concurrent edits.

-- +goose Up
CREATE TABLE app_dashboards (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    id          uuid NOT NULL DEFAULT uuidv7(),
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    days        smallint NOT NULL CHECK (days BETWEEN 1 AND 90),
    widgets     jsonb NOT NULL CHECK (jsonb_typeof(widgets) = 'array' AND octet_length(widgets::text) <= 16384),
    version     integer NOT NULL DEFAULT 1,
    created_by  uuid,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_by  uuid,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
ALTER TABLE app_dashboards ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_dashboards FORCE ROW LEVEL SECURITY;
CREATE POLICY app_dashboards_tenant ON app_dashboards USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_dashboards_purge ON app_dashboards FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_dashboards_app_live ON app_dashboards AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_dashboards.org_id AND a.id = app_dashboards.app_id));
GRANT SELECT, INSERT, DELETE, UPDATE (name, days, widgets, version, updated_by, updated_at) ON app_dashboards TO pp_customer_api;

-- +goose Down
DROP TABLE app_dashboards;
