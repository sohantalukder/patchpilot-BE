-- P9.4: staff see failed worker jobs and retry allowlisted ones. admin-api
-- reads a few columns of river.river_job (never args or metadata) and
-- retries only through staff_retry_job, which mirrors River's JobRetry.

-- +goose Up
GRANT USAGE ON SCHEMA river TO pp_admin_api;
GRANT SELECT (id, kind, state, attempt, max_attempts, errors, created_at, finalized_at, scheduled_at) ON river.river_job TO pp_admin_api;

-- +goose StatementBegin
-- Every kind here is idempotent: rollups recompute, billing events apply
-- newest-first and once, artifact checks re-verify, expiry re-checks.
CREATE FUNCTION staff_retry_job(p_id bigint) RETURNS boolean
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
REVOKE ALL ON FUNCTION staff_retry_job(bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION staff_retry_job(bigint) TO pp_admin_api;

-- +goose Down
DROP FUNCTION staff_retry_job(bigint);
REVOKE SELECT ON river.river_job FROM pp_admin_api;
REVOKE USAGE ON SCHEMA river FROM pp_admin_api;
