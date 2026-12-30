-- Insights completion slice B (founder request 2026-12-30, ADR-0017 amendment):
-- daily totals for what device events already carry, so the console can chart
-- them past the 90-day raw window. No new data is collected.
--
-- telemetry_daily_dimensions counts each installation once a day per
-- dimension, under its last session's value that day: OS version, SDK
-- version or channel. '' means the event did not say (OS and SDK are
-- optional and older SDKs send neither).
--
-- telemetry_daily_errors counts the installations that reported a failed
-- download or a rollback, per error code (a fixed enum in the delivery
-- contract; a rollback without one is 'unhealthy', a failure without one is
-- 'network', as in update_device_status).
--
-- Days still in the raw window are marked dirty so the worker fills them.

-- +goose Up
CREATE TABLE telemetry_daily_dimensions (
    org_id    uuid NOT NULL,
    app_id    uuid NOT NULL,
    day       date NOT NULL,
    platform  text NOT NULL,
    dimension text NOT NULL CHECK (dimension IN ('os', 'sdk', 'channel')),
    value     text NOT NULL CHECK (length(value) <= 40),
    installs  integer NOT NULL CHECK (installs > 0),
    PRIMARY KEY (org_id, app_id, day, platform, dimension, value),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

CREATE TABLE telemetry_daily_errors (
    org_id   uuid NOT NULL,
    app_id   uuid NOT NULL,
    day      date NOT NULL,
    platform text NOT NULL,
    kind     text NOT NULL CHECK (kind IN ('download_failed', 'rolled_back')),
    error    text NOT NULL CHECK (error ~ '^[a-z0-9_]{1,32}$'),
    installs integer NOT NULL CHECK (installs > 0),
    PRIMARY KEY (org_id, app_id, day, platform, kind, error),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

ALTER TABLE telemetry_daily_dimensions ENABLE ROW LEVEL SECURITY;
ALTER TABLE telemetry_daily_dimensions FORCE ROW LEVEL SECURITY;
CREATE POLICY telemetry_daily_dimensions_tenant ON telemetry_daily_dimensions
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON telemetry_daily_dimensions TO pp_worker;
GRANT SELECT ON telemetry_daily_dimensions TO pp_customer_api;

ALTER TABLE telemetry_daily_errors ENABLE ROW LEVEL SECURITY;
ALTER TABLE telemetry_daily_errors FORCE ROW LEVEL SECURITY;
CREATE POLICY telemetry_daily_errors_tenant ON telemetry_daily_errors
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON telemetry_daily_errors TO pp_worker;
GRANT SELECT ON telemetry_daily_errors TO pp_customer_api;

-- Mark the days the raw events still cover. Forced RLS covers the owner too,
-- so one-off policies let this statement reach every tenant.
CREATE POLICY device_events_backfill ON device_events FOR SELECT TO pp_owner USING (true);
CREATE POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days FOR INSERT TO pp_owner WITH CHECK (true);
INSERT INTO telemetry_dirty_days (org_id, app_id, day)
SELECT DISTINCT org_id, app_id, (occurred_at AT TIME ZONE 'UTC')::date FROM device_events
ON CONFLICT DO NOTHING;
DROP POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days;
DROP POLICY device_events_backfill ON device_events;

-- +goose Down
DROP TABLE telemetry_daily_errors;
DROP TABLE telemetry_daily_dimensions;
