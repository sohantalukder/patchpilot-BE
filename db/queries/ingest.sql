-- ingest-api (ADR-0036). Every query runs in a transaction scoped to the
-- organization the request names (db.InTenantTx); on this path RLS only keeps
-- a write inside that tenant, because the tenant comes from an unauthenticated body.

-- AppLive reports whether the app exists on the platform and isn't being deleted.
-- name: AppLive :one
SELECT EXISTS (
    SELECT 1 FROM app_platforms p JOIN apps a ON a.org_id = p.org_id AND a.id = p.app_id
    WHERE p.org_id = sqlc.arg(org_id) AND p.app_id = sqlc.arg(app_id) AND p.platform = sqlc.arg(platform) AND a.delete_after IS NULL
);

-- AppNotDeleted reports whether the app exists and isn't being deleted, on any platform.
-- name: AppNotDeleted :one
SELECT EXISTS (SELECT 1 FROM apps WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id) AND delete_after IS NULL);

-- name: MonitoringSettings :one
SELECT s.monitoring, s.capture_screenshot, s.capture_video, s.capture_taps, s.trace_sample_rate, s.replay_sample_rate, s.profile_sample_rate, s.launch_crash_wait_ms, s.scrub_rules,
       coalesce((SELECT a.record_country FROM apps a WHERE a.org_id = s.org_id AND a.id = s.app_id), false)::boolean AS record_country
FROM app_monitoring_settings s WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id);

-- MarkSDKSeen notes for the Setup screen that the app's SDK called config, at most once an hour.
-- name: MarkSDKSeen :exec
UPDATE app_monitoring_settings SET sdk_seen_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND (sdk_seen_at IS NULL OR sdk_seen_at < now() - interval '1 hour');

-- MarkTestError notes for the Setup screen that a test error (sendTestError) was accepted.
-- name: MarkTestError :exec
UPDATE app_monitoring_settings SET test_error_at = now() WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- name: MonitoringStops :many
SELECT dimension, value, monitoring FROM app_monitoring_stops WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- OrgPlan is the organization's subscription and its plan; no row means the free plan.
-- name: OrgPlan :one
SELECT s.status, s.past_due_since, p.code, p.retention_days
FROM subscriptions s JOIN plans p ON p.id = s.plan_id WHERE s.org_id = sqlc.arg(org_id);

-- name: FreePlanRetention :one
SELECT retention_days FROM plans WHERE code = 'free' ORDER BY version DESC LIMIT 1;

-- AcceptedToday is what the app's daily cap has used on day.
-- name: AcceptedToday :one
SELECT coalesce(sum(n), 0)::bigint FROM monitor_ingest_daily
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND day = sqlc.arg(day)
  AND kind IN ('log', 'error', 'session', 'span') AND outcome = 'accepted';

-- ClaimIDs records the IDs that arrived on day and returns those not seen in
-- the last three days, today's included. A repeated ID is returned once.
-- name: ClaimIDs :many
INSERT INTO monitor_record_ids (org_id, app_id, day, id)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(day)::date, x
FROM unnest(sqlc.arg(ids)::uuid[]) AS x
WHERE NOT EXISTS (
    SELECT 1 FROM monitor_record_ids r
    WHERE r.org_id = sqlc.arg(org_id)::uuid AND r.app_id = sqlc.arg(app_id)::uuid
      AND r.day >= sqlc.arg(day)::date - 2 AND r.day < sqlc.arg(day)::date AND r.id = x
)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: InsertLogs :exec
INSERT INTO app_log_records (org_id, app_id, retention_days, day, id, occurred_at, installation_hash, session_id, platform, verified,
                             sdk_name, sdk_version, app_version, app_build, update_id, bundle_digest, dart_build_id, channel, debug,
                             device, screen, severity, logger, body, attributes, truncated, trace_id, span_id)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(retention_days)::smallint, sqlc.arg(day)::date, x.id, x.occurred_at,
       sqlc.arg(installation_hash)::bytea, x.session_id, sqlc.arg(platform)::text, sqlc.arg(verified)::boolean,
       sqlc.arg(sdk_name)::text, sqlc.arg(sdk_version)::text, x.app_version, x.app_build, x.update_id, x.bundle_digest, x.dart_build_id,
       x.channel, x.debug, sqlc.arg(device)::jsonb, x.screen, x.severity, x.logger, x.body, x.attributes, x.truncated, x.trace_id, x.span_id
FROM jsonb_to_recordset(sqlc.arg(records)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, app_version text, app_build text,
     update_id uuid, bundle_digest text, dart_build_id text, channel text, debug boolean, screen text, severity text, logger text,
     body text, attributes jsonb, truncated boolean, trace_id text, span_id text);

-- name: InsertSpans :exec
INSERT INTO app_spans (org_id, app_id, retention_days, day, id, occurred_at, installation_hash, session_id, platform, verified,
                       sdk_name, sdk_version, app_version, app_build, channel, device, screen, trace_id, span_id, parent_span_id,
                       op, description, duration_ms, status, data)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(retention_days)::smallint, sqlc.arg(day)::date, x.id, x.occurred_at,
       sqlc.arg(installation_hash)::bytea, x.session_id, sqlc.arg(platform)::text, sqlc.arg(verified)::boolean,
       sqlc.arg(sdk_name)::text, sqlc.arg(sdk_version)::text, x.app_version, x.app_build, x.channel, sqlc.arg(device)::jsonb, x.screen,
       x.trace_id, x.span_id, x.parent_span_id, x.op, x.description, x.duration_ms, x.status, x.data
FROM jsonb_to_recordset(sqlc.arg(records)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, app_version text, app_build text,
     channel text, screen text, trace_id text, span_id text, parent_span_id text, op text, description text, duration_ms integer,
     status text, data jsonb);

-- name: InsertMetrics :exec
INSERT INTO app_metrics (org_id, app_id, retention_days, day, id, occurred_at, installation_hash, session_id, platform, verified,
                         app_version, app_build, channel, device, name, type, value, unit, tags)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(retention_days)::smallint, sqlc.arg(day)::date, x.id, x.occurred_at,
       sqlc.arg(installation_hash)::bytea, x.session_id, sqlc.arg(platform)::text, sqlc.arg(verified)::boolean,
       x.app_version, x.app_build, x.channel, sqlc.arg(device)::jsonb, x.name, x.type, x.value, x.unit, x.tags
FROM jsonb_to_recordset(sqlc.arg(records)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, app_version text, app_build text,
     channel text, name text, type text, value double precision, unit text, tags jsonb);

-- name: InsertProfiles :exec
INSERT INTO app_profiles (org_id, app_id, retention_days, day, id, occurred_at, installation_hash, session_id, platform,
                          app_version, app_build, channel, trace_id, screen, duration_ms, profile)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(retention_days)::smallint, sqlc.arg(day)::date, x.id, x.occurred_at,
       sqlc.arg(installation_hash)::bytea, x.session_id, sqlc.arg(platform)::text, x.app_version, x.app_build, x.channel, x.trace_id, x.screen,
       x.duration_ms, x.profile
FROM jsonb_to_recordset(sqlc.arg(records)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, app_version text, app_build text,
     channel text, trace_id text, screen text, duration_ms integer, profile jsonb);

-- name: InsertFeedback :exec
INSERT INTO app_feedback (org_id, app_id, id, occurred_at, installation_hash, session_id, platform, app_version, app_build, channel,
                          message, name, email, error_id)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, x.id, x.occurred_at, sqlc.arg(installation_hash)::bytea, x.session_id,
       sqlc.arg(platform)::text, x.app_version, x.app_build, x.channel, x.message, x.name, x.email, x.error_id
FROM jsonb_to_recordset(sqlc.arg(records)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, app_version text, app_build text,
     channel text, message text, name text, email text, error_id uuid)
ON CONFLICT DO NOTHING;

-- UpsertSessions stores one row per session; a status only moves up
-- (started, ok, abnormal, crashed) and the longest duration wins.
-- name: UpsertSessions :exec
INSERT INTO app_sessions (org_id, app_id, started_day, id, started_at, installation_hash, platform, verified, foreground,
                          app_version, app_build, update_id, bundle_digest, dart_build_id, channel, debug, status, duration_ms)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, x.started_day, x.id, x.started_at, sqlc.arg(installation_hash)::bytea,
       sqlc.arg(platform)::text, sqlc.arg(verified)::boolean, x.foreground, x.app_version, x.app_build, x.update_id, x.bundle_digest,
       x.dart_build_id, x.channel, x.debug, x.status, x.duration_ms
FROM jsonb_to_recordset(sqlc.arg(sessions)::jsonb) AS x(started_day date, id uuid, started_at timestamptz, foreground boolean,
     app_version text, app_build text, update_id uuid, bundle_digest text, dart_build_id text, channel text, debug boolean,
     status text, duration_ms bigint)
ON CONFLICT (org_id, app_id, started_day, id) DO UPDATE SET
    status = CASE WHEN array_position(ARRAY['started', 'ok', 'abnormal', 'crashed'], EXCLUDED.status)
                     > array_position(ARRAY['started', 'ok', 'abnormal', 'crashed'], app_sessions.status)
                  THEN EXCLUDED.status ELSE app_sessions.status END,
    duration_ms = GREATEST(app_sessions.duration_ms, EXCLUDED.duration_ms),
    verified = app_sessions.verified OR EXCLUDED.verified,
    updated_at = now();

-- MarkSessionsErrored marks the sessions an accepted error belongs to (ADR-0049 §1);
-- a session whose row doesn't exist yet is skipped.
-- name: MarkSessionsErrored :exec
UPDATE app_sessions s SET errored = true, updated_at = now()
FROM jsonb_to_recordset(sqlc.arg(sessions)::jsonb) AS x(started_day date, id uuid)
WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id) AND s.started_day = x.started_day AND s.id = x.id AND NOT s.errored;

-- MarkReleaseDays queues the days a batch's sessions started on for the release health recompute (ADR-0049 §4).
-- Callers pass the days sorted, so concurrent batches lock rows in the same order.
-- name: MarkReleaseDays :exec
INSERT INTO app_release_dirty_days (org_id, app_id, day)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, d FROM unnest(sqlc.arg(days)::date[]) AS d
ON CONFLICT DO NOTHING;

-- name: InsertErrors :exec
INSERT INTO app_error_inbox (org_id, app_id, id, retention_days, occurred_at, installation_hash, session_id, platform, verified,
                             sdk_name, sdk_version, session, device, record)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, x.id, sqlc.arg(retention_days)::smallint, x.occurred_at,
       sqlc.arg(installation_hash)::bytea, x.session_id, sqlc.arg(platform)::text, sqlc.arg(verified)::boolean,
       sqlc.arg(sdk_name)::text, sqlc.arg(sdk_version)::text, x.session, sqlc.arg(device)::jsonb, x.record
FROM jsonb_to_recordset(sqlc.arg(errors)::jsonb) AS x(id uuid, occurred_at timestamptz, session_id uuid, session jsonb, record jsonb);

-- AddCounts adds to the app's daily counts. Callers pass keys in a fixed
-- order so concurrent batches lock rows in the same order.
-- name: AddCounts :exec
INSERT INTO monitor_ingest_daily (org_id, app_id, day, kind, outcome, n)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, sqlc.arg(day)::date, x.kind, x.outcome, x.n
FROM jsonb_to_recordset(sqlc.arg(counts)::jsonb) AS x(kind text, outcome text, n bigint)
ON CONFLICT (org_id, app_id, day, kind, outcome) DO UPDATE SET n = monitor_ingest_daily.n + EXCLUDED.n;

-- RequestDeletion queues the deletion of one installation's stored records for the worker (ADR-0036 §27).
-- name: RequestDeletion :exec
INSERT INTO monitor_deletions (org_id, app_id, installation_hash, source)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(installation_hash), 'sdk')
ON CONFLICT (org_id, app_id, installation_hash) DO UPDATE SET requested_at = now(), source = excluded.source;

-- OpenAttachments opens one upload slot per kept screenshot or frame bundle
-- of an accepted error (monitor-v1 "Screenshots", "Frames"). A slot takes one
-- upload within 7 days.
-- name: OpenAttachments :exec
INSERT INTO app_attachments (org_id, app_id, id, error_id, installation_hash, kind, width, height, frame_sizes, name, content_type,
                             session_id, segment, segment_at, frame_times, expires_at)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(app_id)::uuid, x.id, x.error_id, sqlc.arg(installation_hash)::bytea, x.kind, x.width, x.height,
       x.frame_sizes, x.name, x.content_type, x.session_id, x.segment, x.segment_at, x.frame_times, now() + interval '7 days'
FROM jsonb_to_recordset(sqlc.arg(slots)::jsonb) AS x(id uuid, error_id uuid, kind text, width integer, height integer, frame_sizes jsonb,
     name text, content_type text, session_id uuid, segment integer, segment_at timestamptz, frame_times jsonb)
ON CONFLICT DO NOTHING;

-- ReplayBytesSince is what an app's stored replay segments take since a time, for its replay cap (ADR-0056 §3).
-- name: ReplayBytesSince :one
SELECT COALESCE(sum(size_bytes), 0)::bigint FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND created_at >= sqlc.arg(since) AND state <> 'rejected' AND kind = 'replay';

-- AttachmentBytesSince is what an app's screenshots and frames take since a time, for its cap. OS reports don't count.
-- name: AttachmentBytesSince :one
SELECT COALESCE(sum(size_bytes), 0)::bigint FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND created_at >= sqlc.arg(since) AND state <> 'rejected'
  AND kind IN ('screenshot', 'frames', 'file');

-- FillAttachment stores an upload in its slot when the slot is open for this
-- installation; no row means there is none. Checking and filling in one
-- statement makes the slot single-use.
-- name: FillAttachment :one
UPDATE app_attachments SET state = 'uploaded', raw = sqlc.arg(raw)::bytea, size_bytes = octet_length(sqlc.arg(raw)::bytea)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id)
  AND installation_hash = sqlc.arg(installation_hash) AND kind = sqlc.arg(kind) AND state = 'expected' AND expires_at > now()
RETURNING id;
