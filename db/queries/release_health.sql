-- customer-api: release health (ADR-0049), from the daily counters, with
-- adoption from the last 24 hours of session rows. platform and channel are
-- "" for any; version is NULL for every release.

-- ListReleaseHealth returns each release with sessions since since, newest version first.
-- name: ListReleaseHealth :many
WITH d AS (
    SELECT app_version, sum(sessions)::bigint AS sessions, sum(errored)::bigint AS errored, sum(abnormal)::bigint AS abnormal,
           sum(crashed)::bigint AS crashed, min(first_at)::timestamptz AS first_at, max(last_at)::timestamptz AS last_at,
           array_agg(DISTINCT platform ORDER BY platform)::text[] AS platforms
    FROM app_release_days r
    WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id) AND r.day >= sqlc.arg(since)::date
      AND (sqlc.arg(platform)::text = '' OR r.platform = sqlc.arg(platform)::text)
      AND (sqlc.arg(channel)::text = '' OR r.channel = sqlc.arg(channel)::text)
      AND (sqlc.narg(version)::text IS NULL OR r.app_version = sqlc.narg(version)::text)
    GROUP BY app_version
), u AS (
    SELECT app_version, count(DISTINCT installation_hash)::bigint AS installations,
           count(DISTINCT installation_hash) FILTER (WHERE crashed)::bigint AS crashed_installations
    FROM app_release_installations i
    WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.day >= sqlc.arg(since)::date
      AND (sqlc.arg(platform)::text = '' OR i.platform = sqlc.arg(platform)::text)
      AND (sqlc.arg(channel)::text = '' OR i.channel = sqlc.arg(channel)::text)
      AND (sqlc.narg(version)::text IS NULL OR i.app_version = sqlc.narg(version)::text)
    GROUP BY app_version
), a AS (
    SELECT app_version, count(*)::bigint AS n
    FROM app_sessions s
    WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.started_day >= (now() - interval '1 day')::date
      AND s.started_at >= now() - interval '24 hours' AND s.verified AND NOT s.debug
      AND (sqlc.arg(platform)::text = '' OR s.platform = sqlc.arg(platform)::text)
      AND (sqlc.arg(channel)::text = '' OR coalesce(s.channel, '') = sqlc.arg(channel)::text)
    GROUP BY app_version
), n AS (
    SELECT x.first_app_version AS app_version, count(*)::bigint AS n FROM app_issues x
    WHERE x.org_id = sqlc.arg(org_id) AND x.app_id = sqlc.arg(app_id) AND NOT x.overflow GROUP BY x.first_app_version
)
SELECT d.app_version, d.sessions, d.errored, d.abnormal, d.crashed, d.first_at, d.last_at, d.platforms,
       coalesce(u.installations, 0)::bigint AS installations, coalesce(u.crashed_installations, 0)::bigint AS crashed_installations,
       coalesce(a.n, 0)::bigint AS recent_sessions, coalesce((SELECT sum(x.n) FROM a x), 0)::bigint AS recent_total,
       coalesce(n.n, 0)::bigint AS new_issues
FROM d
LEFT JOIN u ON u.app_version = d.app_version
LEFT JOIN a ON a.app_version = d.app_version
LEFT JOIN n ON n.app_version = d.app_version
ORDER BY app_version_key(d.app_version) DESC, d.app_version DESC
LIMIT 200;

-- name: ReleaseHealthDays :many
SELECT day, sum(sessions)::bigint AS sessions, sum(errored)::bigint AS errored, sum(abnormal)::bigint AS abnormal, sum(crashed)::bigint AS crashed
FROM app_release_days
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND app_version = sqlc.arg(version) AND day >= sqlc.arg(since)::date
  AND (sqlc.arg(platform)::text = '' OR platform = sqlc.arg(platform)::text)
  AND (sqlc.arg(channel)::text = '' OR channel = sqlc.arg(channel)::text)
GROUP BY day ORDER BY day;

-- name: ReleaseHealthDurations :many
SELECT durations FROM app_release_days
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND app_version = sqlc.arg(version) AND day >= sqlc.arg(since)::date
  AND (sqlc.arg(platform)::text = '' OR platform = sqlc.arg(platform)::text)
  AND (sqlc.arg(channel)::text = '' OR channel = sqlc.arg(channel)::text);

-- ReleaseHealthUpdates splits a release by OTA update; the nil UUID is the store build.
-- name: ReleaseHealthUpdates :many
SELECT r.update_id, coalesce(u.number, 0)::int AS update_number, sum(r.sessions)::bigint AS sessions, sum(r.crashed)::bigint AS crashed
FROM app_release_days r
LEFT JOIN updates u ON u.org_id = r.org_id AND u.id = r.update_id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id) AND r.app_version = sqlc.arg(version) AND r.day >= sqlc.arg(since)::date
  AND (sqlc.arg(platform)::text = '' OR r.platform = sqlc.arg(platform)::text)
  AND (sqlc.arg(channel)::text = '' OR r.channel = sqlc.arg(channel)::text)
GROUP BY r.update_id, u.number
ORDER BY sessions DESC
LIMIT 20;

-- name: ReleaseNewIssues :many
SELECT number, type, culprit, events FROM app_issues
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND first_app_version = sqlc.arg(version) AND NOT overflow
ORDER BY events DESC, number DESC
LIMIT 10;
