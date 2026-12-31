-- customer-api: an app's monitoring setup (ADR-0036, P14 A1).

-- MonitoringSetup is the app's settings row and the first UTC day a record
-- was accepted, which only happens once a device has consent.
-- name: MonitoringSetup :one
SELECT s.monitoring, s.sdk_seen_at, s.test_error_at, s.updated_at, s.capture_screenshot, s.capture_video,
       (SELECT min(d.day) FROM monitor_ingest_daily d
        WHERE d.org_id = s.org_id AND d.app_id = s.app_id AND d.kind IN ('log', 'error', 'session') AND d.outcome = 'accepted')::date AS first_record_day
FROM app_monitoring_settings s WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id);

-- name: SetMonitoring :exec
INSERT INTO app_monitoring_settings (org_id, app_id, monitoring) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(monitoring))
ON CONFLICT (org_id, app_id) DO UPDATE SET monitoring = excluded.monitoring, updated_at = now();

-- ListIssues is a page of the app's issues seen since since, most recently
-- seen first, with their events and distinct installations in the period.
-- name: ListIssues :many
SELECT i.id, i.number, i.type, i.message, i.culprit, i.language, i.mechanism, i.handled, i.platforms, i.state, i.unsymbolicated, i.overflow,
       i.first_seen, i.last_seen, i.first_app_version, i.last_app_version, i.regressed_at, i.resolved_at, i.events AS total_events,
       coalesce((SELECT sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END) FROM app_issue_hours h
                 WHERE h.org_id = i.org_id AND h.app_id = i.app_id AND h.issue_id = i.id AND h.hour >= sqlc.arg(since)::timestamptz), 0)::bigint AS events,
       (SELECT count(DISTINCT n.installation_hash) FROM app_issue_installations n
        WHERE n.org_id = i.org_id AND n.app_id = i.app_id AND n.issue_id = i.id AND n.day >= sqlc.arg(since)::date
          AND (NOT sqlc.arg(verified_only)::boolean OR n.verified))::bigint AS installations
FROM app_issues i
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.last_seen >= sqlc.arg(since)::timestamptz
  AND (sqlc.arg(state)::text = '' OR i.state = sqlc.arg(state)::text)
  AND (sqlc.arg(platform)::text = '' OR sqlc.arg(platform)::text = ANY (i.platforms))
  AND (sqlc.arg(app_version)::text = '' OR EXISTS (SELECT 1 FROM app_error_events e
       WHERE e.org_id = i.org_id AND e.app_id = i.app_id AND e.issue_id = i.id AND e.app_version = sqlc.arg(app_version)::text))
  AND (sqlc.narg(after_seen)::timestamptz IS NULL OR (i.last_seen, i.id) < (sqlc.narg(after_seen)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY i.last_seen DESC, i.id DESC
LIMIT sqlc.arg(max_rows)::int;

-- IssueByNumber is one issue with its period counts, as ListIssues gives them.
-- name: IssueByNumber :one
SELECT i.id, i.number, i.type, i.message, i.culprit, i.language, i.mechanism, i.handled, i.platforms, i.state, i.unsymbolicated, i.overflow,
       i.first_seen, i.last_seen, i.first_app_version, i.last_app_version, i.regressed_at, i.resolved_at, i.events AS total_events,
       coalesce((SELECT sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END) FROM app_issue_hours h
                 WHERE h.org_id = i.org_id AND h.app_id = i.app_id AND h.issue_id = i.id AND h.hour >= sqlc.arg(since)::timestamptz), 0)::bigint AS events,
       (SELECT count(DISTINCT n.installation_hash) FROM app_issue_installations n
        WHERE n.org_id = i.org_id AND n.app_id = i.app_id AND n.issue_id = i.id AND n.day >= sqlc.arg(since)::date
          AND (NOT sqlc.arg(verified_only)::boolean OR n.verified))::bigint AS installations
FROM app_issues i
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number);

-- IssueDaily is each issue's events per UTC day since since.
-- name: IssueDaily :many
SELECT h.issue_id, date_trunc('day', h.hour AT TIME ZONE 'UTC')::date AS day,
       sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END)::bigint AS events
FROM app_issue_hours h
WHERE h.org_id = sqlc.arg(org_id) AND h.app_id = sqlc.arg(app_id) AND h.issue_id = ANY (sqlc.arg(issue_ids)::uuid[]) AND h.hour >= sqlc.arg(since)::timestamptz
GROUP BY 1, 2;

-- IssueVersions counts an issue's kept events by app version since since.
-- name: IssueVersions :many
SELECT app_version, count(*)::bigint AS events FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id) AND occurred_at >= sqlc.arg(since)::timestamptz
GROUP BY app_version ORDER BY events DESC, app_version LIMIT 20;

-- name: IssueEvents :many
SELECT id, occurred_at, platform, installation_hash, verified, sdk_name, sdk_version, app_version, update_id, channel, session, device, record
FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id)
  AND (sqlc.narg(after_time)::timestamptz IS NULL OR (occurred_at, id) < (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(max_rows)::int;

-- SetIssueState changes the state of the named issues that aren't in it yet and returns how many changed.
-- name: SetIssueState :execrows
UPDATE app_issues SET state = sqlc.arg(state)::text, updated_at = now(),
       resolved_at = CASE WHEN sqlc.arg(state)::text = 'resolved' THEN now() ELSE NULL END
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = ANY (sqlc.arg(numbers)::int[]) AND state <> sqlc.arg(state)::text;

-- InstallationsByPrefix finds installations whose hash starts with prefix, by their newest session or kept event.
-- name: InstallationsByPrefix :many
SELECT x.installation_hash, x.platform, max(x.t)::timestamptz AS last_seen, (array_agg(x.app_version ORDER BY x.t DESC))[1]::text AS app_version
FROM (SELECT s.installation_hash, s.platform, s.started_at AS t, s.app_version FROM app_sessions s
      WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND substr(s.installation_hash, 1, sqlc.arg(n)::int) = sqlc.arg(prefix)::bytea
      UNION ALL
      SELECT e.installation_hash, e.platform, e.occurred_at, e.app_version FROM app_error_events e
      WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND substr(e.installation_hash, 1, sqlc.arg(n)::int) = sqlc.arg(prefix)::bytea) x
GROUP BY x.installation_hash, x.platform ORDER BY last_seen DESC LIMIT 20;

-- InstallationsByUser finds installations whose kept events carry the user ID hash.
-- name: InstallationsByUser :many
SELECT installation_hash, platform, max(occurred_at)::timestamptz AS last_seen, (array_agg(app_version ORDER BY occurred_at DESC))[1]::text AS app_version
FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND record->'user'->>'idHash' = sqlc.arg(user_hash)::text
GROUP BY installation_hash, platform ORDER BY last_seen DESC LIMIT 20;

-- InstallationRecords is one installation's newest sessions, kept errors and logs, at most 100 of each.
-- name: InstallationRecords :many
(SELECT s.started_at AS t, 'session'::text AS kind, s.id AS session_id, s.status AS title, ''::text AS body, 0::int AS issue_number, s.app_version
 FROM app_sessions s WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.installation_hash = sqlc.arg(installation_hash)
 ORDER BY s.started_at DESC LIMIT 100)
UNION ALL
(SELECT e.occurred_at, 'error', e.session_id, coalesce(e.record->'exceptions'->0->>'type', ''), coalesce(e.record->'exceptions'->0->>'message', ''),
        i.number, e.app_version
 FROM app_error_events e JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
 WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.installation_hash = sqlc.arg(installation_hash)
 ORDER BY e.occurred_at DESC LIMIT 100)
UNION ALL
(SELECT l.occurred_at, 'log', l.session_id, l.severity, l.body, 0, l.app_version
 FROM app_log_records l WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND l.installation_hash = sqlc.arg(installation_hash)
 ORDER BY l.occurred_at DESC LIMIT 100)
ORDER BY t DESC;

-- name: RequestInstallationDeletion :exec
INSERT INTO monitor_deletions (org_id, app_id, installation_hash, source)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(installation_hash), 'console')
ON CONFLICT (org_id, app_id, installation_hash) DO UPDATE SET requested_at = now(), source = excluded.source;

-- SymbolFileByBundle is the bundle's newest map upload.
-- name: SymbolFileByBundle :one
SELECT id, bundle_sha256, kind, platform, app_version, map_sha256, size_bytes, status, reject_reason, created_at, ready_at
FROM symbol_files WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND bundle_sha256 = sqlc.arg(bundle_sha256)
ORDER BY created_at DESC LIMIT 1;

-- name: CreateSymbolFile :exec
INSERT INTO symbol_files (org_id, app_id, id, bundle_sha256, kind, platform, app_version, map_sha256, size_bytes, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(id), sqlc.arg(bundle_sha256), sqlc.arg(kind), sqlc.arg(platform), sqlc.narg(app_version),
        sqlc.arg(map_sha256), sqlc.arg(size_bytes), sqlc.arg(created_by));

-- StartSymbolProcessing moves an upload to processing; false when another upload holds the bundle (unique index).
-- name: StartSymbolProcessing :execrows
UPDATE symbol_files SET status = 'processing'
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND status = 'awaiting_upload';

-- ListSymbolFiles is the app's newest map uploads for the console.
-- name: ListSymbolFiles :many
SELECT bundle_sha256, kind, platform, app_version, map_sha256, size_bytes, status, reject_reason, created_at, ready_at
FROM symbol_files WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND status <> 'awaiting_upload'
ORDER BY created_at DESC LIMIT 50;

-- NewestBundle is the bundle digest of the app's most recent session that reported one, for the Setup checklist.
-- name: NewestBundle :one
SELECT bundle_digest, app_version, started_at FROM app_sessions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND bundle_digest IS NOT NULL
ORDER BY started_at DESC LIMIT 1;


-- name: SetScreenshotCapture :exec
INSERT INTO app_monitoring_settings (org_id, app_id, capture_screenshot) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(capture_screenshot))
ON CONFLICT (org_id, app_id) DO UPDATE SET capture_screenshot = excluded.capture_screenshot, updated_at = now();

-- name: SetVideoCapture :exec
INSERT INTO app_monitoring_settings (org_id, app_id, capture_video) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(capture_video))
ON CONFLICT (org_id, app_id) DO UPDATE SET capture_video = excluded.capture_video, updated_at = now();

-- EventScreenshots is the state of the screenshots of the given kept errors.
-- name: EventScreenshots :many
SELECT error_id, id, state FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND error_id = ANY (sqlc.arg(error_ids)::uuid[]);

-- name: ScreenshotByID :one
SELECT error_id, kind, state FROM app_attachments WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- PurgeScreenshots marks all of an app's screenshots for the worker to delete, and returns how many.
-- name: PurgeScreenshots :execrows
UPDATE app_attachments SET state = 'purging', raw = NULL
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND state <> 'purging';
