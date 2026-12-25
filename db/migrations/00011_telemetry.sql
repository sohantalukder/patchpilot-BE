-- P7: device events, daily rollups, guardrails and retention (ADR-0017).
-- Events are untrusted input from devices. Ingest marks the (app, day) dirty
-- in the same transaction; the worker recomputes a dirty day from raw events,
-- so late and retried events never double count.

-- +goose Up
CREATE TABLE device_events (
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    event_id        uuid NOT NULL,
    installation_id text NOT NULL CHECK (installation_id ~ '^[A-Za-z0-9_-]{8,128}$'),
    platform        text NOT NULL CHECK (platform IN ('android', 'ios')),
    runtime_id      uuid NOT NULL,
    channel         text NOT NULL CHECK (channel ~ '^[a-z0-9][a-z0-9-]{0,38}$'),
    type            text NOT NULL CHECK (type IN ('session_start', 'update_downloaded', 'update_download_failed',
                                                  'update_started', 'update_healthy', 'update_rolled_back')),
    update_id       uuid,
    error           text CHECK (error ~ '^[a-z0-9_]{1,32}$'),
    occurred_at     timestamptz NOT NULL,
    received_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, event_id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id) REFERENCES runtimes (org_id, app_id, platform, id),
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id),
    CHECK (type = 'session_start' OR update_id IS NOT NULL),
    CHECK (error IS NULL OR type IN ('update_download_failed', 'update_rolled_back'))
);
CREATE INDEX device_events_app_time ON device_events (org_id, app_id, occurred_at);
CREATE INDEX device_events_installation ON device_events (org_id, app_id, installation_id);
CREATE INDEX device_events_received ON device_events (received_at);

CREATE TABLE telemetry_dirty_days (
    org_id    uuid NOT NULL,
    app_id    uuid NOT NULL,
    day       date NOT NULL,
    marked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, day),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX telemetry_dirty_days_marked ON telemetry_dirty_days (marked_at);

-- Each installation once a day, under the update its last session that day
-- ran (NULL: the embedded bundle). The rows of a day add up to its active installations.
CREATE TABLE telemetry_daily_installs (
    org_id    uuid NOT NULL,
    app_id    uuid NOT NULL,
    day       date NOT NULL,
    platform  text NOT NULL,
    update_id uuid,
    installs  integer NOT NULL CHECK (installs > 0),
    UNIQUE NULLS NOT DISTINCT (org_id, app_id, day, platform, update_id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- Distinct installations per stage, per update and day.
CREATE TABLE telemetry_daily_funnel (
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    update_id       uuid NOT NULL,
    day             date NOT NULL,
    platform        text NOT NULL,
    downloaded      integer NOT NULL CHECK (downloaded >= 0),
    download_failed integer NOT NULL CHECK (download_failed >= 0),
    started         integer NOT NULL CHECK (started >= 0),
    healthy         integer NOT NULL CHECK (healthy >= 0),
    rolled_back     integer NOT NULL CHECK (rolled_back >= 0),
    PRIMARY KEY (org_id, app_id, update_id, day, platform),
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id)
);

CREATE TABLE telemetry_app_status (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    computed_at timestamptz NOT NULL,
    PRIMARY KEY (org_id, app_id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- Platform totals for staff: no tenant identifiers by construction.
CREATE TABLE telemetry_platform_daily (
    day             date PRIMARY KEY,
    active_installs bigint NOT NULL CHECK (active_installs >= 0),
    apps            integer NOT NULL CHECK (apps >= 0),
    orgs            integer NOT NULL CHECK (orgs >= 0),
    computed_at     timestamptz NOT NULL
);

-- Guardrail: pause when the rollback rate goes above the maximum, once enough installations started the update.
ALTER TABLE deployments
    ADD COLUMN guardrail_max_rollback_bp integer CHECK (guardrail_max_rollback_bp BETWEEN 1 AND 10000),
    ADD COLUMN guardrail_min_starts      integer NOT NULL DEFAULT 500 CHECK (guardrail_min_starts BETWEEN 100 AND 1000000);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['device_events', 'telemetry_dirty_days', 'telemetry_daily_installs', 'telemetry_daily_funnel', 'telemetry_app_status'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
                       ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
    END LOOP;
END;
$$;
-- +goose StatementEnd
ALTER TABLE telemetry_platform_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE telemetry_platform_daily FORCE ROW LEVEL SECURITY;

-- Worker-only reaches across tenants, each as narrow as its job.
CREATE POLICY telemetry_dirty_days_worker ON telemetry_dirty_days TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY device_events_retention_read ON device_events FOR SELECT TO pp_worker
    USING (received_at < now() - interval '90 days');
CREATE POLICY device_events_retention_delete ON device_events FOR DELETE TO pp_worker
    USING (received_at < now() - interval '90 days');
CREATE POLICY telemetry_daily_installs_worker_read ON telemetry_daily_installs FOR SELECT TO pp_worker USING (true);
CREATE POLICY telemetry_platform_daily_worker ON telemetry_platform_daily TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY telemetry_platform_daily_staff ON telemetry_platform_daily FOR SELECT TO pp_admin_api USING (true);

GRANT SELECT (org_id, app_id, platform, id) ON runtimes TO pp_delivery_api;
GRANT INSERT ON device_events, telemetry_dirty_days TO pp_delivery_api;
GRANT SELECT (occurred_at) ON device_events TO pp_delivery_api;

GRANT SELECT, DELETE ON device_events TO pp_worker;
GRANT SELECT, DELETE, UPDATE (marked_at) ON telemetry_dirty_days TO pp_worker;
GRANT SELECT, INSERT, DELETE ON telemetry_daily_installs, telemetry_daily_funnel TO pp_worker;
GRANT SELECT, INSERT, UPDATE (computed_at) ON telemetry_app_status TO pp_worker;
GRANT SELECT, INSERT, UPDATE (active_installs, apps, orgs, computed_at) ON telemetry_platform_daily TO pp_worker;
GRANT SELECT (id, org_id, app_id, update_id, state, guardrail_max_rollback_bp, guardrail_min_starts) ON deployments TO pp_worker;
GRANT UPDATE (state) ON deployments TO pp_worker;
GRANT SELECT (org_id, deployment_id, status, published_at) ON deployment_steps TO pp_worker;

GRANT SELECT ON telemetry_daily_installs, telemetry_daily_funnel, telemetry_app_status TO pp_customer_api;
GRANT SELECT (org_id, app_id, installation_id, occurred_at), DELETE ON device_events TO pp_customer_api;
GRANT INSERT ON telemetry_dirty_days TO pp_customer_api;
GRANT UPDATE (guardrail_max_rollback_bp, guardrail_min_starts) ON deployments TO pp_customer_api;

GRANT SELECT ON telemetry_platform_daily TO pp_admin_api;

-- +goose Down
REVOKE SELECT ON telemetry_platform_daily FROM pp_admin_api;
REVOKE UPDATE (guardrail_max_rollback_bp, guardrail_min_starts) ON deployments FROM pp_customer_api;
REVOKE SELECT (id, org_id, app_id, update_id, state, guardrail_max_rollback_bp, guardrail_min_starts) ON deployments FROM pp_worker;
REVOKE UPDATE (state) ON deployments FROM pp_worker;
REVOKE SELECT (org_id, deployment_id, status, published_at) ON deployment_steps FROM pp_worker;
REVOKE SELECT (org_id, app_id, platform, id) ON runtimes FROM pp_delivery_api;
DROP TABLE telemetry_platform_daily;
DROP TABLE telemetry_app_status;
DROP TABLE telemetry_daily_funnel;
DROP TABLE telemetry_daily_installs;
DROP TABLE telemetry_dirty_days;
DROP TABLE device_events;
ALTER TABLE deployments DROP COLUMN guardrail_max_rollback_bp, DROP COLUMN guardrail_min_starts;
