-- P14 app monitoring, phase A1 slice 4 (ADR-0036): the console's Setup
-- screen. ingest-api marks when an app's SDK first called config and when a
-- test error arrived; customer-api reads them, turns monitoring on, pauses or
-- off, and reads the daily counts. Staff still have no grant.

-- +goose Up
ALTER TABLE app_monitoring_settings
    ADD COLUMN sdk_seen_at   timestamptz,
    ADD COLUMN test_error_at timestamptz;

GRANT UPDATE (sdk_seen_at, test_error_at) ON app_monitoring_settings TO pp_ingest_api;
GRANT SELECT, INSERT, UPDATE (monitoring, updated_at) ON app_monitoring_settings TO pp_customer_api;
GRANT SELECT ON monitor_ingest_daily TO pp_customer_api;

-- +goose Down
REVOKE SELECT ON monitor_ingest_daily FROM pp_customer_api;
REVOKE SELECT, INSERT, UPDATE ON app_monitoring_settings FROM pp_customer_api;
REVOKE UPDATE (sdk_seen_at, test_error_at) ON app_monitoring_settings FROM pp_ingest_api;
ALTER TABLE app_monitoring_settings DROP COLUMN test_error_at, DROP COLUMN sdk_seen_at;
