-- P14 app monitoring, phase A4 (ADR-0036 §20, §21): the masked screenshot of
-- an error. ingest-api opens a slot when it accepts an error record that
-- names a screenshot, and fills it once with the uploaded JPEG. The worker
-- draws the image again, stores it in the monitoring bucket and drops the raw
-- bytes; it deletes the slot of an error it didn't keep, rows past 14 days,
-- and rows a member purged. Never backed up (dump-db.sh, counts.sql).

-- +goose Up
CREATE TABLE app_attachments (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    id                uuid NOT NULL,
    error_id          uuid NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    kind              text NOT NULL DEFAULT 'screenshot' CHECK (kind = 'screenshot'),
    width             integer NOT NULL CHECK (width BETWEEN 1 AND 1280),
    height            integer NOT NULL CHECK (height BETWEEN 1 AND 1280),
    state             text NOT NULL DEFAULT 'expected' CHECK (state IN ('expected', 'uploaded', 'ready', 'rejected', 'purging')),
    raw               bytea CHECK (octet_length(raw) BETWEEN 1 AND 1048576),
    size_bytes        integer NOT NULL DEFAULT 0 CHECK (size_bytes BETWEEN 0 AND 1048576),
    reject_reason     text CHECK (char_length(reject_reason) <= 200),
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz NOT NULL,
    ready_at          timestamptz,
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    CHECK ((state = 'uploaded') = (raw IS NOT NULL))
);
CREATE INDEX app_attachments_error ON app_attachments (org_id, app_id, error_id);
CREATE INDEX app_attachments_created ON app_attachments (org_id, app_id, created_at);
CREATE INDEX app_attachments_installation ON app_attachments (org_id, app_id, installation_hash);
CREATE INDEX app_attachments_work ON app_attachments (state) WHERE state IN ('uploaded', 'purging');

ALTER TABLE app_attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY app_attachments_tenant ON app_attachments USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_attachments_purge ON app_attachments FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_attachments_app_live ON app_attachments AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_attachments.org_id AND a.id = app_attachments.app_id));
-- The worker finds which organizations have work across tenants, then works inside each tenant.
CREATE POLICY app_attachments_worker_find ON app_attachments FOR SELECT TO pp_worker USING (true);

GRANT SELECT (org_id, app_id, id, installation_hash, state, size_bytes, created_at, expires_at), INSERT,
    UPDATE (state, raw, size_bytes) ON app_attachments TO pp_ingest_api;
GRANT SELECT, DELETE, UPDATE (state, raw, size_bytes, reject_reason, ready_at) ON app_attachments TO pp_worker;
-- Never reads raw (it reads stored screenshots from the bucket); a purge clears it.
GRANT SELECT (org_id, app_id, id, error_id, kind, width, height, state, size_bytes, reject_reason, created_at, ready_at),
    UPDATE (state, raw) ON app_attachments TO pp_customer_api;
GRANT UPDATE (capture_screenshot) ON app_monitoring_settings TO pp_customer_api;

-- +goose Down
REVOKE UPDATE (capture_screenshot) ON app_monitoring_settings FROM pp_customer_api;
UPDATE app_monitoring_settings SET capture_screenshot = false;
DROP TABLE app_attachments;
