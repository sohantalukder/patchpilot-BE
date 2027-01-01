-- Custom metrics, S8 (ADR-0053): metric records, partitioned and protected
-- like spans (00062) and deleted with an installation's data.

-- +goose Up
CREATE TABLE app_metrics (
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
    app_version       text NOT NULL,
    app_build         text NOT NULL,
    channel           text,
    device            jsonb NOT NULL,
    name              text NOT NULL CHECK (name ~ '^[A-Za-z][A-Za-z0-9._-]{0,127}$'),
    type              text NOT NULL CHECK (type IN ('counter', 'distribution', 'gauge')),
    value             double precision NOT NULL CHECK (value BETWEEN -1e15 AND 1e15),
    unit              text NOT NULL DEFAULT '' CHECK (unit IN ('', 'none', 'ms', 's', 'byte', 'kb', 'mb', 'percent', 'count')),
    tags              jsonb
) PARTITION BY LIST (retention_days);
CREATE TABLE app_metrics_r7 PARTITION OF app_metrics FOR VALUES IN (7) PARTITION BY RANGE (day);
CREATE TABLE app_metrics_r30 PARTITION OF app_metrics FOR VALUES IN (30) PARTITION BY RANGE (day);
CREATE TABLE app_metrics_r90 PARTITION OF app_metrics FOR VALUES IN (90) PARTITION BY RANGE (day);
CREATE INDEX app_metrics_name ON app_metrics (org_id, app_id, name, occurred_at);
CREATE INDEX app_metrics_installation ON app_metrics (org_id, app_id, installation_hash);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_metrics', 'app_metrics_r7', 'app_metrics_r30', 'app_metrics_r90'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY app_metrics_tenant ON app_metrics USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_metrics_purge ON app_metrics FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_metrics_app_live ON app_metrics AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_metrics.org_id AND a.id = app_metrics.app_id));
GRANT INSERT ON app_metrics TO pp_ingest_api;
GRANT SELECT, DELETE ON app_metrics TO pp_worker;
GRANT SELECT ON app_metrics TO pp_customer_api;

ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'unknown', 'dropped'));

-- +goose Down
DELETE FROM monitor_ingest_daily WHERE kind = 'metric';
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check CHECK (kind IN ('log', 'error', 'session', 'span', 'unknown', 'dropped'));
DROP TABLE app_metrics;
