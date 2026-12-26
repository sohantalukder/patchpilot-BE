-- Failed worker jobs for staff (P9.4). Never args or metadata.

-- name: StaffListFailedJobs :many
-- One page, newest first below an optional job ID. search matches the kind or the last error.
SELECT * FROM (
    SELECT id, kind, state::text AS state, attempt, max_attempts,
           coalesce(errors[array_upper(errors, 1)] ->> 'error', '')::text AS last_error,
           created_at, finalized_at
    FROM river.river_job
    WHERE state IN ('discarded', 'retryable', 'cancelled')
      AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id)::bigint)
) x
WHERE sqlc.arg(search)::text = '' OR x.kind ILIKE sqlc.arg(search)::text OR x.last_error ILIKE sqlc.arg(search)::text
ORDER BY x.id DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffRetryJob :one
SELECT staff_retry_job(sqlc.arg(id)::bigint) AS retried;
