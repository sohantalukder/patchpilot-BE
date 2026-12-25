-- P9.5: operations may also retry ticket attachment checks (ADR-0025). The
-- check is idempotent: it does nothing unless the attachment is still
-- pending, stores the same bytes under the same key with a conditional
-- write, and marks the attachment only while it is pending.

-- +goose Up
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
          AND kind IN ('telemetry_rollup', 'telemetry_retention', 'billing_sweep', 'billing_reconcile', 'billing_event',
                       'artifact_verify', 'artifact_expire', 'ticket_attachment_check')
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
