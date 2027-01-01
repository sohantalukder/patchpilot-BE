-- customer-api: an app's monitoring setup (ADR-0036, P14 A1).

-- MonitoringSetup is the app's settings row and the first UTC day a record
-- was accepted, which only happens once a device has consent.
-- name: MonitoringSetup :one
SELECT s.monitoring, s.sdk_seen_at, s.test_error_at, s.updated_at, s.capture_screenshot, s.capture_video, s.trace_sample_rate, s.replay_sample_rate, s.profile_sample_rate,
       (SELECT min(d.day) FROM monitor_ingest_daily d
        WHERE d.org_id = s.org_id AND d.app_id = s.app_id AND d.kind IN ('log', 'error', 'session') AND d.outcome = 'accepted')::date AS first_record_day
FROM app_monitoring_settings s WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id);

-- name: SetMonitoring :exec
INSERT INTO app_monitoring_settings (org_id, app_id, monitoring) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(monitoring))
ON CONFLICT (org_id, app_id) DO UPDATE SET monitoring = excluded.monitoring, updated_at = now();

-- ListIssues is a page of the app's issues seen since since, with their
-- events and distinct installations in the period. sort is last_seen (most
-- recent first, paged by after_seen and after_id), first_seen, events,
-- installations or priority (paged by skip). The Issues query (ADR-0043)
-- comes as two JSON arrays of {field, value, negated}: issue terms on the
-- issue's own fields, event terms on a kept event's value in the period. A term fails when its
-- negation equals whether it matched; an issue is listed when none fails.
-- name: ListIssues :many
WITH page AS (
    SELECT i.id, i.number, i.type, i.message, i.culprit, i.language, i.mechanism, i.handled, i.platforms, i.state, i.unsymbolicated, i.overflow,
           i.first_seen, i.last_seen, i.first_app_version, i.last_app_version, i.regressed_at, i.resolved_at, i.events AS total_events,
           i.priority, issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at)::text AS substatus,
           i.assignee_id, coalesce(nullif(ai.display_name, ''), ai.email, '')::text AS assignee_name,
           i.resolved_version, i.ignore_until, i.ignore_events_left, i.ignore_until_escalating,
       EXISTS (SELECT 1 FROM app_issue_bookmarks b WHERE b.org_id = i.org_id AND b.app_id = i.app_id AND b.issue_id = i.id
               AND b.identity_id = sqlc.arg(me)::uuid) AS bookmarked,
           (i.state = 'unresolved' AND issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at) <> 'ongoing'
            AND (i.reviewed_at IS NULL OR i.reviewed_at < coalesce(i.regressed_at, i.first_seen)))::boolean AS for_review,
           coalesce((SELECT sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END) FROM app_issue_hours h
                     WHERE h.org_id = i.org_id AND h.app_id = i.app_id AND h.issue_id = i.id AND h.hour >= sqlc.arg(since)::timestamptz), 0)::bigint AS events,
           (SELECT count(DISTINCT n.installation_hash) FROM app_issue_installations n
            WHERE n.org_id = i.org_id AND n.app_id = i.app_id AND n.issue_id = i.id AND n.day >= sqlc.arg(since)::date
              AND (NOT sqlc.arg(verified_only)::boolean OR n.verified))::bigint AS installations
    FROM app_issues i LEFT JOIN auth.identities ai ON ai.id = i.assignee_id
    WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.last_seen >= sqlc.arg(since)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(issue_terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = coalesce(CASE t.field
              WHEN 'state' THEN i.state = t.value
              WHEN 'priority' THEN i.priority = t.value
              WHEN 'substatus' THEN issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at) = t.value
              WHEN 'platform' THEN t.value = ANY (i.platforms)
              WHEN 'level' THEN (t.value = 'fatal') = NOT i.handled
              WHEN 'assigned' THEN (t.value = 'none' AND i.assignee_id IS NULL) OR (t.value = 'me' AND i.assignee_id = sqlc.arg(me)::uuid)
                  OR i.assignee_id::text = t.value OR lower(ai.email) = t.value
              WHEN 'bookmarked' THEN EXISTS (SELECT 1 FROM app_issue_bookmarks b
                  WHERE b.org_id = i.org_id AND b.app_id = i.app_id AND b.issue_id = i.id AND b.identity_id = sqlc.arg(me)::uuid)
              WHEN 'for_review' THEN i.state = 'unresolved' AND issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at) <> 'ongoing'
                  AND (i.reviewed_at IS NULL OR i.reviewed_at < coalesce(i.regressed_at, i.first_seen))
              WHEN 'text' THEN i.type ILIKE t.value OR i.message ILIKE t.value OR i.culprit ILIKE t.value OR i.number::text = trim(BOTH '%' FROM t.value)
              WHEN 'type' THEN i.type ILIKE t.value
              WHEN 'message' THEN i.message ILIKE t.value
              WHEN 'culprit' THEN i.culprit ILIKE t.value
              WHEN 'number' THEN i.number::text = t.value
          END, false))
      AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset(sqlc.arg(event_terms)::jsonb) t(field text, value text, negated boolean)
          WHERE t.negated = EXISTS (SELECT 1 FROM app_error_events e
              WHERE e.org_id = i.org_id AND e.app_id = i.app_id AND e.issue_id = i.id AND e.occurred_at >= sqlc.arg(since)::timestamptz
                AND CASE t.field
                    WHEN 'app_version' THEN e.app_version
                    WHEN 'app_build' THEN e.session->>'app_build'
                    WHEN 'channel' THEN e.channel
                    WHEN 'device' THEN e.device->>'model'
                    WHEN 'os_version' THEN e.os_version
                    ELSE CASE WHEN jsonb_typeof(e.record->'tags') = 'object' THEN e.record->'tags'->>substr(t.field, 5) END
                END = t.value))
      AND (sqlc.narg(after_seen)::timestamptz IS NULL OR (i.last_seen, i.id) < (sqlc.narg(after_seen)::timestamptz, sqlc.narg(after_id)::uuid))
)
SELECT * FROM page
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'first_seen' THEN page.first_seen END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'events' THEN page.events END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'installations' THEN page.installations END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'priority' THEN array_position(ARRAY['high', 'medium', 'low'], page.priority) END ASC NULLS LAST,
    page.last_seen DESC, page.id DESC
LIMIT sqlc.arg(max_rows)::int OFFSET sqlc.arg(skip)::int;

-- IssueByNumber is one issue with its period counts, as ListIssues gives them.
-- name: IssueByNumber :one
SELECT i.id, i.number, i.type, i.message, i.culprit, i.language, i.mechanism, i.handled, i.platforms, i.state, i.unsymbolicated, i.overflow,
       i.first_seen, i.last_seen, i.first_app_version, i.last_app_version, i.regressed_at, i.resolved_at, i.events AS total_events,
       i.priority, issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at)::text AS substatus,
       i.assignee_id, coalesce(nullif(ai.display_name, ''), ai.email, '')::text AS assignee_name,
       i.resolved_version, i.ignore_until, i.ignore_events_left, i.ignore_until_escalating,
       EXISTS (SELECT 1 FROM app_issue_bookmarks b WHERE b.org_id = i.org_id AND b.app_id = i.app_id AND b.issue_id = i.id
               AND b.identity_id = sqlc.arg(me)::uuid) AS bookmarked,
       (i.state = 'unresolved' AND issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at) <> 'ongoing'
            AND (i.reviewed_at IS NULL OR i.reviewed_at < coalesce(i.regressed_at, i.first_seen)))::boolean AS for_review,
       coalesce((SELECT sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END) FROM app_issue_hours h
                 WHERE h.org_id = i.org_id AND h.app_id = i.app_id AND h.issue_id = i.id AND h.hour >= sqlc.arg(since)::timestamptz), 0)::bigint AS events,
       (SELECT count(DISTINCT n.installation_hash) FROM app_issue_installations n
        WHERE n.org_id = i.org_id AND n.app_id = i.app_id AND n.issue_id = i.id AND n.day >= sqlc.arg(since)::date
          AND (NOT sqlc.arg(verified_only)::boolean OR n.verified))::bigint AS installations
FROM app_issues i LEFT JOIN auth.identities ai ON ai.id = i.assignee_id
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number);

-- IssueDaily is each issue's events per UTC day since since.
-- name: IssueDaily :many
SELECT h.issue_id, date_trunc('day', h.hour AT TIME ZONE 'UTC')::date AS day,
       sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END)::bigint AS events
FROM app_issue_hours h
WHERE h.org_id = sqlc.arg(org_id) AND h.app_id = sqlc.arg(app_id) AND h.issue_id = ANY (sqlc.arg(issue_ids)::uuid[]) AND h.hour >= sqlc.arg(since)::timestamptz
GROUP BY 1, 2;

-- IssuesHourly is each issue's events per UTC hour since since.
-- name: IssuesHourly :many
SELECT h.issue_id, h.hour, sum(CASE WHEN sqlc.arg(verified_only)::boolean THEN h.verified ELSE h.events END)::bigint AS events
FROM app_issue_hours h
WHERE h.org_id = sqlc.arg(org_id) AND h.app_id = sqlc.arg(app_id) AND h.issue_id = ANY (sqlc.arg(issue_ids)::uuid[]) AND h.hour >= sqlc.arg(since)::timestamptz
GROUP BY 1, 2;

-- MarkIssuesReviewed marks the numbered open issues reviewed and returns the numbers marked.
-- name: MarkIssuesReviewed :many
UPDATE app_issues SET reviewed_at = now(), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = ANY (sqlc.arg(numbers)::int[]) AND state = 'unresolved'
RETURNING number;

-- IssueSearchValues suggests values for an Issues query key from the app's
-- kept events since since: the most common values starting with prefix (an
-- ILIKE pattern), or with field "" the custom tag keys seen.
-- name: IssueSearchValues :many
WITH ev AS (
    SELECT e.app_version, e.session, e.channel, e.device, e.os_version, e.record FROM app_error_events e
    WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.occurred_at >= sqlc.arg(since)::timestamptz
    ORDER BY e.occurred_at DESC LIMIT 5000
), v AS (
    SELECT CASE sqlc.arg(field)::text
        WHEN '' THEN NULL
        WHEN 'app_version' THEN ev.app_version
        WHEN 'app_build' THEN ev.session->>'app_build'
        WHEN 'channel' THEN ev.channel
        WHEN 'device' THEN ev.device->>'model'
        WHEN 'os_version' THEN ev.os_version
        ELSE CASE WHEN jsonb_typeof(ev.record->'tags') = 'object' THEN ev.record->'tags'->>substr(sqlc.arg(field)::text, 5) END
    END AS value FROM ev WHERE sqlc.arg(field)::text <> ''
    UNION ALL
    SELECT t.key FROM ev, jsonb_object_keys(CASE WHEN jsonb_typeof(ev.record->'tags') = 'object' THEN ev.record->'tags' ELSE '{}' END) t(key)
    WHERE sqlc.arg(field)::text = ''
)
SELECT value::text, count(*)::bigint AS events FROM v
WHERE value IS NOT NULL AND value <> '' AND value ILIKE sqlc.arg(prefix)::text
GROUP BY value ORDER BY events DESC, value LIMIT 10;

-- IssueVersions counts an issue's kept events by app version since since, with the first time each version was seen.
-- name: IssueVersions :many
SELECT app_version, count(*)::bigint AS events, min(occurred_at)::timestamptz AS first_seen FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id) AND occurred_at >= sqlc.arg(since)::timestamptz
GROUP BY app_version ORDER BY events DESC, app_version LIMIT 20;

-- name: IssueEvents :many
SELECT id, occurred_at, platform, installation_hash, verified, sdk_name, sdk_version, app_version, update_id, channel, session, device, record, session_id
FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id)
  AND (sqlc.narg(after_time)::timestamptz IS NULL OR (occurred_at, id) < (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(max_rows)::int;

-- SetIssueState changes the state of the named issues that aren't in it yet and returns the numbers that changed.
-- name: SetIssueState :many
UPDATE app_issues SET state = sqlc.arg(state)::text, updated_at = now(),
       resolved_at = CASE WHEN sqlc.arg(state)::text = 'resolved' THEN now() ELSE NULL END,
       resolved_version = CASE WHEN sqlc.arg(state)::text = 'resolved' AND sqlc.arg(next_release)::boolean THEN last_app_version END,
       ignore_until = CASE WHEN sqlc.arg(state)::text = 'ignored' AND sqlc.arg(ignore_hours)::int > 0
                           THEN now() + make_interval(hours => sqlc.arg(ignore_hours)::int) END,
       ignore_events_left = CASE WHEN sqlc.arg(state)::text = 'ignored' AND sqlc.arg(ignore_events)::int > 0 THEN sqlc.arg(ignore_events)::int END,
       ignore_until_escalating = sqlc.arg(state)::text = 'ignored' AND sqlc.arg(ignore_until_escalating)::boolean
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = ANY (sqlc.arg(numbers)::int[]) AND state <> sqlc.arg(state)::text
RETURNING number;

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

-- SymbolFileByDebugID is the newest upload of a kind for a debug ID (a bundle digest, an app build or a build ID).
-- name: SymbolFileByDebugID :one
SELECT id, debug_id, kind, platform, app_version, map_sha256, size_bytes, status, reject_reason, created_at, ready_at
FROM symbol_files WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND kind = sqlc.arg(kind) AND debug_id = sqlc.arg(debug_id)
ORDER BY created_at DESC LIMIT 1;

-- name: CreateSymbolFile :exec
INSERT INTO symbol_files (org_id, app_id, id, debug_id, kind, platform, app_version, map_sha256, size_bytes, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(id), sqlc.arg(debug_id), sqlc.arg(kind), sqlc.arg(platform), sqlc.narg(app_version),
        sqlc.arg(map_sha256), sqlc.arg(size_bytes), sqlc.arg(created_by));

-- StartSymbolProcessing moves an upload to processing; false when another upload holds the debug ID (unique index).
-- name: StartSymbolProcessing :execrows
UPDATE symbol_files SET status = 'processing'
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND status = 'awaiting_upload';

-- ListSymbolFiles is the app's newest symbol file uploads for the console.
-- name: ListSymbolFiles :many
SELECT debug_id, kind, platform, app_version, map_sha256, size_bytes, status, reject_reason, created_at, ready_at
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

-- name: SetTraceSampleRate :exec
INSERT INTO app_monitoring_settings (org_id, app_id, trace_sample_rate) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(trace_sample_rate))
ON CONFLICT (org_id, app_id) DO UPDATE SET trace_sample_rate = excluded.trace_sample_rate, updated_at = now();

-- name: SetVideoCapture :exec
INSERT INTO app_monitoring_settings (org_id, app_id, capture_video) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(capture_video))
ON CONFLICT (org_id, app_id) DO UPDATE SET capture_video = excluded.capture_video, updated_at = now();

-- EventScreenshots is the state of the screenshots of the given kept errors.
-- name: EventScreenshots :many
SELECT error_id, id, state FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND error_id = ANY (sqlc.arg(error_ids)::uuid[]) AND kind IN ('screenshot', 'frames', 'file');

-- name: ScreenshotByID :one
SELECT error_id, kind, state, coalesce(name, '')::text AS name, coalesce(content_type, '')::text AS content_type FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND kind IN ('screenshot', 'frames', 'file', 'replay');

-- PurgeScreenshots marks all of an app's screenshots for the worker to delete, and returns how many.
-- name: PurgeScreenshots :execrows
UPDATE app_attachments SET state = 'purging', raw = NULL
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND state <> 'purging';

-- name: SetIssuePriority :execrows
UPDATE app_issues SET priority = sqlc.arg(priority), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = sqlc.arg(number);

-- SetIssueAssignee assigns the numbered issues to a member, or to nobody with a null assignee, and returns the numbers that changed.
-- name: SetIssueAssignee :many
UPDATE app_issues SET assignee_id = sqlc.narg(assignee_id), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = ANY (sqlc.arg(numbers)::int[])
  AND assignee_id IS DISTINCT FROM sqlc.narg(assignee_id)
RETURNING number;

-- AddIssueActivity records a change or a comment on the numbered issue; no row means no such issue.
-- name: AddIssueActivity :one
INSERT INTO app_issue_activity (org_id, app_id, issue_id, kind, actor_id, value, body)
SELECT i.org_id, i.app_id, i.id, sqlc.arg(kind), sqlc.arg(actor_id)::uuid, sqlc.narg(value), sqlc.narg(body)
FROM app_issues i WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
RETURNING id, created_at;

-- AddIssuesActivity records the same change on several numbered issues.
-- name: AddIssuesActivity :exec
INSERT INTO app_issue_activity (org_id, app_id, issue_id, kind, actor_id, value)
SELECT i.org_id, i.app_id, i.id, sqlc.arg(kind), sqlc.arg(actor_id)::uuid, sqlc.narg(value)
FROM app_issues i WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = ANY (sqlc.arg(numbers)::int[]);

-- IssueActivity is the numbered issue's activity, oldest first, with the names of the actor and of an assigned member.
-- name: IssueActivity :many
SELECT a.id, a.kind, a.actor_id, a.value, a.body, a.created_at,
       coalesce(nullif(who.display_name, ''), who.email, '')::text AS actor_name,
       coalesce(nullif(v.display_name, ''), v.email, '')::text AS value_name
FROM app_issue_activity a
JOIN app_issues i ON i.org_id = a.org_id AND i.app_id = a.app_id AND i.id = a.issue_id
LEFT JOIN auth.identities who ON who.id = a.actor_id
LEFT JOIN auth.identities v ON a.kind = 'assignee' AND v.id::text = a.value
WHERE a.org_id = sqlc.arg(org_id) AND a.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
ORDER BY a.created_at, a.id
LIMIT 500;

-- DeleteIssueComment deletes a comment its author wrote.
-- name: DeleteIssueComment :execrows
DELETE FROM app_issue_activity
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND kind = 'comment' AND actor_id = sqlc.arg(actor_id)::uuid;

-- IssueTagValues is the top five values of each dimension over the numbered
-- issue's kept events since since: app version and build, OS version, device
-- model, channel, platform, device class, country and level (since S6), and each custom tag as "tag:<key>", with how many
-- events had each value and how many had the dimension at all.
-- name: IssueTagValues :many
WITH ev AS (
    SELECT e.app_version, e.os_version, e.channel, e.platform, e.device, e.record, e.session
    FROM app_error_events e JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
    WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number) AND e.occurred_at >= sqlc.arg(since)::timestamptz
), kv AS (
    SELECT 'app_version' AS key, app_version AS value FROM ev
    UNION ALL SELECT 'app_build', session->>'app_build' FROM ev
    UNION ALL SELECT 'os_version', os_version FROM ev
    UNION ALL SELECT 'device', device->>'model' FROM ev
    UNION ALL SELECT 'channel', channel FROM ev
    UNION ALL SELECT 'platform', platform FROM ev
    UNION ALL SELECT 'device_class', device->>'class' FROM ev
    UNION ALL SELECT 'country', record->>'country' FROM ev
    UNION ALL SELECT 'level', record->>'level' FROM ev
    UNION ALL SELECT 'tag:' || t.key, t.value FROM ev, jsonb_each_text(CASE WHEN jsonb_typeof(ev.record->'tags') = 'object' THEN ev.record->'tags' ELSE '{}' END) t
), counted AS (
    SELECT key, value, count(*)::bigint AS events, sum(count(*)) OVER (PARTITION BY key)::bigint AS total,
           row_number() OVER (PARTITION BY key ORDER BY count(*) DESC, value) AS rank
    FROM kv WHERE value IS NOT NULL AND value <> '' GROUP BY key, value
)
SELECT key::text, value::text, events, total FROM counted WHERE rank <= 5 AND key IN (SELECT key FROM counted GROUP BY key ORDER BY key LIMIT 30)
ORDER BY key, events DESC, value;

-- MergeIssues merges the source issues into the target (merge_issues) and returns how many were merged.
-- name: MergeIssues :one
SELECT merge_issues(sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(target)::int, sqlc.arg(sources)::int[], sqlc.arg(actor_id)::uuid)::int AS merged;

-- MergedInto is the number of the issue a merged issue's number now belongs to.
-- name: MergedInto :one
SELECT i.number FROM app_issue_merges m JOIN app_issues i ON i.org_id = m.org_id AND i.app_id = m.app_id AND i.id = m.issue_id
WHERE m.org_id = sqlc.arg(org_id) AND m.app_id = sqlc.arg(app_id) AND m.number = sqlc.arg(number);

-- name: AddIssueBookmark :execrows
INSERT INTO app_issue_bookmarks (org_id, app_id, issue_id, identity_id)
SELECT i.org_id, i.app_id, i.id, sqlc.arg(identity_id) FROM app_issues i
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
ON CONFLICT DO NOTHING;

-- name: RemoveIssueBookmark :exec
DELETE FROM app_issue_bookmarks b USING app_issues i
WHERE b.org_id = sqlc.arg(org_id) AND b.app_id = sqlc.arg(app_id) AND b.identity_id = sqlc.arg(identity_id)
  AND i.org_id = b.org_id AND i.app_id = b.app_id AND i.id = b.issue_id AND i.number = sqlc.arg(number);

-- name: ListSavedSearches :many
SELECT id, name, filter, created_at FROM app_saved_searches
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id)
ORDER BY created_at LIMIT 20;

-- name: CountSavedSearches :one
SELECT count(*)::int FROM app_saved_searches WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id);

-- name: AddSavedSearch :one
INSERT INTO app_saved_searches (org_id, app_id, identity_id, name, filter)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(identity_id), sqlc.arg(name), sqlc.arg(filter))
RETURNING id, created_at;

-- name: DeleteSavedSearch :execrows
DELETE FROM app_saved_searches
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND identity_id = sqlc.arg(identity_id);

-- name: GetGroupingRules :one
SELECT coalesce((SELECT grouping_rules FROM app_monitoring_settings WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)), '')::text;

-- name: GetScrubRules :one
SELECT coalesce((SELECT scrub_rules FROM app_monitoring_settings WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)), '')::text;

-- name: SetScrubRules :exec
INSERT INTO app_monitoring_settings (org_id, app_id, scrub_rules) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(scrub_rules))
ON CONFLICT (org_id, app_id) DO UPDATE SET scrub_rules = excluded.scrub_rules, updated_at = now();

-- name: SetGroupingRules :exec
INSERT INTO app_monitoring_settings (org_id, app_id, grouping_rules) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(grouping_rules))
ON CONFLICT (org_id, app_id) DO UPDATE SET grouping_rules = excluded.grouping_rules, updated_at = now();

-- SimilarIssues is up to ten other issues of the app with the numbered issue's
-- type and either its culprit or its message, most recently seen first.
-- name: SimilarIssues :many
SELECT o.number, o.type, o.message, o.culprit, o.state, o.events, o.last_seen,
       (o.culprit = i.culprit AND o.culprit <> '')::boolean AS same_culprit, (o.message = i.message AND o.message <> '')::boolean AS same_message
FROM app_issues i JOIN app_issues o ON o.org_id = i.org_id AND o.app_id = i.app_id AND o.id <> i.id AND o.type = i.type
     AND ((o.culprit = i.culprit AND o.culprit <> '') OR (o.message = i.message AND o.message <> ''))
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number) AND NOT o.overflow
ORDER BY o.last_seen DESC
LIMIT 10;

-- IssueEventsOldest is an issue's kept events, oldest first, after a position.
-- name: IssueEventsOldest :many
SELECT id, occurred_at, platform, installation_hash, verified, sdk_name, sdk_version, app_version, update_id, channel, session, device, record, session_id
FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id)
  AND (sqlc.narg(after_time)::timestamptz IS NULL OR (occurred_at, id) > (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY occurred_at, id
LIMIT sqlc.arg(max_rows)::int;

-- IssueEventRecommended is the kept event of the last 7 days (else of all) that
-- shows the most: a screenshot, threads, then the most steps, then the newest.
-- name: IssueEventRecommended :many
SELECT id, occurred_at, platform, installation_hash, verified, sdk_name, sdk_version, app_version, update_id, channel, session, device, record, session_id
FROM app_error_events
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id)
ORDER BY (occurred_at > now() - interval '7 days') DESC, (record ? 'screenshot') DESC, (record ? 'threads') DESC,
         jsonb_array_length(CASE WHEN jsonb_typeof(record->'steps') = 'array' THEN record->'steps' ELSE '[]' END) DESC, occurred_at DESC
LIMIT 1;

-- MarkIssueSeen records that a member opened an issue.
-- name: MarkIssueSeen :exec
INSERT INTO app_issue_views (org_id, app_id, issue_id, identity_id)
SELECT i.org_id, i.app_id, i.id, sqlc.arg(identity_id) FROM app_issues i
WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
  AND EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = i.org_id AND m.identity_id = sqlc.arg(identity_id))
ON CONFLICT (org_id, app_id, issue_id, identity_id) DO UPDATE SET seen_at = now();

-- IssueSeenBy is the members who opened an issue, most recent first, with their names.
-- name: IssueSeenBy :many
SELECT v.identity_id, coalesce(nullif(who.display_name, ''), who.email, '')::text AS name, v.seen_at
FROM app_issue_views v JOIN app_issues i ON i.org_id = v.org_id AND i.app_id = v.app_id AND i.id = v.issue_id
LEFT JOIN auth.identities who ON who.id = v.identity_id
WHERE v.org_id = sqlc.arg(org_id) AND v.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
ORDER BY v.seen_at DESC LIMIT 20;

-- PutBuildPackages saves the packages of one app build, replacing an earlier list.
-- name: PutBuildPackages :exec
INSERT INTO app_build_packages (org_id, app_id, platform, app_version, app_build, packages)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(app_version), sqlc.arg(app_build), sqlc.arg(packages))
ON CONFLICT (org_id, app_id, platform, app_version, app_build) DO UPDATE SET packages = EXCLUDED.packages, updated_at = now();

-- BuildPackages is the packages of one app build.
-- name: BuildPackages :one
SELECT packages, updated_at FROM app_build_packages
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND app_version = sqlc.arg(app_version) AND app_build = sqlc.arg(app_build);

-- ListLogs is a page of the app's log records since since, newest first,
-- paged by after_time and after_id. The Logs query (ADR-0044) comes as a
-- JSON array of {field, value, negated}; a record is listed when no term fails.
-- name: ListLogs :many
SELECT l.id, l.occurred_at, l.session_id, l.installation_hash, l.platform, l.verified, l.sdk_name, l.sdk_version, l.app_version, l.app_build,
       l.channel, l.debug, l.device, l.screen, l.severity, l.logger, l.body, l.attributes, l.truncated, l.trace_id, l.span_id
FROM app_log_records l
WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND l.occurred_at >= sqlc.arg(since)::timestamptz
  AND (sqlc.narg(after_time)::timestamptz IS NULL OR (l.occurred_at, l.id) < (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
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
ORDER BY l.occurred_at DESC, l.id DESC
LIMIT sqlc.arg(max_rows)::int;

-- EventLogs is the log records of a kept error's session from 15 minutes
-- before it to one minute after, newest first, at most 200.
-- name: EventLogs :many
SELECT l.id, l.occurred_at, l.session_id, l.installation_hash, l.platform, l.verified, l.sdk_name, l.sdk_version, l.app_version, l.app_build,
       l.channel, l.debug, l.device, l.screen, l.severity, l.logger, l.body, l.attributes, l.truncated, l.trace_id, l.span_id
FROM app_error_events e
JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
JOIN app_log_records l ON l.org_id = e.org_id AND l.app_id = e.app_id AND l.installation_hash = e.installation_hash AND l.session_id = e.session_id
    AND l.occurred_at >= e.occurred_at - interval '15 minutes' AND l.occurred_at <= e.occurred_at + interval '1 minute'
WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number) AND e.id = sqlc.arg(event_id)
ORDER BY l.occurred_at DESC, l.id DESC
LIMIT 200;

-- TraceSpans is a trace's spans in the app, earliest first, at most max_rows.
-- name: TraceSpans :many
SELECT id, occurred_at, span_id, parent_span_id, op, description, duration_ms, status, data, screen, platform, app_version, app_build,
       channel, device, installation_hash
FROM app_spans WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND trace_id = sqlc.arg(trace_id)
ORDER BY occurred_at, id LIMIT sqlc.arg(max_rows)::int;

-- TraceErrors is a trace's kept errors with their issue numbers, earliest first, at most 100.
-- name: TraceErrors :many
SELECT e.id, e.occurred_at, e.span_id, i.number, i.type, i.message
FROM app_error_events e JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.trace_id = sqlc.arg(trace_id)
ORDER BY e.occurred_at, e.id LIMIT 100;

-- TraceLogs is a trace's log lines, earliest first, at most 200.
-- name: TraceLogs :many
SELECT l.id, l.occurred_at, l.session_id, l.installation_hash, l.platform, l.verified, l.sdk_name, l.sdk_version, l.app_version, l.app_build,
       l.channel, l.debug, l.device, l.screen, l.severity, l.logger, l.body, l.attributes, l.truncated, l.trace_id, l.span_id
FROM app_log_records l WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND l.trace_id = sqlc.arg(trace_id)
ORDER BY l.occurred_at, l.id LIMIT 200;

-- MetricNames are the custom metric names an app sent in the last 30 days, newest first, with their type and unit.
-- name: MetricNames :many
SELECT name, type, unit, max(occurred_at)::timestamptz AS last_seen FROM app_metrics
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND occurred_at >= now() - interval '30 days'
GROUP BY name, type, unit ORDER BY last_seen DESC, name LIMIT 200;
