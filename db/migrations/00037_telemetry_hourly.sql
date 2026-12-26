-- P12 insights slice 5 (founder approval 2026-12-26, ADR-0017 amendment):
-- app starts per app, UTC day and UTC hour, for the "best time to release"
-- heatmap. Kept 8 weeks; the console shifts hours into the viewer's time zone.

-- +goose Up
CREATE TABLE telemetry_hourly_sessions (
    org_id   uuid NOT NULL,
    app_id   uuid NOT NULL,
    day      date NOT NULL,
    hour     smallint NOT NULL CHECK (hour BETWEEN 0 AND 23),
    sessions integer NOT NULL CHECK (sessions > 0),
    PRIMARY KEY (org_id, app_id, day, hour),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX telemetry_hourly_sessions_day ON telemetry_hourly_sessions (day);
ALTER TABLE telemetry_hourly_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE telemetry_hourly_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY telemetry_hourly_sessions_tenant ON telemetry_hourly_sessions
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
-- Retention deletes old hours in every tenant.
CREATE POLICY telemetry_hourly_sessions_retention ON telemetry_hourly_sessions FOR DELETE TO pp_worker
    USING (day < (now() AT TIME ZONE 'UTC')::date - 56);
CREATE POLICY telemetry_hourly_sessions_retention_read ON telemetry_hourly_sessions FOR SELECT TO pp_worker
    USING (day < (now() AT TIME ZONE 'UTC')::date - 56);
GRANT SELECT, INSERT, DELETE ON telemetry_hourly_sessions TO pp_worker;
GRANT SELECT ON telemetry_hourly_sessions TO pp_customer_api;

-- Mark the days the raw events still cover, so the worker fills recent hours.
CREATE POLICY device_events_backfill ON device_events FOR SELECT TO pp_owner USING (true);
CREATE POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days FOR INSERT TO pp_owner WITH CHECK (true);
INSERT INTO telemetry_dirty_days (org_id, app_id, day)
SELECT DISTINCT org_id, app_id, (occurred_at AT TIME ZONE 'UTC')::date FROM device_events
WHERE occurred_at >= now() - interval '56 days'
ON CONFLICT DO NOTHING;
DROP POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days;
DROP POLICY device_events_backfill ON device_events;

-- +goose Down
DROP TABLE telemetry_hourly_sessions;
