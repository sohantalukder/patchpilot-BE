-- customer-api: monitors and Slack channels (ADR-0048).

-- name: ListMonitors :many
SELECT m.id, m.name, m.kind, m.spec, m.email_to, m.webhook_ids, m.slack_ids, m.pause_deployments, m.quiet_minutes, m.muted,
       m.level, m.level_since, m.version, m.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name,
       (SELECT max(f.created_at) FROM app_monitor_firings f
        WHERE f.org_id = m.org_id AND f.app_id = m.app_id AND f.monitor_id = m.id)::timestamptz AS last_fired_at
FROM app_monitors m LEFT JOIN auth.identities u ON u.id = m.updated_by
WHERE m.org_id = sqlc.arg(org_id) AND m.app_id = sqlc.arg(app_id)
ORDER BY m.name, m.id;

-- name: GetMonitor :one
SELECT m.id, m.name, m.kind, m.spec, m.email_to, m.webhook_ids, m.slack_ids, m.pause_deployments, m.quiet_minutes, m.muted,
       m.level, m.level_since, m.version, m.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name,
       (SELECT max(f.created_at) FROM app_monitor_firings f
        WHERE f.org_id = m.org_id AND f.app_id = m.app_id AND f.monitor_id = m.id)::timestamptz AS last_fired_at
FROM app_monitors m LEFT JOIN auth.identities u ON u.id = m.updated_by
WHERE m.org_id = sqlc.arg(org_id) AND m.app_id = sqlc.arg(app_id) AND m.id = sqlc.arg(id);

-- name: CountMonitors :one
SELECT count(*)::int FROM app_monitors WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- name: AddMonitor :one
INSERT INTO app_monitors (org_id, app_id, name, kind, spec, email_to, webhook_ids, slack_ids, pause_deployments, quiet_minutes, muted,
                          created_by, updated_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(name), sqlc.arg(kind), sqlc.arg(spec), sqlc.arg(email_to)::uuid[],
        sqlc.arg(webhook_ids)::uuid[], sqlc.arg(slack_ids)::uuid[], sqlc.arg(pause_deployments), sqlc.arg(quiet_minutes), sqlc.arg(muted),
        sqlc.arg(actor), sqlc.arg(actor))
RETURNING id, version, level, level_since, updated_at;

-- UpdateMonitor saves a monitor only at the version the editor read; no row means it changed or doesn't exist.
-- Issue monitors then look only at what happens after the save.
-- name: UpdateMonitor :one
UPDATE app_monitors SET name = sqlc.arg(name), spec = sqlc.arg(spec), email_to = sqlc.arg(email_to)::uuid[],
       webhook_ids = sqlc.arg(webhook_ids)::uuid[], slack_ids = sqlc.arg(slack_ids)::uuid[], pause_deployments = sqlc.arg(pause_deployments),
       quiet_minutes = sqlc.arg(quiet_minutes), muted = sqlc.arg(muted), checked_at = now(), version = version + 1,
       updated_by = sqlc.arg(actor), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND version = sqlc.arg(version)
  AND kind = sqlc.arg(kind)
RETURNING version, level, level_since, updated_at;

-- name: DeleteMonitor :execrows
DELETE FROM app_monitors WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- ListMonitorFirings pages an app's firings, newest first by (created_at, id), all monitors or one.
-- name: ListMonitorFirings :many
SELECT f.id, f.monitor_id, m.name AS monitor_name, m.kind, f.level, f.reason, f.value, f.issue_number, f.issue_type,
       f.sent, f.quiet, f.paused, f.created_at
FROM app_monitor_firings f JOIN app_monitors m ON m.org_id = f.org_id AND m.app_id = f.app_id AND m.id = f.monitor_id
WHERE f.org_id = sqlc.arg(org_id) AND f.app_id = sqlc.arg(app_id)
  AND (sqlc.narg(monitor_id)::uuid IS NULL OR f.monitor_id = sqlc.narg(monitor_id)::uuid)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (f.created_at, f.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY f.created_at DESC, f.id DESC
LIMIT sqlc.arg(max_rows);

-- MonitorMembers are the members a monitor may email, by shown name.
-- name: MonitorMembers :many
SELECT m.identity_id, m.role, i.email, coalesce(nullif(i.display_name, ''), i.email)::text AS name
FROM memberships m JOIN auth.identities i ON i.id = m.identity_id
WHERE m.org_id = sqlc.arg(org_id)
ORDER BY lower(coalesce(nullif(i.display_name, ''), i.email)), m.identity_id
LIMIT 1000;

-- name: MonitorWebhookEndpoints :many
SELECT id, url FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id) ORDER BY created_at, id;

-- name: ListSlackChannels :many
SELECT id, name, created_at FROM slack_channels WHERE org_id = sqlc.arg(org_id) ORDER BY lower(name), id;

-- name: CountSlackChannels :one
SELECT count(*)::int FROM slack_channels WHERE org_id = sqlc.arg(org_id);

-- name: AddSlackChannel :one
INSERT INTO slack_channels (org_id, id, name, url_sealed, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(id), sqlc.arg(name), sqlc.arg(url_sealed), sqlc.arg(created_by))
RETURNING created_at;

-- name: DeleteSlackChannel :execrows
DELETE FROM slack_channels WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);
