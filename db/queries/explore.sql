-- customer-api: Explore (ADR-0046). Each query takes the dataset's rows since
-- since that pass the filter terms (a JSON array of {field, value, negated};
-- a row is kept when no term fails), gives each its group and its UTC time
-- bucket ("hour" or "day"), and returns the top 50 groups by value over the
-- period (kind "total", no bucket) and the value per bucket for the top 5
-- (kind "series"). measure and group_by pick CASE branches.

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
               WHEN 'level' THEN CASE WHEN (e.record->>'handled')::boolean THEN 'error' ELSE 'fatal' END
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
              WHEN 'level' THEN (t.value = 'fatal') = NOT (e.record->>'handled')::boolean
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

-- name: ListExploreQueries :many
SELECT id, name, spec, created_at FROM app_explore_queries
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id)
ORDER BY created_at, id;

-- name: CountExploreQueries :one
SELECT count(*)::int FROM app_explore_queries WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id);

-- name: AddExploreQuery :one
INSERT INTO app_explore_queries (org_id, app_id, identity_id, name, spec)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(identity_id), sqlc.arg(name), sqlc.arg(spec))
RETURNING id, created_at;

-- name: DeleteExploreQuery :execrows
DELETE FROM app_explore_queries
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND identity_id = sqlc.arg(identity_id);

-- name: ListDashboards :many
SELECT d.id, d.name, d.days, jsonb_array_length(d.widgets)::int AS widget_count, d.version, d.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name
FROM app_dashboards d LEFT JOIN auth.identities u ON u.id = d.updated_by
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id)
ORDER BY d.name, d.id;

-- name: GetDashboard :one
SELECT d.id, d.name, d.days, d.widgets, d.version, d.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name
FROM app_dashboards d LEFT JOIN auth.identities u ON u.id = d.updated_by
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id) AND d.id = sqlc.arg(id);

-- name: CountDashboards :one
SELECT count(*)::int FROM app_dashboards WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- name: AddDashboard :one
INSERT INTO app_dashboards (org_id, app_id, name, days, widgets, created_by, updated_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(name), sqlc.arg(days), sqlc.arg(widgets), sqlc.arg(actor), sqlc.arg(actor))
RETURNING id, version, updated_at;

-- UpdateDashboard saves a dashboard only at the version the editor read; no row means it changed or doesn't exist.
-- name: UpdateDashboard :one
UPDATE app_dashboards SET name = sqlc.arg(name), days = sqlc.arg(days), widgets = sqlc.arg(widgets), version = version + 1,
       updated_by = sqlc.arg(actor), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND version = sqlc.arg(version)
RETURNING version, updated_at;

-- name: DeleteDashboard :execrows
DELETE FROM app_dashboards WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);
