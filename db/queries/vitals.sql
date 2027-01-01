-- customer-api: mobile vitals (ADR-0050) from span rows since since, for one
-- release (version "" for all) and platform ("" for both).

-- name: VitalsStarts :many
SELECT op, coalesce(app_version, '')::text AS app_version, (GROUPING(app_version) = 1)::boolean AS total, count(*)::bigint AS n,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p50,
       percentile_cont(0.75) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p75,
       percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p95
FROM app_spans s
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.occurred_at >= sqlc.arg(since)::timestamptz
  AND s.op IN ('app.start.cold', 'app.start.warm')
  AND (sqlc.arg(version)::text = '' OR s.app_version = sqlc.arg(version)::text)
  AND (sqlc.arg(platform)::text = '' OR s.platform = sqlc.arg(platform)::text)
GROUP BY GROUPING SETS ((op), (op, app_version))
ORDER BY op, total DESC, n DESC
LIMIT 60;

-- name: VitalsScreens :many
SELECT description, count(*)::bigint AS loads,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p50,
       percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p95,
       coalesce(sum((data->>'frames.total')::bigint), 0)::bigint AS frames,
       coalesce(sum((data->>'frames.slow')::bigint), 0)::bigint AS slow,
       coalesce(sum((data->>'frames.frozen')::bigint), 0)::bigint AS frozen
FROM app_spans s
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.occurred_at >= sqlc.arg(since)::timestamptz AND s.op = 'ui.load'
  AND (sqlc.arg(version)::text = '' OR s.app_version = sqlc.arg(version)::text)
  AND (sqlc.arg(platform)::text = '' OR s.platform = sqlc.arg(platform)::text)
GROUP BY description
ORDER BY loads DESC, description
LIMIT 50;

-- name: VitalsHTTP :many
SELECT coalesce(data->>'http.host', '')::text AS host, description, count(*)::bigint AS calls,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p50,
       percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)::float8 AS p95,
       count(*) FILTER (WHERE status <> 'ok')::bigint AS failed
FROM app_spans s
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.occurred_at >= sqlc.arg(since)::timestamptz AND s.op = 'http.client'
  AND (sqlc.arg(version)::text = '' OR s.app_version = sqlc.arg(version)::text)
  AND (sqlc.arg(platform)::text = '' OR s.platform = sqlc.arg(platform)::text)
GROUP BY 1, description
ORDER BY calls DESC, host, description
LIMIT 50;
