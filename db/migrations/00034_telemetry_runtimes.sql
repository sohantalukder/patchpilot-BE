-- P12 insights slice 1 (founder approval 2026-12-26, ADR-0017 amendment):
-- installations per runtime per day, so the console shows which app and
-- React Native versions are in use. Like telemetry_daily_installs, each
-- installation counts once a day, under the runtime of its last session that
-- day. Days still in the 90-day raw window are marked dirty so the worker
-- fills them; older days stay without a runtime breakdown.

-- +goose Up
CREATE TABLE telemetry_daily_runtimes (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    day        date NOT NULL,
    platform   text NOT NULL,
    runtime_id uuid NOT NULL,
    installs   integer NOT NULL CHECK (installs > 0),
    PRIMARY KEY (org_id, app_id, day, runtime_id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id) REFERENCES runtimes (org_id, app_id, platform, id)
);
ALTER TABLE telemetry_daily_runtimes ENABLE ROW LEVEL SECURITY;
ALTER TABLE telemetry_daily_runtimes FORCE ROW LEVEL SECURITY;
CREATE POLICY telemetry_daily_runtimes_tenant ON telemetry_daily_runtimes
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON telemetry_daily_runtimes TO pp_worker;
GRANT SELECT ON telemetry_daily_runtimes TO pp_customer_api;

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
DROP TABLE telemetry_daily_runtimes;
