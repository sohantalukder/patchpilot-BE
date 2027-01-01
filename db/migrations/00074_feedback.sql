-- In-app user feedback, S11 (ADR-0057): feedback records with what the user
-- chose to give, linked to an error record by its ID, kept 90 days.

-- +goose Up
CREATE TABLE app_feedback (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    id                uuid NOT NULL,
    occurred_at       timestamptz NOT NULL,
    received_at       timestamptz NOT NULL DEFAULT now(),
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    session_id        uuid NOT NULL,
    platform          text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version       text NOT NULL,
    app_build         text NOT NULL,
    channel           text,
    message           text NOT NULL CHECK (char_length(message) BETWEEN 1 AND 4000),
    name              text CHECK (char_length(name) BETWEEN 1 AND 128),
    email             text CHECK (char_length(email) BETWEEN 3 AND 254),
    error_id          uuid,
    status            text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    resolved_at       timestamptz,
    resolved_by       uuid,
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);
CREATE INDEX app_feedback_recent ON app_feedback (org_id, app_id, status, occurred_at DESC);
CREATE INDEX app_feedback_error ON app_feedback (org_id, app_id, error_id) WHERE error_id IS NOT NULL;
CREATE INDEX app_feedback_installation ON app_feedback (org_id, app_id, installation_hash);
ALTER TABLE app_feedback ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_feedback FORCE ROW LEVEL SECURITY;
CREATE POLICY app_feedback_tenant ON app_feedback USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_feedback_purge ON app_feedback FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_feedback_app_live ON app_feedback AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_feedback.org_id AND a.id = app_feedback.app_id));
-- The worker finds which organizations have old feedback, then deletes inside each tenant.
CREATE POLICY app_feedback_worker_find ON app_feedback FOR SELECT TO pp_worker USING (true);
GRANT INSERT ON app_feedback TO pp_ingest_api;
GRANT SELECT, DELETE ON app_feedback TO pp_worker;
GRANT SELECT, UPDATE (status, resolved_at, resolved_by) ON app_feedback TO pp_customer_api;

ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check
    CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'replay', 'feedback', 'unknown', 'dropped'));

-- +goose Down
DELETE FROM monitor_ingest_daily WHERE kind = 'feedback';
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check
    CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'replay', 'unknown', 'dropped'));
DROP TABLE app_feedback;
