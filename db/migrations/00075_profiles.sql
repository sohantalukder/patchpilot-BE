-- UI profiling, S13 (ADR-0058): a profile sample rate per app, and profile
-- records partitioned and protected like spans (00062).

-- +goose Up
ALTER TABLE app_monitoring_settings ADD COLUMN profile_sample_rate real NOT NULL DEFAULT 0 CHECK (profile_sample_rate BETWEEN 0 AND 1);
GRANT UPDATE (profile_sample_rate) ON app_monitoring_settings TO pp_customer_api;

CREATE TABLE app_profiles (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    retention_days    smallint NOT NULL CHECK (retention_days IN (7, 30, 90)),
    day               date NOT NULL,
    id                uuid NOT NULL,
    occurred_at       timestamptz NOT NULL,
    received_at       timestamptz NOT NULL DEFAULT now(),
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    session_id        uuid NOT NULL,
    platform          text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version       text NOT NULL,
    app_build         text NOT NULL,
    channel           text,
    trace_id          text NOT NULL CHECK (trace_id ~ '^[0-9a-f]{32}$'),
    screen            text,
    duration_ms       integer NOT NULL CHECK (duration_ms BETWEEN 0 AND 10000),
    profile           jsonb NOT NULL CHECK (octet_length(profile::text) <= 524288)
) PARTITION BY LIST (retention_days);
CREATE TABLE app_profiles_r7 PARTITION OF app_profiles FOR VALUES IN (7) PARTITION BY RANGE (day);
CREATE TABLE app_profiles_r30 PARTITION OF app_profiles FOR VALUES IN (30) PARTITION BY RANGE (day);
CREATE TABLE app_profiles_r90 PARTITION OF app_profiles FOR VALUES IN (90) PARTITION BY RANGE (day);
CREATE INDEX app_profiles_recent ON app_profiles (org_id, app_id, occurred_at);
CREATE INDEX app_profiles_installation ON app_profiles (org_id, app_id, installation_hash);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_profiles', 'app_profiles_r7', 'app_profiles_r30', 'app_profiles_r90'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY app_profiles_tenant ON app_profiles USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_profiles_purge ON app_profiles FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_profiles_app_live ON app_profiles AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_profiles.org_id AND a.id = app_profiles.app_id));
GRANT INSERT ON app_profiles TO pp_ingest_api;
GRANT SELECT, DELETE ON app_profiles TO pp_worker;
GRANT SELECT ON app_profiles TO pp_customer_api;

ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check
    CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'replay', 'feedback', 'profile', 'unknown', 'dropped'));

-- +goose Down
DELETE FROM monitor_ingest_daily WHERE kind = 'profile';
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check
    CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'replay', 'feedback', 'unknown', 'dropped'));
DROP TABLE app_profiles;
REVOKE UPDATE (profile_sample_rate) ON app_monitoring_settings FROM pp_customer_api;
ALTER TABLE app_monitoring_settings DROP COLUMN profile_sample_rate;
