-- More context, S6 (ADR-0051): an app's scrubbing rules, applied by ingest,
-- and ingest reading whether the app records country.

-- +goose Up
ALTER TABLE app_monitoring_settings ADD COLUMN scrub_rules text NOT NULL DEFAULT '' CHECK (octet_length(scrub_rules) <= 4096);
GRANT UPDATE (scrub_rules) ON app_monitoring_settings TO pp_customer_api;
GRANT SELECT (scrub_rules) ON app_monitoring_settings TO pp_ingest_api;
GRANT SELECT (record_country) ON apps TO pp_ingest_api;

-- +goose Down
REVOKE SELECT (record_country) ON apps FROM pp_ingest_api;
REVOKE SELECT (scrub_rules) ON app_monitoring_settings FROM pp_ingest_api;
ALTER TABLE app_monitoring_settings DROP COLUMN scrub_rules;
