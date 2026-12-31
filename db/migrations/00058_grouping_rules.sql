-- Sentry parity S1 slice 7 (docs/plans/sentry-parity.md): grouping rules.
-- An app keeps its rules as text (monitor.ParseRules checks it before it is
-- saved); the worker reads them as it groups each new error.

-- +goose Up
ALTER TABLE app_monitoring_settings ADD COLUMN grouping_rules text NOT NULL DEFAULT '' CHECK (octet_length(grouping_rules) <= 8192);
GRANT UPDATE (grouping_rules) ON app_monitoring_settings TO pp_customer_api;
GRANT SELECT (org_id, app_id, grouping_rules) ON app_monitoring_settings TO pp_worker;

-- +goose Down
REVOKE SELECT (org_id, app_id, grouping_rules) ON app_monitoring_settings FROM pp_worker;
REVOKE UPDATE (grouping_rules) ON app_monitoring_settings FROM pp_customer_api;
ALTER TABLE app_monitoring_settings DROP COLUMN grouping_rules;
