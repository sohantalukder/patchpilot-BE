-- Traces, U5 (ADR-0045): span records, the trace a log or an error belongs
-- to, and each app's trace sample rate. Spans are partitioned and protected
-- like log records (00046) and deleted with an installation's data.

-- +goose Up
CREATE TABLE app_spans (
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
    channel           text,
    device            jsonb NOT NULL,
    screen            text,
    trace_id          text NOT NULL CHECK (trace_id ~ '^[0-9a-f]{32}$'),
    span_id           text NOT NULL CHECK (span_id ~ '^[0-9a-f]{16}$'),
    parent_span_id    text CHECK (parent_span_id ~ '^[0-9a-f]{16}$'),
    op                text NOT NULL CHECK (op IN ('ui.load', 'ui.action', 'http.client', 'app.start.cold', 'app.start.warm', 'custom')),
    description       text NOT NULL,
    duration_ms       integer NOT NULL CHECK (duration_ms BETWEEN 0 AND 3600000),
    status            text NOT NULL CHECK (status IN ('ok', 'error', 'cancelled', 'deadline_exceeded')),
    data              jsonb
) PARTITION BY LIST (retention_days);
CREATE TABLE app_spans_r7 PARTITION OF app_spans FOR VALUES IN (7) PARTITION BY RANGE (day);
CREATE TABLE app_spans_r30 PARTITION OF app_spans FOR VALUES IN (30) PARTITION BY RANGE (day);
CREATE TABLE app_spans_r90 PARTITION OF app_spans FOR VALUES IN (90) PARTITION BY RANGE (day);
CREATE INDEX app_spans_trace ON app_spans (org_id, app_id, trace_id, occurred_at);
CREATE INDEX app_spans_installation ON app_spans (org_id, app_id, installation_hash);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_spans', 'app_spans_r7', 'app_spans_r30', 'app_spans_r90'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY app_spans_tenant ON app_spans USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_spans_purge ON app_spans FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_spans_app_live ON app_spans AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_spans.org_id AND a.id = app_spans.app_id));
GRANT INSERT ON app_spans TO pp_ingest_api;
GRANT SELECT, DELETE ON app_spans TO pp_worker;
GRANT SELECT ON app_spans TO pp_customer_api;

ALTER TABLE app_log_records ADD COLUMN trace_id text CHECK (trace_id ~ '^[0-9a-f]{32}$'), ADD COLUMN span_id text CHECK (span_id ~ '^[0-9a-f]{16}$');
ALTER TABLE app_error_events ADD COLUMN trace_id text CHECK (trace_id ~ '^[0-9a-f]{32}$'), ADD COLUMN span_id text CHECK (span_id ~ '^[0-9a-f]{16}$');
ALTER TABLE app_monitoring_settings ADD COLUMN trace_sample_rate real NOT NULL DEFAULT 0 CHECK (trace_sample_rate BETWEEN 0 AND 1);
GRANT UPDATE (trace_sample_rate) ON app_monitoring_settings TO pp_customer_api;
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check CHECK (kind IN ('log', 'error', 'session', 'span', 'unknown', 'dropped'));

-- +goose Down
DELETE FROM monitor_ingest_daily WHERE kind = 'span';
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check CHECK (kind IN ('log', 'error', 'session', 'unknown', 'dropped'));
REVOKE UPDATE (trace_sample_rate) ON app_monitoring_settings FROM pp_customer_api;
ALTER TABLE app_monitoring_settings DROP COLUMN trace_sample_rate;
ALTER TABLE app_error_events DROP COLUMN trace_id, DROP COLUMN span_id;
ALTER TABLE app_log_records DROP COLUMN trace_id, DROP COLUMN span_id;
DROP TABLE app_spans;
