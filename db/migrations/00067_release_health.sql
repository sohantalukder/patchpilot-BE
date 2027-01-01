-- Release health, S2 (ADR-0049): sessions that had an error, days ingest
-- touched, and 90 days of daily counters per release the worker recomputes
-- from the session rows.

-- +goose Up
ALTER TABLE app_sessions ADD COLUMN errored boolean NOT NULL DEFAULT false;
GRANT UPDATE (errored) ON app_sessions TO pp_ingest_api;

CREATE TABLE app_release_dirty_days (
    org_id    uuid NOT NULL,
    app_id    uuid NOT NULL,
    day       date NOT NULL,
    marked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, day),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX app_release_dirty_days_marked ON app_release_dirty_days (marked_at);

-- One row per day, release, platform, channel and OTA update (the nil UUID
-- for the store build). durations counts ended sessions per length bucket
-- (ADR-0049 §6; the buckets are fixed in code).
CREATE TABLE app_release_days (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    day         date NOT NULL,
    app_version text NOT NULL,
    platform    text NOT NULL,
    channel     text NOT NULL,
    update_id   uuid NOT NULL,
    sessions    integer NOT NULL CHECK (sessions >= 0),
    errored     integer NOT NULL CHECK (errored >= 0),
    abnormal    integer NOT NULL CHECK (abnormal >= 0),
    crashed     integer NOT NULL CHECK (crashed >= 0),
    durations   integer[] NOT NULL,
    first_at    timestamptz NOT NULL,
    last_at     timestamptz NOT NULL,
    PRIMARY KEY (org_id, app_id, day, app_version, platform, channel, update_id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- One row per installation a day, release, platform and channel, for exact crash-free installations.
CREATE TABLE app_release_installations (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    day               date NOT NULL,
    app_version       text NOT NULL,
    platform          text NOT NULL,
    channel           text NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    crashed           boolean NOT NULL,
    PRIMARY KEY (org_id, app_id, day, app_version, platform, channel, installation_hash),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX app_release_installations_installation ON app_release_installations (org_id, app_id, installation_hash);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_release_dirty_days', 'app_release_days', 'app_release_installations'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)',
            t || '_purge', t);
        EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
            t || '_app_live', t, t, t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The worker claims dirty days across tenants; the recompute runs in the claimed day's tenant context.
CREATE POLICY app_release_dirty_days_worker ON app_release_dirty_days TO pp_worker USING (true) WITH CHECK (true);

GRANT INSERT ON app_release_dirty_days TO pp_ingest_api;
-- FOR UPDATE SKIP LOCKED needs an UPDATE right; one timestamp column is the narrowest.
GRANT SELECT, INSERT, DELETE, UPDATE (marked_at) ON app_release_dirty_days TO pp_worker;
GRANT SELECT, INSERT, DELETE ON app_release_days, app_release_installations TO pp_worker;
GRANT SELECT ON app_release_days, app_release_installations TO pp_customer_api;

-- +goose Down
DROP TABLE app_release_installations;
DROP TABLE app_release_days;
DROP TABLE app_release_dirty_days;
REVOKE UPDATE (errored) ON app_sessions FROM pp_ingest_api;
ALTER TABLE app_sessions DROP COLUMN errored;
