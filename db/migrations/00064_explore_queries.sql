-- Explore, U6 (ADR-0046): a member's saved Explore queries, private to them,
-- at most 20 per app (checked by the service). Each keeps its dataset,
-- measure, group, filter and period as one JSON object.

-- +goose Up
CREATE TABLE app_explore_queries (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    id          uuid NOT NULL DEFAULT uuidv7(),
    identity_id uuid NOT NULL,
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    spec        jsonb NOT NULL CHECK (jsonb_typeof(spec) = 'object' AND octet_length(spec::text) <= 2048),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    FOREIGN KEY (org_id, identity_id) REFERENCES memberships (org_id, identity_id) ON DELETE CASCADE
);
CREATE INDEX app_explore_queries_member ON app_explore_queries (org_id, app_id, identity_id, created_at);
ALTER TABLE app_explore_queries ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_explore_queries FORCE ROW LEVEL SECURITY;
CREATE POLICY app_explore_queries_tenant ON app_explore_queries USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_explore_queries_purge ON app_explore_queries FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_explore_queries_app_live ON app_explore_queries AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_explore_queries.org_id AND a.id = app_explore_queries.app_id));
GRANT SELECT, INSERT, DELETE ON app_explore_queries TO pp_customer_api;

-- +goose Down
DROP TABLE app_explore_queries;
