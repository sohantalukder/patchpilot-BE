-- P14 app monitoring, phase A1 (ADR-0036): what ingest-api stores. Records
-- are untrusted input from devices. Log records are partitioned by retention
-- class (the plan's days, at most 90) and then by day; sessions and record IDs
-- by day. `migrate partitions` creates and drops the day partitions as
-- pp_owner; no runtime role holds DDL rights. Errors wait in an inbox for the
-- worker (phase A2). Monitoring is off until a customer turns it on: an app
-- without a settings row is paused.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'pp_ingest_api') THEN
        RAISE EXCEPTION 'required role pp_ingest_api does not exist; create runtime roles before migrating';
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'pp_ingest_api' AND (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb)) THEN
        RAISE EXCEPTION 'role pp_ingest_api must be NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB';
    END IF;
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public, ops TO pp_ingest_api;
-- Method, path, status and timing only: the ingest handlers never let a body reach the request log.
GRANT INSERT ON ops.request_logs, ops.app_logs, ops.crashes TO pp_ingest_api;

-- What ingest-api reads to judge a request: does the app exist on this
-- platform and isn't it being deleted, and which plan is the organization on.
GRANT SELECT (org_id, id, delete_after) ON apps TO pp_ingest_api;
GRANT SELECT (org_id, app_id, platform) ON app_platforms TO pp_ingest_api;
GRANT SELECT (org_id, plan_id, status, past_due_since) ON subscriptions TO pp_ingest_api;
GRANT SELECT (id, code, retention_days, status, version) ON plans TO pp_ingest_api;
CREATE POLICY plans_ingest_read ON plans FOR SELECT TO pp_ingest_api USING (status = 'published');

-- Per app: monitoring on, paused (collect and send nothing, keep the queue) or
-- off (also delete what the device holds), and the capture options.
CREATE TABLE app_monitoring_settings (
    org_id               uuid NOT NULL,
    app_id               uuid NOT NULL,
    monitoring           text NOT NULL DEFAULT 'paused' CHECK (monitoring IN ('on', 'paused', 'off')),
    capture_screenshot   boolean NOT NULL DEFAULT false,
    capture_video        boolean NOT NULL DEFAULT false,
    capture_taps         boolean NOT NULL DEFAULT false,
    launch_crash_wait_ms integer NOT NULL DEFAULT 2000 CHECK (launch_crash_wait_ms BETWEEN 0 AND 2000),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- Stops for one app version, OS version or SDK ("name@version").
CREATE TABLE app_monitoring_stops (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    dimension  text NOT NULL CHECK (dimension IN ('app_version', 'os_version', 'sdk_version')),
    value      text NOT NULL CHECK (char_length(value) BETWEEN 1 AND 100),
    monitoring text NOT NULL CHECK (monitoring IN ('paused', 'off')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, dimension, value),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- Every stored record and batch ID by the day it arrived: a record whose ID
-- is here within the last three days is a duplicate. Kept four days.
CREATE TABLE monitor_record_ids (
    org_id uuid NOT NULL,
    app_id uuid NOT NULL,
    day    date NOT NULL,
    id     uuid NOT NULL,
    PRIMARY KEY (org_id, app_id, day, id)
) PARTITION BY RANGE (day);

CREATE TABLE app_log_records (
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
    verified          boolean NOT NULL,
    sdk_name          text NOT NULL,
    sdk_version       text NOT NULL,
    app_version       text NOT NULL,
    app_build         text NOT NULL,
    update_id         uuid,
    bundle_digest     text,
    dart_build_id     text,
    channel           text,
    debug             boolean NOT NULL,
    device            jsonb NOT NULL,
    screen            text,
    severity          text NOT NULL CHECK (severity IN ('debug', 'info', 'warning', 'error')),
    logger            text,
    body              text NOT NULL,
    attributes        jsonb,
    truncated         boolean NOT NULL
) PARTITION BY LIST (retention_days);
CREATE TABLE app_log_records_r7 PARTITION OF app_log_records FOR VALUES IN (7) PARTITION BY RANGE (day);
CREATE TABLE app_log_records_r30 PARTITION OF app_log_records FOR VALUES IN (30) PARTITION BY RANGE (day);
CREATE TABLE app_log_records_r90 PARTITION OF app_log_records FOR VALUES IN (90) PARTITION BY RANGE (day);
CREATE INDEX app_log_records_app_time ON app_log_records (org_id, app_id, occurred_at DESC);

-- One row per session for 8 days. The status only moves up: started, ok,
-- abnormal, crashed (monitor-v1 "Session").
CREATE TABLE app_sessions (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    started_day       date NOT NULL,
    id                uuid NOT NULL,
    started_at        timestamptz NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    platform          text NOT NULL CHECK (platform IN ('android', 'ios')),
    verified          boolean NOT NULL,
    foreground        boolean NOT NULL,
    app_version       text NOT NULL,
    app_build         text NOT NULL,
    update_id         uuid,
    bundle_digest     text,
    dart_build_id     text,
    channel           text,
    debug             boolean NOT NULL,
    status            text NOT NULL CHECK (status IN ('started', 'ok', 'abnormal', 'crashed')),
    duration_ms       bigint CHECK (duration_ms BETWEEN 0 AND 604800000),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, started_day, id)
) PARTITION BY RANGE (started_day);

-- Errors waiting for the worker, which symbolicates, groups and deletes each row (phase A2).
CREATE TABLE app_error_inbox (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    id                uuid NOT NULL,
    retention_days    smallint NOT NULL CHECK (retention_days IN (7, 30, 90)),
    received_at       timestamptz NOT NULL DEFAULT now(),
    occurred_at       timestamptz NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    session_id        uuid NOT NULL,
    platform          text NOT NULL CHECK (platform IN ('android', 'ios')),
    verified          boolean NOT NULL,
    sdk_name          text NOT NULL,
    sdk_version       text NOT NULL,
    session           jsonb NOT NULL,
    device            jsonb NOT NULL,
    record            jsonb NOT NULL,
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX app_error_inbox_received ON app_error_inbox (received_at);

-- Per app and UTC day: records by kind and outcome, and what devices dropped
-- by reason (kind 'dropped'). The daily cap reads the accepted counts.
CREATE TABLE monitor_ingest_daily (
    org_id  uuid NOT NULL,
    app_id  uuid NOT NULL,
    day     date NOT NULL,
    kind    text NOT NULL CHECK (kind IN ('log', 'error', 'session', 'unknown', 'dropped')),
    outcome text NOT NULL CHECK (outcome ~ '^[a-zA-Z]{1,20}$'),
    n       bigint NOT NULL CHECK (n >= 0),
    PRIMARY KEY (org_id, app_id, day, kind, outcome),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- Forced RLS on every table; the partitioned parents carry the policies and
-- `migrate partitions` forces RLS on each partition, which has no grants.
-- Each table also follows its app's deletion (00045) and an organization's purge (00043).
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_monitoring_settings', 'app_monitoring_stops', 'monitor_record_ids', 'app_log_records',
                             'app_log_records_r7', 'app_log_records_r30', 'app_log_records_r90', 'app_sessions',
                             'app_error_inbox', 'monitor_ingest_daily'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['app_monitoring_settings', 'app_monitoring_stops', 'monitor_record_ids', 'app_log_records',
                             'app_sessions', 'app_error_inbox', 'monitor_ingest_daily'] LOOP
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
                       ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)',
                       t || '_purge', t);
        EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
                       t || '_app_live', t, t, t);
    END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT ON app_monitoring_settings, app_monitoring_stops TO pp_ingest_api;
GRANT SELECT, INSERT ON monitor_record_ids TO pp_ingest_api;
GRANT INSERT ON app_log_records, app_error_inbox TO pp_ingest_api;
GRANT SELECT, INSERT, UPDATE (status, duration_ms, verified, updated_at) ON app_sessions TO pp_ingest_api;
GRANT SELECT, INSERT, UPDATE (n) ON monitor_ingest_daily TO pp_ingest_api;
-- Staff have no path to monitoring data (ADR-0036 §25): pp_admin_api gets no grant.

-- +goose Down
DROP TABLE monitor_ingest_daily;
DROP TABLE app_error_inbox;
DROP TABLE app_sessions;
DROP TABLE app_log_records;
DROP TABLE monitor_record_ids;
DROP TABLE app_monitoring_stops;
DROP TABLE app_monitoring_settings;
DROP POLICY plans_ingest_read ON plans;
REVOKE SELECT (id, code, retention_days, status, version) ON plans FROM pp_ingest_api;
REVOKE SELECT (org_id, plan_id, status, past_due_since) ON subscriptions FROM pp_ingest_api;
REVOKE SELECT (org_id, app_id, platform) ON app_platforms FROM pp_ingest_api;
REVOKE SELECT (org_id, id, delete_after) ON apps FROM pp_ingest_api;
REVOKE INSERT ON ops.request_logs, ops.app_logs, ops.crashes FROM pp_ingest_api;
REVOKE USAGE ON SCHEMA public, ops FROM pp_ingest_api;
