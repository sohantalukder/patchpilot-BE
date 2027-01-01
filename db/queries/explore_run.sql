-- Explore (ADR-0046), run by customer-api and by the worker for number
-- monitors (ADR-0048). Each query takes the dataset's rows since since that
-- pass the filter terms (a JSON array of {field, value, negated}; a row is
-- kept when no term fails), gives each its group and its UTC time bucket
-- ("hour" or "day"), and returns the top 50 groups by value over the period
-- (kind "total", no bucket) and the value per bucket for the top 5 (kind
-- "series"). measure and group_by pick CASE branches.

-- name: ExploreTimeout :exec
SELECT set_config('statement_timeout', '5000', true);

-- name: ExploreErrors :many
WITH base AS (
    SELECT e.installation_hash,
           CASE sqlc.arg(group_by)::text
               WHEN '' THEN ''
               WHEN 'release' THEN e.app_version
               WHEN 'build' THEN coalesce(e.session->>'app_build', '')
               WHEN 'channel' THEN coalesce(e.channel, '')
               WHEN 'device' THEN coalesce(e.device->>'model', '')
               WHEN 'os' THEN coalesce(e.os_version, '')
               WHEN 'platform' THEN e.platform
               WHEN 'type' THEN coalesce(e.record->'exceptions'->0->>'type', '')
               WHEN 'level' THEN coalesce(e.record->>'level', CASE WHEN (e.record->>'handled')::boolean THEN 'error' ELSE 'fatal' END)
               WHEN 'country' THEN coalesce(e.record->>'country', '')
               WHEN 'issue' THEN i.number::text
               ELSE coalesce(CASE WHEN jsonb_typeof(e.record->'tags') = 'object' THEN e.record->'tags'->>substr(sqlc.arg(group_by)::text, 5) END, '')
           END::text AS grp,
           date_trunc(sqlc.arg(bucket)::text, e.occurred_at AT TIME ZONE 'UTC') AS bucket
    FROM app_error_events e JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
    WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.occurred_at >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'text' THEN e.record->'exceptions'->0->>'type' ILIKE t.value OR e.record->'exceptions'->0->>'message' ILIKE t.value
              WHEN 'app_version' THEN e.app_version = t.value
              WHEN 'app_build' THEN e.session->>'app_build' = t.value
              WHEN 'channel' THEN e.channel = t.value
              WHEN 'device' THEN e.device->>'model' = t.value
              WHEN 'os_version' THEN e.os_version = t.value
              WHEN 'platform' THEN e.platform = t.value
              WHEN 'type' THEN e.record->'exceptions'->0->>'type' = t.value
              WHEN 'level' THEN coalesce(e.record->>'level', CASE WHEN (e.record->>'handled')::boolean THEN 'error' ELSE 'fatal' END) = t.value
              WHEN 'country' THEN e.record->>'country' = t.value
              WHEN 'issue' THEN i.number::text = t.value
              ELSE CASE WHEN jsonb_typeof(e.record->'tags') = 'object' THEN e.record->'tags'->>substr(t.field, 5) = t.value END
          END, false))
), tot AS (
    SELECT grp, CASE sqlc.arg(measure)::text WHEN 'installations' THEN count(DISTINCT installation_hash) ELSE count(*) END::float8 AS value, count(*)::bigint AS n
    FROM base GROUP BY grp ORDER BY value DESC, grp LIMIT 50
), top AS (SELECT grp FROM tot ORDER BY value DESC, grp LIMIT 5)
SELECT 'total'::text AS kind, NULL::timestamp AS bucket, grp, value, n FROM tot
UNION ALL
SELECT 'series', bucket, grp, CASE sqlc.arg(measure)::text WHEN 'installations' THEN count(DISTINCT installation_hash) ELSE count(*) END::float8, count(*)::bigint
FROM base WHERE grp IN (SELECT grp FROM top) GROUP BY bucket, grp
ORDER BY kind DESC, value DESC, bucket, grp;

-- name: ExploreLogs :many
WITH base AS (
    SELECT l.installation_hash,
           CASE sqlc.arg(group_by)::text
               WHEN '' THEN ''
               WHEN 'severity' THEN l.severity
               WHEN 'logger' THEN coalesce(l.logger, '')
               WHEN 'release' THEN l.app_version
               WHEN 'build' THEN l.app_build
               WHEN 'channel' THEN coalesce(l.channel, '')
               WHEN 'device' THEN coalesce(l.device->>'model', '')
               WHEN 'os' THEN coalesce(l.device->>'osVersion', '')
               WHEN 'platform' THEN l.platform
               WHEN 'screen' THEN coalesce(l.screen, '')
               ELSE coalesce(CASE WHEN jsonb_typeof(l.attributes) = 'object' THEN l.attributes->>substr(sqlc.arg(group_by)::text, 6) END, '')
           END::text AS grp,
           date_trunc(sqlc.arg(bucket)::text, l.occurred_at AT TIME ZONE 'UTC') AS bucket
    FROM app_log_records l
    WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND l.occurred_at >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'text' THEN l.body ILIKE t.value
              WHEN 'severity' THEN l.severity = t.value
              WHEN 'logger' THEN l.logger = t.value
              WHEN 'app_version' THEN l.app_version = t.value
              WHEN 'app_build' THEN l.app_build = t.value
              WHEN 'channel' THEN l.channel = t.value
              WHEN 'device' THEN l.device->>'model' = t.value
              WHEN 'os_version' THEN l.device->>'osVersion' = t.value
              WHEN 'platform' THEN l.platform = t.value
              WHEN 'screen' THEN l.screen = t.value
              WHEN 'session' THEN l.session_id::text = t.value
              WHEN 'installation' THEN encode(substring(l.installation_hash FROM 1 FOR 8), 'hex') = t.value
              ELSE CASE WHEN jsonb_typeof(l.attributes) = 'object' THEN l.attributes->>substr(t.field, 6) = t.value END
          END, false))
), tot AS (
    SELECT grp, CASE sqlc.arg(measure)::text WHEN 'installations' THEN count(DISTINCT installation_hash) ELSE count(*) END::float8 AS value, count(*)::bigint AS n
    FROM base GROUP BY grp ORDER BY value DESC, grp LIMIT 50
), top AS (SELECT grp FROM tot ORDER BY value DESC, grp LIMIT 5)
SELECT 'total'::text AS kind, NULL::timestamp AS bucket, grp, value, n FROM tot
UNION ALL
SELECT 'series', bucket, grp, CASE sqlc.arg(measure)::text WHEN 'installations' THEN count(DISTINCT installation_hash) ELSE count(*) END::float8, count(*)::bigint
FROM base WHERE grp IN (SELECT grp FROM top) GROUP BY bucket, grp
ORDER BY kind DESC, value DESC, bucket, grp;

-- name: ExploreSpans :many
WITH base AS (
    SELECT s.installation_hash, s.duration_ms,
           CASE sqlc.arg(group_by)::text
               WHEN '' THEN ''
               WHEN 'op' THEN s.op
               WHEN 'status' THEN s.status
               WHEN 'description' THEN s.description
               WHEN 'release' THEN s.app_version
               WHEN 'build' THEN s.app_build
               WHEN 'channel' THEN coalesce(s.channel, '')
               WHEN 'device' THEN coalesce(s.device->>'model', '')
               WHEN 'os' THEN coalesce(s.device->>'osVersion', '')
               WHEN 'platform' THEN s.platform
               WHEN 'screen' THEN coalesce(s.screen, '')
               WHEN 'http.method' THEN coalesce(s.data->>'http.method', '')
               WHEN 'http.status_code' THEN coalesce(s.data->>'http.status_code', '')
               WHEN 'http.host' THEN coalesce(s.data->>'http.host', '')
           END::text AS grp,
           date_trunc(sqlc.arg(bucket)::text, s.occurred_at AT TIME ZONE 'UTC') AS bucket
    FROM app_spans s
    WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.occurred_at >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'text' THEN s.description ILIKE t.value
              WHEN 'op' THEN s.op = t.value
              WHEN 'status' THEN s.status = t.value
              WHEN 'app_version' THEN s.app_version = t.value
              WHEN 'app_build' THEN s.app_build = t.value
              WHEN 'channel' THEN s.channel = t.value
              WHEN 'device' THEN s.device->>'model' = t.value
              WHEN 'os_version' THEN s.device->>'osVersion' = t.value
              WHEN 'platform' THEN s.platform = t.value
              WHEN 'screen' THEN s.screen = t.value
              WHEN 'http.method' THEN s.data->>'http.method' = t.value
              WHEN 'http.status_code' THEN s.data->>'http.status_code' = t.value
              WHEN 'http.host' THEN s.data->>'http.host' = t.value
          END, false))
), tot AS (
    SELECT grp, CASE sqlc.arg(measure)::text
               WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
               WHEN 'avg' THEN avg(duration_ms)::float8
               WHEN 'p50' THEN percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms)
               WHEN 'p95' THEN percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)
               WHEN 'max' THEN max(duration_ms)::float8
               ELSE count(*)::float8 END AS value, count(*)::bigint AS n
    FROM base GROUP BY grp ORDER BY value DESC, grp LIMIT 50
), top AS (SELECT grp FROM tot ORDER BY value DESC, grp LIMIT 5)
SELECT 'total'::text AS kind, NULL::timestamp AS bucket, grp, value, n FROM tot
UNION ALL
SELECT 'series', bucket, grp, CASE sqlc.arg(measure)::text
           WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
           WHEN 'avg' THEN avg(duration_ms)::float8
           WHEN 'p50' THEN percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms)
           WHEN 'p95' THEN percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)
           WHEN 'max' THEN max(duration_ms)::float8
           ELSE count(*)::float8 END, count(*)::bigint
FROM base WHERE grp IN (SELECT grp FROM top) GROUP BY bucket, grp
ORDER BY kind DESC, value DESC, bucket, grp;

-- name: ExploreSessions :many
WITH base AS (
    SELECT s.installation_hash, s.status,
           CASE sqlc.arg(group_by)::text
               WHEN '' THEN ''
               WHEN 'status' THEN s.status
               WHEN 'release' THEN s.app_version
               WHEN 'build' THEN s.app_build
               WHEN 'channel' THEN coalesce(s.channel, '')
               WHEN 'platform' THEN s.platform
           END::text AS grp,
           date_trunc(sqlc.arg(bucket)::text, s.started_at AT TIME ZONE 'UTC') AS bucket
    FROM app_sessions s
    WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.started_day >= (sqlc.arg(since)::timestamptz AT TIME ZONE 'UTC')::date
      AND s.started_at >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'status' THEN s.status = t.value
              WHEN 'app_version' THEN s.app_version = t.value
              WHEN 'app_build' THEN s.app_build = t.value
              WHEN 'channel' THEN s.channel = t.value
              WHEN 'platform' THEN s.platform = t.value
          END, false))
), tot AS (
    SELECT grp, CASE sqlc.arg(measure)::text
               WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
               WHEN 'crash_free' THEN 100 * avg((status <> 'crashed')::int)::float8
               ELSE count(*)::float8 END AS value, count(*)::bigint AS n
    FROM base GROUP BY grp ORDER BY value DESC, grp LIMIT 50
), top AS (SELECT grp FROM tot ORDER BY value DESC, grp LIMIT 5)
SELECT 'total'::text AS kind, NULL::timestamp AS bucket, grp, value, n FROM tot
UNION ALL
SELECT 'series', bucket, grp, CASE sqlc.arg(measure)::text
           WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
           WHEN 'crash_free' THEN 100 * avg((status <> 'crashed')::int)::float8
           ELSE count(*)::float8 END, count(*)::bigint
FROM base WHERE grp IN (SELECT grp FROM top) GROUP BY bucket, grp
ORDER BY kind DESC, value DESC, bucket, grp;


-- name: ExploreMetrics :many
WITH base AS (
    SELECT m.installation_hash, m.value, m.occurred_at,
           CASE sqlc.arg(group_by)::text
               WHEN '' THEN ''
               WHEN 'name' THEN m.name
               WHEN 'type' THEN m.type
               WHEN 'unit' THEN m.unit
               WHEN 'release' THEN m.app_version
               WHEN 'build' THEN m.app_build
               WHEN 'channel' THEN coalesce(m.channel, '')
               WHEN 'device' THEN coalesce(m.device->>'model', '')
               WHEN 'os' THEN coalesce(m.device->>'osVersion', '')
               WHEN 'platform' THEN m.platform
               ELSE coalesce(m.tags->>substr(sqlc.arg(group_by)::text, 5), '')
           END::text AS grp,
           date_trunc(sqlc.arg(bucket)::text, m.occurred_at AT TIME ZONE 'UTC') AS bucket
    FROM app_metrics m
    WHERE m.org_id = sqlc.arg(org_id) AND m.app_id = sqlc.arg(app_id) AND m.occurred_at >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'text' THEN m.name ILIKE t.value
              WHEN 'name' THEN m.name = t.value
              WHEN 'type' THEN m.type = t.value
              WHEN 'unit' THEN m.unit = t.value
              WHEN 'app_version' THEN m.app_version = t.value
              WHEN 'app_build' THEN m.app_build = t.value
              WHEN 'channel' THEN m.channel = t.value
              WHEN 'device' THEN m.device->>'model' = t.value
              WHEN 'os_version' THEN m.device->>'osVersion' = t.value
              WHEN 'platform' THEN m.platform = t.value
              ELSE m.tags->>substr(t.field, 5) = t.value
          END, false))
), tot AS (
    SELECT grp, CASE sqlc.arg(measure)::text
               WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
               WHEN 'sum' THEN sum(value)
               WHEN 'avg' THEN avg(value)
               WHEN 'min' THEN min(value)
               WHEN 'max' THEN max(value)
               WHEN 'p50' THEN percentile_cont(0.5) WITHIN GROUP (ORDER BY value)
               WHEN 'p95' THEN percentile_cont(0.95) WITHIN GROUP (ORDER BY value)
               WHEN 'last' THEN (array_agg(value ORDER BY occurred_at DESC))[1]
               ELSE count(*)::float8 END AS value, count(*)::bigint AS n
    FROM base GROUP BY grp ORDER BY value DESC, grp LIMIT 50
), top AS (SELECT grp FROM tot ORDER BY value DESC, grp LIMIT 5)
SELECT 'total'::text AS kind, NULL::timestamp AS bucket, grp, value, n FROM tot
UNION ALL
SELECT 'series', bucket, grp, CASE sqlc.arg(measure)::text
           WHEN 'installations' THEN count(DISTINCT installation_hash)::float8
           WHEN 'sum' THEN sum(value)
           WHEN 'avg' THEN avg(value)
           WHEN 'min' THEN min(value)
           WHEN 'max' THEN max(value)
           WHEN 'p50' THEN percentile_cont(0.5) WITHIN GROUP (ORDER BY value)
           WHEN 'p95' THEN percentile_cont(0.95) WITHIN GROUP (ORDER BY value)
           WHEN 'last' THEN (array_agg(value ORDER BY occurred_at DESC))[1]
           ELSE count(*)::float8 END, count(*)::bigint
FROM base WHERE grp IN (SELECT grp FROM top) GROUP BY bucket, grp
ORDER BY kind DESC, value DESC, bucket, grp;
