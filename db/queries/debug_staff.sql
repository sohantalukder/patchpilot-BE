-- Debug logs for staff (ADR-0022 §7): security and operations only, audited.

-- name: StaffSearchRequests :many
SELECT id, occurred_at, service, request_id, method, path, status, duration_ms, actor_type, org_id
FROM ops.request_logs
WHERE (sqlc.narg(request_id)::text IS NULL OR request_id = sqlc.narg(request_id))
  AND (sqlc.narg(service)::text IS NULL OR service = sqlc.narg(service))
  AND (sqlc.narg(min_status)::int IS NULL OR status >= sqlc.narg(min_status))
  AND (sqlc.narg(max_status)::int IS NULL OR status <= sqlc.narg(max_status))
  AND (sqlc.narg(path_contains)::text IS NULL OR strpos(path, sqlc.narg(path_contains)) > 0)
  AND (sqlc.narg(org_id)::uuid IS NULL OR org_id = sqlc.narg(org_id))
  AND occurred_at >= sqlc.arg(since) AND occurred_at < sqlc.arg(until)
  AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id))
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffGetRequest :one
SELECT id, occurred_at, service, request_id, method, path, query, status, duration_ms, actor_type, actor_id, org_id, user_agent,
       request_headers::text AS request_headers, request_body, response_body, request_bytes, response_bytes, truncated
FROM ops.request_logs WHERE id = $1;

-- name: StaffLogsForRequest :many
SELECT occurred_at, service, level, message, attrs::text AS attrs
FROM ops.app_logs WHERE request_id = $1 ORDER BY occurred_at, id LIMIT 500;

-- name: StaffCrashesForRequest :many
SELECT id, occurred_at, source, service, message, stack, fingerprint
FROM ops.crashes WHERE request_id = $1 ORDER BY occurred_at LIMIT 50;

-- name: StaffCrashGroups :many
-- One page of groups, most recently seen first by (last_seen, fingerprint)
-- below an optional cursor. search matches the latest message, service,
-- source or the fingerprint.
SELECT * FROM (
    SELECT fingerprint, count(*)::bigint AS occurrences, min(occurred_at)::timestamptz AS first_seen, max(occurred_at)::timestamptz AS last_seen,
           (array_agg(source ORDER BY occurred_at DESC))[1]::text AS source,
           (array_agg(service ORDER BY occurred_at DESC))[1]::text AS service,
           (array_agg(message ORDER BY occurred_at DESC))[1]::text AS message
    FROM ops.crashes
    WHERE occurred_at >= sqlc.arg(since)
    GROUP BY fingerprint
) g
WHERE (sqlc.narg(before_time)::timestamptz IS NULL
       OR (g.last_seen, g.fingerprint) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_key)::text))
  AND (sqlc.arg(search)::text = '' OR g.message ILIKE sqlc.arg(search)::text OR g.service ILIKE sqlc.arg(search)::text
       OR g.source ILIKE sqlc.arg(search)::text OR g.fingerprint ILIKE sqlc.arg(search)::text)
ORDER BY g.last_seen DESC, g.fingerprint DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffCrashesInGroup :many
-- One page of a group's crashes, newest first below an optional crash ID.
-- search matches the message, URL, release or request ID.
SELECT id, occurred_at, source, service, message, stack, request_id, url, user_agent, release
FROM ops.crashes
WHERE fingerprint = sqlc.arg(fingerprint)
  AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id)::bigint)
  AND (sqlc.arg(search)::text = '' OR message ILIKE sqlc.arg(search)::text OR url ILIKE sqlc.arg(search)::text
       OR release ILIKE sqlc.arg(search)::text OR request_id ILIKE sqlc.arg(search)::text)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);