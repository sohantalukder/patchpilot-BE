-- P9.10: debug logs and crash logs (ADR-0022). Runtime roles insert;
-- admin-api also reads for staff. Not tenant data, so no RLS.

-- +goose Up
CREATE SCHEMA ops;

CREATE TABLE ops.request_logs (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at      timestamptz NOT NULL,
    service          text NOT NULL CHECK (char_length(service) BETWEEN 1 AND 40),
    request_id       text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 64),
    method           text NOT NULL CHECK (char_length(method) BETWEEN 1 AND 10),
    path             text NOT NULL CHECK (char_length(path) <= 2048),
    query            text NOT NULL DEFAULT '' CHECK (char_length(query) <= 4096),
    status           integer NOT NULL,
    duration_ms      integer NOT NULL,
    actor_type       text NOT NULL DEFAULT '',
    actor_id         uuid,
    org_id           uuid,
    user_agent       text NOT NULL DEFAULT '' CHECK (char_length(user_agent) <= 512),
    request_headers  jsonb NOT NULL DEFAULT '{}',
    request_body     text NOT NULL DEFAULT '',
    response_body    text NOT NULL DEFAULT '',
    request_bytes    bigint NOT NULL DEFAULT 0,
    response_bytes   bigint NOT NULL DEFAULT 0,
    truncated        boolean NOT NULL DEFAULT false
);
CREATE INDEX request_logs_time ON ops.request_logs (occurred_at DESC);
CREATE INDEX request_logs_request ON ops.request_logs (request_id);
CREATE INDEX request_logs_service_status ON ops.request_logs (service, status, occurred_at DESC);
CREATE INDEX request_logs_org ON ops.request_logs (org_id, occurred_at DESC) WHERE org_id IS NOT NULL;

CREATE TABLE ops.app_logs (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at  timestamptz NOT NULL,
    service      text NOT NULL CHECK (char_length(service) BETWEEN 1 AND 40),
    level        text NOT NULL CHECK (level IN ('DEBUG', 'INFO', 'WARN', 'ERROR')),
    message      text NOT NULL CHECK (char_length(message) <= 4096),
    attrs        jsonb NOT NULL DEFAULT '{}',
    request_id   text NOT NULL DEFAULT ''
);
CREATE INDEX app_logs_time ON ops.app_logs (occurred_at DESC);
CREATE INDEX app_logs_request ON ops.app_logs (request_id) WHERE request_id <> '';
CREATE INDEX app_logs_level ON ops.app_logs (level, occurred_at DESC);

CREATE TABLE ops.crashes (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at  timestamptz NOT NULL,
    source       text NOT NULL CHECK (source IN ('server', 'worker', 'browser', 'next-server')),
    service      text NOT NULL CHECK (char_length(service) BETWEEN 1 AND 40),
    message      text NOT NULL CHECK (char_length(message) <= 4096),
    stack        text NOT NULL DEFAULT '' CHECK (char_length(stack) <= 32768),
    fingerprint  text NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{16}$'),
    request_id   text NOT NULL DEFAULT '',
    url          text NOT NULL DEFAULT '' CHECK (char_length(url) <= 2048),
    user_agent   text NOT NULL DEFAULT '' CHECK (char_length(user_agent) <= 512),
    release      text NOT NULL DEFAULT '' CHECK (char_length(release) <= 64)
);
CREATE INDEX crashes_time ON ops.crashes (occurred_at DESC);
CREATE INDEX crashes_fingerprint ON ops.crashes (fingerprint, occurred_at DESC);
CREATE INDEX crashes_request ON ops.crashes (request_id) WHERE request_id <> '';

GRANT USAGE ON SCHEMA ops TO pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker;
GRANT INSERT ON ops.request_logs, ops.app_logs, ops.crashes TO pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker;
GRANT SELECT ON ops.request_logs, ops.app_logs, ops.crashes TO pp_admin_api;
-- Retention runs in the worker.
GRANT SELECT (id, occurred_at), DELETE ON ops.request_logs, ops.app_logs, ops.crashes TO pp_worker;

-- ops_retention joins the kinds staff may retry (P9.4).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION staff_retry_job(p_id bigint) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER SET search_path = river, pg_temp AS $$
    WITH updated AS (
        UPDATE river.river_job
        SET state = 'available',
            max_attempts = CASE WHEN attempt = max_attempts THEN max_attempts + 1 ELSE max_attempts END,
            finalized_at = NULL,
            metadata = metadata - 'cancel_attempted_at',
            scheduled_at = now()
        WHERE id = p_id
          AND state IN ('discarded', 'cancelled', 'retryable')
          AND kind IN ('telemetry_rollup', 'telemetry_retention', 'billing_sweep', 'billing_reconcile', 'billing_event', 'artifact_verify', 'artifact_expire', 'ops_retention')
        RETURNING 1)
    SELECT EXISTS (SELECT 1 FROM updated)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION staff_retry_job(p_id bigint) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER SET search_path = river, pg_temp AS $$
    WITH updated AS (
        UPDATE river.river_job
        SET state = 'available',
            max_attempts = CASE WHEN attempt = max_attempts THEN max_attempts + 1 ELSE max_attempts END,
            finalized_at = NULL,
            metadata = metadata - 'cancel_attempted_at',
            scheduled_at = now()
        WHERE id = p_id
          AND state IN ('discarded', 'cancelled', 'retryable')
          AND kind IN ('telemetry_rollup', 'telemetry_retention', 'billing_sweep', 'billing_reconcile', 'billing_event', 'artifact_verify', 'artifact_expire')
        RETURNING 1)
    SELECT EXISTS (SELECT 1 FROM updated)
$$;
-- +goose StatementEnd
DROP SCHEMA ops CASCADE;
