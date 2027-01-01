-- The worker's release health recompute (ADR-0049). ReleaseDirtyOrgs uses the
-- worker's cross-tenant policy; the rest runs in one organization's tenant context.

-- name: ReleaseDirtyOrgs :many
SELECT DISTINCT org_id FROM app_release_dirty_days LIMIT sqlc.arg(max_orgs)::int;

-- ClaimReleaseDays takes the organization's oldest dirty days; a concurrent mark waits for the recompute to commit.
-- name: ClaimReleaseDays :many
DELETE FROM app_release_dirty_days WHERE (org_id, app_id, day) IN (
    SELECT d.org_id, d.app_id, d.day FROM app_release_dirty_days d WHERE d.org_id = sqlc.arg(org_id)
    ORDER BY d.marked_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED)
RETURNING app_id, day;

-- name: DeleteReleaseDay :exec
DELETE FROM app_release_days WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- name: DeleteReleaseDayInstallations :exec
DELETE FROM app_release_installations WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day);

-- InsertReleaseDay counts a day's sessions from verified installations, not
-- debug builds, by release, platform, channel and OTA update. A session's
-- health is crashed, else abnormal, else errored, else healthy. durations
-- counts ended sessions per bucket of bounds (width_bucket: 0 below the first
-- bound, cardinality(bounds) at or above the last).
-- name: InsertReleaseDay :exec
WITH s AS (
    SELECT app_version, platform, coalesce(channel, '') AS channel, coalesce(update_id, '00000000-0000-0000-0000-000000000000'::uuid) AS update_id,
           status, errored, started_at,
           CASE WHEN status <> 'started' AND duration_ms IS NOT NULL THEN width_bucket(duration_ms, sqlc.arg(bounds)::bigint[]) END AS bucket
    FROM app_sessions
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND started_day = sqlc.arg(day) AND verified AND NOT debug
), h AS (
    SELECT app_version, platform, channel, update_id, bucket, count(*)::int AS n FROM s WHERE bucket IS NOT NULL
    GROUP BY app_version, platform, channel, update_id, bucket
), t AS (
    SELECT app_version, platform, channel, update_id, count(*)::int AS sessions,
           count(*) FILTER (WHERE errored AND status NOT IN ('abnormal', 'crashed'))::int AS errored,
           count(*) FILTER (WHERE status = 'abnormal')::int AS abnormal, count(*) FILTER (WHERE status = 'crashed')::int AS crashed,
           min(started_at) AS first_at, max(started_at) AS last_at
    FROM s GROUP BY app_version, platform, channel, update_id
)
INSERT INTO app_release_days (org_id, app_id, day, app_version, platform, channel, update_id, sessions, errored, abnormal, crashed, durations, first_at, last_at)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), t.app_version, t.platform, t.channel, t.update_id, t.sessions, t.errored, t.abnormal, t.crashed,
       ARRAY(SELECT coalesce((SELECT h.n FROM h WHERE h.app_version = t.app_version AND h.platform = t.platform AND h.channel = t.channel
                                                AND h.update_id = t.update_id AND h.bucket = i), 0)
             FROM generate_series(0, cardinality(sqlc.arg(bounds)::bigint[])) AS i ORDER BY i),
       t.first_at, t.last_at
FROM t;

-- name: InsertReleaseDayInstallations :exec
INSERT INTO app_release_installations (org_id, app_id, day, app_version, platform, channel, installation_hash, crashed)
SELECT sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), app_version, platform, coalesce(channel, ''), installation_hash, bool_or(status = 'crashed')
FROM app_sessions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND started_day = sqlc.arg(day) AND verified AND NOT debug
GROUP BY app_version, platform, coalesce(channel, ''), installation_hash;

-- name: DeleteOldReleaseDays :execrows
DELETE FROM app_release_days WHERE org_id = sqlc.arg(org_id) AND day < current_date - 90;

-- name: DeleteOldReleaseInstallations :execrows
DELETE FROM app_release_installations WHERE (org_id, app_id, day, app_version, platform, channel, installation_hash) IN (
    SELECT i.org_id, i.app_id, i.day, i.app_version, i.platform, i.channel, i.installation_hash FROM app_release_installations i
    WHERE i.org_id = sqlc.arg(org_id) AND i.day < current_date - 90 LIMIT 10000);

-- MarkInstallationReleaseDays queues the days an installation has sessions on, before they are deleted, for a recount.
-- name: MarkInstallationReleaseDays :exec
INSERT INTO app_release_dirty_days (org_id, app_id, day)
SELECT DISTINCT s.org_id, s.app_id, s.started_day FROM app_sessions s
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.installation_hash = sqlc.arg(installation_hash)
ON CONFLICT DO NOTHING;

-- name: DeleteInstallationReleaseRows :exec
DELETE FROM app_release_installations WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);
