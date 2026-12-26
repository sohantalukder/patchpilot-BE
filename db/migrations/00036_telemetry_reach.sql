-- P12 insights slice 4 (founder approval 2026-12-26, ADR-0017 amendment):
-- weekly and monthly active installations and new installations per day.
--
-- telemetry_installations keeps, per app, a SHA-256 of each installation ID
-- with the first UTC day it reported (founder decision: a one-way hash, kept
-- while the app exists, deleted with the installation's data). Installations
-- already in the raw events when this ran get first_day -infinity: they were
-- seen before counting began, so they never count as new.
--
-- telemetry_daily_reach holds, per app and day, the distinct installations
-- that started the app in the 7 and 28 days ending that day, and how many
-- installations reported for the first time that day.

-- +goose Up
CREATE TABLE telemetry_installations (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 32),
    first_day         date NOT NULL,
    PRIMARY KEY (org_id, app_id, installation_hash),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX telemetry_installations_first_day ON telemetry_installations (org_id, app_id, first_day);

CREATE TABLE telemetry_daily_reach (
    org_id       uuid NOT NULL,
    app_id       uuid NOT NULL,
    day          date NOT NULL,
    active_7d    integer NOT NULL CHECK (active_7d >= 0),
    active_28d   integer NOT NULL CHECK (active_28d >= active_7d),
    new_installs integer NOT NULL CHECK (new_installs >= 0),
    PRIMARY KEY (org_id, app_id, day),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['telemetry_installations', 'telemetry_daily_reach'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
    END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE (first_day) ON telemetry_installations TO pp_worker;
GRANT SELECT, INSERT, UPDATE (active_7d, active_28d, new_installs) ON telemetry_daily_reach TO pp_worker;
GRANT SELECT (org_id, app_id, installation_hash), DELETE ON telemetry_installations TO pp_customer_api;
GRANT SELECT ON telemetry_daily_reach TO pp_customer_api;

-- Seed the installations already reporting and mark their days for the
-- worker. Forced RLS covers the owner too, so one-off policies let this
-- statement reach every tenant.
CREATE POLICY device_events_backfill ON device_events FOR SELECT TO pp_owner USING (true);
CREATE POLICY telemetry_installations_backfill ON telemetry_installations FOR INSERT TO pp_owner WITH CHECK (true);
CREATE POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days FOR INSERT TO pp_owner WITH CHECK (true);
INSERT INTO telemetry_installations (org_id, app_id, installation_hash, first_day)
SELECT DISTINCT org_id, app_id, sha256(convert_to(installation_id, 'UTF8')), '-infinity'::date FROM device_events
ON CONFLICT DO NOTHING;
INSERT INTO telemetry_dirty_days (org_id, app_id, day)
SELECT DISTINCT org_id, app_id, (occurred_at AT TIME ZONE 'UTC')::date FROM device_events
ON CONFLICT DO NOTHING;
DROP POLICY telemetry_dirty_days_backfill ON telemetry_dirty_days;
DROP POLICY telemetry_installations_backfill ON telemetry_installations;
DROP POLICY device_events_backfill ON device_events;

-- +goose Down
DROP TABLE telemetry_daily_reach;
DROP TABLE telemetry_installations;
