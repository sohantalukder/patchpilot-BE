-- The worker's app monitoring jobs (ADR-0036 §14, §17, §18, §27). Each runs
-- in one organization's tenant transaction, except the two that find which
-- organizations have work.

-- name: InboxOrgs :many
SELECT DISTINCT org_id FROM app_error_inbox WHERE held_until IS NULL OR held_until <= now() LIMIT sqlc.arg(max_orgs)::int;

-- ClaimInbox takes the organization's oldest waiting errors; a second worker skips them.
-- name: ClaimInbox :many
SELECT app_id, id, retention_days, received_at, occurred_at, installation_hash, session_id, platform, verified,
       sdk_name, sdk_version, session, device, record
FROM app_error_inbox WHERE org_id = sqlc.arg(org_id) AND (held_until IS NULL OR held_until <= now())
ORDER BY received_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED;

-- name: DeleteInboxRow :exec
DELETE FROM app_error_inbox WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- IssueHashes is what each of an error's hashes points at.
-- name: IssueHashes :many
SELECT h.hash, h.issue_id, i.unsymbolicated
FROM app_issue_hashes h JOIN app_issues i ON i.org_id = h.org_id AND i.app_id = h.app_id AND i.id = h.issue_id
WHERE h.org_id = sqlc.arg(org_id) AND h.app_id = sqlc.arg(app_id) AND h.hash = ANY (sqlc.arg(hashes)::text[]);

-- name: AddIssueHash :exec
INSERT INTO app_issue_hashes (org_id, app_id, hash, kind, issue_id)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(hash), sqlc.arg(kind), sqlc.arg(issue_id)) ON CONFLICT DO NOTHING;

-- NewIssuesThisHour counts the app's issues opened since the hour began, for the cap on new issues.
-- name: NewIssuesThisHour :one
SELECT count(*) FROM app_issues
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND NOT overflow AND created_at >= date_trunc('hour', now());

-- name: CreateIssue :one
INSERT INTO app_issues (org_id, app_id, id, number, type, message, culprit, language, mechanism, handled, platforms,
                        unsymbolicated, overflow, first_seen, last_seen, first_app_version, last_app_version, first_update_id, last_update_id, priority)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(id),
        (SELECT coalesce(max(number), 0) + 1 FROM app_issues WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)),
        sqlc.arg(type), sqlc.arg(message), sqlc.arg(culprit), sqlc.arg(language), sqlc.arg(mechanism), sqlc.arg(handled),
        ARRAY[sqlc.arg(platform)::text], sqlc.arg(unsymbolicated), sqlc.arg(overflow), sqlc.arg(seen), sqlc.arg(seen),
        sqlc.arg(app_version), sqlc.arg(app_version), sqlc.narg(update_id), sqlc.narg(update_id),
        CASE WHEN sqlc.arg(overflow)::boolean OR sqlc.arg(type)::text = 'PatchPilotTestError' THEN 'low'
             WHEN sqlc.arg(mechanism)::text = 'performance' OR sqlc.arg(level)::text = 'warning' THEN 'medium'
             WHEN sqlc.arg(level)::text IN ('debug', 'info') THEN 'low' ELSE 'high' END)
RETURNING number;

-- name: OverflowIssue :one
SELECT id FROM app_issues WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND overflow;

-- AddIssueEvent counts one error on its issue. A resolved issue comes back as
-- unresolved and regressed; an ignored one stays ignored.
-- name: AddIssueEvent :one
UPDATE app_issues SET
    events = events + 1,
    verified_events = verified_events + sqlc.arg(verified)::int,
    last_seen = greatest(last_seen, sqlc.arg(seen)),
    last_app_version = CASE WHEN sqlc.arg(seen) >= last_seen THEN sqlc.arg(app_version) ELSE last_app_version END,
    last_update_id = CASE WHEN sqlc.arg(seen) >= last_seen THEN sqlc.narg(update_id) ELSE last_update_id END,
    platforms = CASE WHEN sqlc.arg(platform)::text = ANY (platforms) THEN platforms ELSE platforms || sqlc.arg(platform)::text END,
    unsymbolicated = unsymbolicated AND NOT sqlc.arg(clear_mark)::boolean,
    regressed_at = CASE WHEN c.regress THEN now() ELSE regressed_at END,
    resolved_at = CASE WHEN c.regress THEN NULL ELSE resolved_at END,
    resolved_version = CASE WHEN c.regress THEN NULL ELSE resolved_version END,
    ignore_events_left = CASE WHEN c.unignore THEN NULL WHEN state = 'ignored' THEN ignore_events_left - 1 ELSE ignore_events_left END,
    ignore_until = CASE WHEN c.unignore THEN NULL ELSE ignore_until END,
    ignore_until_escalating = ignore_until_escalating AND NOT c.unignore,
    state = CASE WHEN c.regress OR c.unignore THEN 'unresolved' ELSE state END,
    updated_at = now()
FROM (SELECT
        coalesce(x.state = 'resolved' AND (x.resolved_version IS NULL
            OR app_version_key(sqlc.arg(app_version)::text) > app_version_key(x.resolved_version)), false) AS regress,
        coalesce(x.state = 'ignored' AND (x.ignore_until <= now() OR x.ignore_events_left <= 1
            OR (x.ignore_until_escalating AND issue_substatus(x.org_id, x.app_id, x.id, x.first_seen, x.regressed_at) = 'escalating')), false) AS unignore
      FROM app_issues x WHERE x.org_id = sqlc.arg(org_id) AND x.app_id = sqlc.arg(app_id) AND x.id = sqlc.arg(id)) c
WHERE app_issues.org_id = sqlc.arg(org_id) AND app_issues.app_id = sqlc.arg(app_id) AND app_issues.id = sqlc.arg(id)
RETURNING number, type;

-- AddIssueHour counts the error in its hour and returns how many events of
-- the hour were already kept, for sampling.
-- name: AddIssueHour :one
INSERT INTO app_issue_hours (org_id, app_id, issue_id, hour, events, verified, kept)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(issue_id), sqlc.arg(hour), 1, sqlc.arg(verified)::int, 0)
ON CONFLICT (org_id, app_id, issue_id, hour) DO UPDATE SET events = app_issue_hours.events + 1, verified = app_issue_hours.verified + excluded.verified
RETURNING kept;

-- name: KeepIssueHour :exec
UPDATE app_issue_hours SET kept = kept + 1
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND issue_id = sqlc.arg(issue_id) AND hour = sqlc.arg(hour);

-- name: AddIssueInstallation :exec
INSERT INTO app_issue_installations (org_id, app_id, day, issue_id, installation_hash, verified)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(day), sqlc.arg(issue_id), sqlc.arg(installation_hash), sqlc.arg(verified))
ON CONFLICT DO NOTHING;

-- name: InsertErrorEvent :exec
INSERT INTO app_error_events (org_id, app_id, retention_days, day, id, issue_id, occurred_at, received_at, installation_hash, session_id,
                              platform, verified, sdk_name, sdk_version, app_version, update_id, channel, os_version, session, device, record,
                              trace_id, span_id)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(retention_days), sqlc.arg(day), sqlc.arg(id), sqlc.arg(issue_id), sqlc.arg(occurred_at),
        sqlc.arg(received_at), sqlc.arg(installation_hash), sqlc.arg(session_id), sqlc.arg(platform), sqlc.arg(verified), sqlc.arg(sdk_name),
        sqlc.arg(sdk_version), sqlc.arg(app_version), sqlc.narg(update_id), sqlc.narg(channel), sqlc.narg(os_version), sqlc.arg(session),
        sqlc.arg(device), sqlc.arg(record), sqlc.arg(record)::jsonb #>> '{trace,traceId}', sqlc.arg(record)::jsonb #>> '{trace,spanId}');

-- name: EmitIssueCreated :exec
SELECT monitor_issue_created(sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(issue_id)::uuid, sqlc.arg(number)::int, sqlc.arg(type)::text, sqlc.arg(platform)::text);

-- name: DeletionOrgs :many
SELECT DISTINCT org_id FROM monitor_deletions LIMIT sqlc.arg(max_orgs)::int;

-- name: PendingDeletions :many
SELECT app_id, installation_hash FROM monitor_deletions WHERE org_id = sqlc.arg(org_id)
ORDER BY requested_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED;

-- The Delete* queries remove one installation's stored logs, spans, sessions, kept
-- events and waiting errors, then its request. Issue counts stay.
-- name: DeleteInstallationLogs :exec
DELETE FROM app_log_records WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationSpans :exec
DELETE FROM app_spans WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationFeedback :exec
DELETE FROM app_feedback WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- OldFeedbackOrgs are the organizations with feedback past 90 days (ADR-0057 §3).
-- name: OldFeedbackOrgs :many
SELECT DISTINCT org_id FROM app_feedback WHERE occurred_at < now() - interval '90 days';

-- name: DeleteOldFeedback :execrows
DELETE FROM app_feedback WHERE org_id = sqlc.arg(org_id) AND occurred_at < now() - interval '90 days';

-- name: DeleteInstallationProfiles :exec
DELETE FROM app_profiles WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationMetrics :exec
DELETE FROM app_metrics WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationSessions :exec
DELETE FROM app_sessions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationEvents :exec
DELETE FROM app_error_events WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteInstallationInbox :exec
DELETE FROM app_error_inbox WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: DeleteDeletionRequest :exec
DELETE FROM monitor_deletions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- name: PruneIssueHours :execrows
DELETE FROM app_issue_hours WHERE org_id = sqlc.arg(org_id) AND hour < sqlc.arg(before);

-- name: IssueHourOrgs :many
SELECT DISTINCT org_id FROM app_issues;

-- HoldInboxRow keeps an error waiting for its source map until until.
-- name: HoldInboxRow :exec
UPDATE app_error_inbox SET held_until = sqlc.arg(until)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- BundleFirstSeen is when a session first reported the bundle digest; null if none did.
-- name: BundleFirstSeen :one
SELECT min(started_at)::timestamptz FROM app_sessions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND bundle_digest = sqlc.arg(bundle_digest);

-- ReadySymbolFile is the ready symbol file of a kind for a debug ID, if any.
-- name: ReadySymbolFile :one
SELECT id FROM symbol_files
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND kind = sqlc.arg(kind) AND debug_id = sqlc.arg(debug_id) AND status = 'ready';

-- name: SymbolFileToProcess :one
SELECT app_id, kind, debug_id, map_sha256, size_bytes FROM symbol_files
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'processing';

-- name: FinishSymbolFile :exec
UPDATE symbol_files SET status = sqlc.arg(status), reject_reason = sqlc.narg(reject_reason),
       ready_at = CASE WHEN sqlc.arg(status)::text = 'ready' THEN now() END
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'processing';

-- SymbolKeys names an app's symbol file uploads (all apps when app_id is null), for purges.
-- name: SymbolKeys :many
SELECT app_id, id, kind, debug_id FROM symbol_files
WHERE org_id = sqlc.arg(org_id) AND (sqlc.narg(app_id)::uuid IS NULL OR app_id = sqlc.narg(app_id)::uuid);


-- AttachmentOrgs are the organizations with screenshots to store or attachments to delete.
-- Uploaded OS reports wait for the inbox worker instead.
-- name: AttachmentOrgs :many
SELECT DISTINCT org_id FROM app_attachments
WHERE state = 'purging' OR (state = 'uploaded' AND kind IN ('screenshot', 'frames', 'file', 'replay')) LIMIT sqlc.arg(max_orgs)::int;

-- ClaimAttachments takes uploaded screenshots to store and purged ones to delete; a second worker skips them.
-- name: ClaimAttachments :many
SELECT app_id, id, kind, state, width, height, frame_sizes, raw, content_type FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND (state = 'purging' OR (state = 'uploaded' AND kind IN ('screenshot', 'frames', 'file', 'replay')))
ORDER BY created_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED;

-- name: FinishAttachment :exec
UPDATE app_attachments SET state = sqlc.arg(state), raw = NULL, size_bytes = sqlc.arg(size_bytes),
       reject_reason = sqlc.narg(reject_reason), ready_at = CASE WHEN sqlc.arg(state)::text = 'ready' THEN now() END
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND state = 'uploaded';

-- name: DeleteAttachment :exec
DELETE FROM app_attachments WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND state = 'purging';

-- PurgeErrorAttachments marks the screenshot of an error the worker didn't keep for deletion.
-- name: PurgeErrorAttachments :exec
UPDATE app_attachments SET state = 'purging', raw = NULL
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND error_id = sqlc.arg(error_id);

-- name: PurgeInstallationAttachments :exec
UPDATE app_attachments SET state = 'purging', raw = NULL
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND installation_hash = sqlc.arg(installation_hash);

-- ExpiredAttachmentOrgs are the organizations with screenshots past 14 days or slots past their 7.
-- name: ExpiredAttachmentOrgs :many
SELECT DISTINCT org_id FROM app_attachments
WHERE state <> 'purging' AND (created_at < now() - interval '14 days' OR (state = 'expected' AND expires_at < now()));

-- name: PurgeExpiredAttachments :execrows
UPDATE app_attachments SET state = 'purging', raw = NULL
WHERE org_id = sqlc.arg(org_id) AND state <> 'purging'
  AND (created_at < now() - interval '14 days' OR (state = 'expected' AND expires_at < now()));

-- AttachmentKeys names an app's screenshots (all apps when app_id is null), for purges.
-- name: AttachmentKeys :many
SELECT app_id, id, kind FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND (sqlc.narg(app_id)::uuid IS NULL OR app_id = sqlc.narg(app_id)::uuid);

-- ErrorReport is the OS report slot of an error in the inbox (monitor-v1 "Exit records"); raw is null until it is uploaded.
-- name: ErrorReport :one
SELECT state, raw FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND error_id = sqlc.arg(error_id)
  AND kind IN ('anr', 'tombstone');

-- DeleteReport drops an OS report once its error was grouped; a report is never kept.
-- name: DeleteReport :exec
DELETE FROM app_attachments WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND kind IN ('anr', 'tombstone');

-- GroupingRules is an app's grouping rules text, empty when it has none.
-- name: GroupingRules :one
SELECT coalesce((SELECT grouping_rules FROM app_monitoring_settings WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)), '')::text;

-- AutoAssignRules are an app's resolved ownership rules when it assigns new issues by them (ADR-0052 §4).
-- name: AutoAssignRules :one
SELECT ownership_owners FROM app_monitoring_settings
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND auto_assign;

-- name: IssueAutoAssign :one
SELECT issue_auto_assign(sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(issue_id)::uuid, sqlc.arg(identity_id)::uuid)::boolean;
