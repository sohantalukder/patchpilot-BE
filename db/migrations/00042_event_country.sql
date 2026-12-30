-- Insights completion, country (founder decision 2026-12-30, ADR-0017 and
-- ADR-0007 amendments): delivery-api looks each event batch's client address
-- up in a local DB-IP Country Lite file and stores only the ISO country code
-- with the events. The address is never stored. Each app records country
-- unless an owner or admin turns it off (on by default, founder's choice);
-- when off, ingest stores NULL. The daily dimensions rollup gains 'country'.

-- +goose Up
ALTER TABLE apps ADD COLUMN record_country boolean NOT NULL DEFAULT true;
GRANT UPDATE (record_country) ON apps TO pp_customer_api;
GRANT SELECT (org_id, id, record_country) ON apps TO pp_delivery_api;

ALTER TABLE device_events ADD COLUMN country text CHECK (country ~ '^[A-Z]{2}$');

ALTER TABLE telemetry_daily_dimensions DROP CONSTRAINT telemetry_daily_dimensions_dimension_check;
ALTER TABLE telemetry_daily_dimensions ADD CONSTRAINT telemetry_daily_dimensions_dimension_check
    CHECK (dimension IN ('os', 'sdk', 'channel', 'country'));

-- +goose Down
DELETE FROM telemetry_daily_dimensions WHERE dimension = 'country';
ALTER TABLE telemetry_daily_dimensions DROP CONSTRAINT telemetry_daily_dimensions_dimension_check;
ALTER TABLE telemetry_daily_dimensions ADD CONSTRAINT telemetry_daily_dimensions_dimension_check
    CHECK (dimension IN ('os', 'sdk', 'channel'));
ALTER TABLE device_events DROP COLUMN country;
REVOKE SELECT (org_id, id, record_country) ON apps FROM pp_delivery_api;
REVOKE UPDATE (record_country) ON apps FROM pp_customer_api;
ALTER TABLE apps DROP COLUMN record_country;
