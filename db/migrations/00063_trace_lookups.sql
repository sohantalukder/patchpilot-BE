-- Traces, U5 slice 3 (ADR-0045): find a trace's kept errors and log lines
-- without reading the app's whole history. Only rows with a trace are indexed.

-- +goose Up
CREATE INDEX app_error_events_trace ON app_error_events (org_id, app_id, trace_id) WHERE trace_id IS NOT NULL;
CREATE INDEX app_log_records_trace ON app_log_records (org_id, app_id, trace_id) WHERE trace_id IS NOT NULL;

-- +goose Down
DROP INDEX app_log_records_trace;
DROP INDEX app_error_events_trace;
