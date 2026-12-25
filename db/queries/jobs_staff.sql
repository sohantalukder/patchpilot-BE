-- Failed worker jobs for staff (P9.4). Never args or metadata.

-- name: StaffListFailedJobs :many
SELECT id, kind, state::text AS state, attempt, max_attempts,
       coalesce(errors[array_upper(errors, 1)] ->> 'error', '')::text AS last_error,
       created_at, finalized_at
FROM river.river_job
WHERE state IN ('discarded', 'retryable', 'cancelled')
ORDER BY id DESC
LIMIT 100;

-- name: StaffRetryJob :one
SELECT staff_retry_job(sqlc.arg(id)::bigint) AS retried;
