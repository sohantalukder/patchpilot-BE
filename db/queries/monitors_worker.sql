-- The worker's monitor jobs (ADR-0048). MonitorOrgs and the Slack sends use
-- the worker's cross-tenant policies; the rest runs in one organization's
-- tenant context.

-- name: MonitorOrgs :many
SELECT DISTINCT org_id FROM app_monitors WHERE NOT muted LIMIT sqlc.arg(max_orgs)::int;

-- DueMonitors are the organization's unmuted monitors of apps whose monitoring is on.
-- name: DueMonitors :many
SELECT m.app_id, m.id, m.name, m.kind, m.spec, m.email_to, m.webhook_ids, m.slack_ids, m.pause_deployments, m.quiet_minutes,
       m.level, m.checked_at
FROM app_monitors m
JOIN app_monitoring_settings s ON s.org_id = m.org_id AND s.app_id = m.app_id AND s.monitoring = 'on'
WHERE m.org_id = sqlc.arg(org_id) AND NOT m.muted
ORDER BY m.app_id, m.id;

-- IssueMatches are the app's issues that meet one of an issue monitor's
-- triggers since it last looked, pass its filters and are outside their
-- quiet period, with the first trigger each meets. updated_at moves with
-- every event the inbox counts, whenever the error happened on the device.
-- Ignored and resolved issues never match.
-- name: IssueMatches :many
SELECT id, number, type, platform, reason FROM (
    SELECT i.id, i.number, i.type, i.platforms[1]::text AS platform, i.last_seen,
           CASE
               WHEN 'new' = ANY (sqlc.arg(triggers)::text[]) AND i.created_at > sqlc.arg(since) AND NOT i.overflow THEN 'new'
               WHEN 'regressed' = ANY (sqlc.arg(triggers)::text[]) AND i.regressed_at > sqlc.arg(since) THEN 'regressed'
               WHEN 'escalating' = ANY (sqlc.arg(triggers)::text[]) AND i.updated_at > sqlc.arg(since)
                    AND issue_substatus(i.org_id, i.app_id, i.id, i.first_seen, i.regressed_at) = 'escalating' THEN 'escalating'
               WHEN 'frequency' = ANY (sqlc.arg(triggers)::text[]) AND i.updated_at > sqlc.arg(since)
                    AND (SELECT coalesce(sum(h.events), 0) FROM app_issue_hours h
                         WHERE h.org_id = i.org_id AND h.app_id = i.app_id AND h.issue_id = i.id
                           AND h.hour > date_trunc('hour', now()) - make_interval(hours => sqlc.arg(event_hours)::int)) >= sqlc.arg(event_count)::bigint
                    THEN 'frequency'
               WHEN 'users' = ANY (sqlc.arg(triggers)::text[]) AND i.updated_at > sqlc.arg(since)
                    AND (SELECT count(DISTINCT n.installation_hash) FROM app_issue_installations n
                         WHERE n.org_id = i.org_id AND n.app_id = i.app_id AND n.issue_id = i.id
                           AND n.day > current_date - sqlc.arg(user_days)::int) >= sqlc.arg(user_count)::bigint
                    THEN 'users'
           END::text AS reason
    FROM app_issues i
    WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.state = 'unresolved'
      AND i.updated_at > sqlc.arg(since)
      AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR i.priority = ANY (sqlc.arg(priorities)::text[]))
      AND (sqlc.arg(platform)::text = '' OR sqlc.arg(platform)::text = ANY (i.platforms))
      AND NOT (sqlc.arg(unhandled_only)::boolean AND i.handled)
      AND NOT EXISTS (SELECT 1 FROM app_monitor_issue_sends s
                      WHERE s.org_id = i.org_id AND s.app_id = i.app_id AND s.monitor_id = sqlc.arg(monitor_id) AND s.issue_id = i.id
                        AND s.sent_at > now() - make_interval(mins => sqlc.arg(quiet_minutes)::int))
) x
WHERE reason IS NOT NULL
ORDER BY last_seen DESC
LIMIT 20;

-- name: MarkIssueSent :exec
INSERT INTO app_monitor_issue_sends (org_id, app_id, monitor_id, issue_id, sent_at)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(monitor_id), sqlc.arg(issue_id), now())
ON CONFLICT (org_id, app_id, monitor_id, issue_id) DO UPDATE SET sent_at = excluded.sent_at;

-- name: SetMonitorChecked :exec
UPDATE app_monitors SET checked_at = sqlc.arg(at)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: SetMonitorLevel :exec
UPDATE app_monitors SET level = sqlc.arg(level), level_since = now(), checked_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- LastFiringAt is when a monitor last sent a firing at a level, for its quiet period.
-- name: LastFiringAt :one
SELECT max(created_at)::timestamptz FROM app_monitor_firings
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND monitor_id = sqlc.arg(monitor_id) AND level = sqlc.arg(level) AND NOT quiet;

-- name: AddMonitorFiring :exec
INSERT INTO app_monitor_firings (org_id, app_id, monitor_id, level, reason, value, issue_number, issue_type, sent, quiet, paused)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(monitor_id), sqlc.arg(level), sqlc.arg(reason), sqlc.narg(value),
        sqlc.narg(issue_number), sqlc.narg(issue_type), sqlc.arg(sent), sqlc.arg(quiet), sqlc.arg(paused));

-- name: FireMonitor :one
SELECT monitor_fire(sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(data)::jsonb, sqlc.arg(email_to)::uuid[],
                    sqlc.arg(webhook_ids)::uuid[], sqlc.arg(slack_ids)::uuid[])::int AS sent;

-- name: PauseForMonitor :one
SELECT monitor_pause(sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(channel)::text, sqlc.arg(platform)::text,
                     sqlc.arg(request_id)::text)::jsonb AS paused;

-- name: DeleteOldMonitorFirings :execrows
DELETE FROM app_monitor_firings WHERE (org_id, app_id, id) IN (
    SELECT f.org_id, f.app_id, f.id FROM app_monitor_firings f
    WHERE f.org_id = sqlc.arg(org_id) AND f.created_at < now() - interval '90 days' LIMIT 1000);

-- name: DeleteOldIssueSends :execrows
DELETE FROM app_monitor_issue_sends WHERE (org_id, app_id, monitor_id, issue_id) IN (
    SELECT s.org_id, s.app_id, s.monitor_id, s.issue_id FROM app_monitor_issue_sends s
    WHERE s.org_id = sqlc.arg(org_id) AND s.sent_at < now() - interval '8 days' LIMIT 1000);

-- ClaimSlackDeliveries claims due Slack sends and leases them until next_attempt_at, like webhook deliveries.
-- name: ClaimSlackDeliveries :many
UPDATE slack_deliveries d
SET state = 'sending', attempts = d.attempts + 1, next_attempt_at = now() + make_interval(secs => sqlc.arg(lease_seconds)::int)
WHERE d.id IN (
    SELECT s.id FROM slack_deliveries s
    WHERE s.state IN ('pending', 'sending') AND s.next_attempt_at <= now()
    ORDER BY s.next_attempt_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED)
RETURNING d.id, d.org_id, d.attempts;

-- name: GetSlackSend :one
SELECT c.id AS channel_id, c.url_sealed, ev.type, ev.data
FROM slack_deliveries d
JOIN slack_channels c ON c.org_id = d.org_id AND c.id = d.channel_id
JOIN webhook_events ev ON ev.org_id = d.org_id AND ev.id = d.event_id
WHERE d.id = sqlc.arg(id);

-- name: RecordSlackAttempt :exec
UPDATE slack_deliveries
SET state = sqlc.arg(state), next_attempt_at = sqlc.arg(next_attempt_at), last_attempt_at = now(), error = sqlc.narg(error)
WHERE id = sqlc.arg(id) AND state = 'sending';

-- name: MonitorNow :one
SELECT now()::timestamptz AS now;
