-- Sessions from the data SDKs (ADR-0039): apps that use only signed config,
-- flags and resources have no code-update runtime, so their session_start
-- events carry none. Every other event type still needs one. The data SDKs
-- also send the store build's version, and the daily dimensions rollup gains
-- 'app_version'.

-- +goose Up
ALTER TABLE device_events ALTER COLUMN runtime_id DROP NOT NULL;
ALTER TABLE device_events ADD CONSTRAINT device_events_runtime_check CHECK (runtime_id IS NOT NULL OR type = 'session_start');
ALTER TABLE device_events ADD COLUMN app_version text CHECK (app_version ~ '^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$');

GRANT SELECT (org_id, app_id, platform) ON app_platforms TO pp_delivery_api;

ALTER TABLE telemetry_daily_dimensions DROP CONSTRAINT telemetry_daily_dimensions_dimension_check;
ALTER TABLE telemetry_daily_dimensions ADD CONSTRAINT telemetry_daily_dimensions_dimension_check
    CHECK (dimension IN ('os', 'sdk', 'channel', 'country', 'app_version'));

-- +goose Down
DELETE FROM telemetry_daily_dimensions WHERE dimension = 'app_version';
ALTER TABLE telemetry_daily_dimensions DROP CONSTRAINT telemetry_daily_dimensions_dimension_check;
ALTER TABLE telemetry_daily_dimensions ADD CONSTRAINT telemetry_daily_dimensions_dimension_check
    CHECK (dimension IN ('os', 'sdk', 'channel', 'country'));
REVOKE SELECT (org_id, app_id, platform) ON app_platforms FROM pp_delivery_api;
DELETE FROM device_events WHERE runtime_id IS NULL;
ALTER TABLE device_events DROP COLUMN app_version;
ALTER TABLE device_events DROP CONSTRAINT device_events_runtime_check;
ALTER TABLE device_events ALTER COLUMN runtime_id SET NOT NULL;
