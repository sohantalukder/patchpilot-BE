-- Code links, S7 (ADR-0052).

-- name: CodeSettings :one
SELECT coalesce(s.code_mappings, '')::text AS code_mappings, coalesce(s.ownership_rules, '')::text AS ownership_rules,
       coalesce(s.ownership_owners, '[]')::jsonb AS ownership_owners, coalesce(s.auto_assign, false)::boolean AS auto_assign,
       coalesce(s.trackers, '')::text AS trackers
FROM (SELECT 1) one
LEFT JOIN app_monitoring_settings s ON s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id);

-- name: SetCodeSettings :exec
INSERT INTO app_monitoring_settings (org_id, app_id, code_mappings, ownership_rules, ownership_owners, auto_assign, trackers)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(code_mappings), sqlc.arg(ownership_rules), sqlc.arg(ownership_owners),
        sqlc.arg(auto_assign), sqlc.arg(trackers))
ON CONFLICT (org_id, app_id) DO UPDATE SET code_mappings = excluded.code_mappings, ownership_rules = excluded.ownership_rules,
    ownership_owners = excluded.ownership_owners, auto_assign = excluded.auto_assign, trackers = excluded.trackers, updated_at = now();

-- MembersByEmail names the organization's members with these email addresses, lowercased.
-- name: MembersByEmail :many
SELECT m.identity_id, lower(i.email)::text AS email, coalesce(nullif(i.display_name, ''), i.email)::text AS name
FROM memberships m JOIN auth.identities i ON i.id = m.identity_id
WHERE m.org_id = sqlc.arg(org_id) AND lower(i.email) = ANY (sqlc.arg(emails)::text[]);

-- MemberName is a member's shown name; no row when the identity isn't a member any more.
-- name: MemberName :one
SELECT coalesce(nullif(i.display_name, ''), i.email)::text AS name
FROM memberships m JOIN auth.identities i ON i.id = m.identity_id
WHERE m.org_id = sqlc.arg(org_id) AND m.identity_id = sqlc.arg(identity_id);

-- name: PutReleaseCommits :exec
INSERT INTO app_release_commits (org_id, app_id, platform, app_version, app_build, commits)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(app_version), sqlc.arg(app_build), sqlc.arg(commits))
ON CONFLICT (org_id, app_id, platform, app_version, app_build) DO UPDATE SET commits = EXCLUDED.commits, updated_at = now();

-- LatestReleaseCommits is the newest upload for an app version, of any platform and build.
-- name: LatestReleaseCommits :one
SELECT platform, app_build, commits, updated_at FROM app_release_commits
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND app_version = sqlc.arg(app_version)
ORDER BY updated_at DESC LIMIT 1;

-- name: ReleaseCommits :one
SELECT commits, updated_at FROM app_release_commits
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND app_version = sqlc.arg(app_version) AND app_build = sqlc.arg(app_build);

-- IssueLinks are the numbered issue's tracker links, oldest first, with who linked each.
-- name: IssueLinks :many
SELECT l.id, l.url, l.created_by, l.created_at, coalesce(nullif(who.display_name, ''), who.email, '')::text AS created_by_name
FROM app_issue_links l
JOIN app_issues i ON i.org_id = l.org_id AND i.app_id = l.app_id AND i.id = l.issue_id
LEFT JOIN auth.identities who ON who.id = l.created_by
WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
ORDER BY l.created_at, l.id;

-- AddIssueLink links the numbered issue to a URL; no row when the issue doesn't exist or already has it.
-- name: AddIssueLink :one
INSERT INTO app_issue_links (org_id, app_id, issue_id, url, created_by)
SELECT i.org_id, i.app_id, i.id, sqlc.arg(url), sqlc.arg(created_by)
FROM app_issues i WHERE i.org_id = sqlc.arg(org_id) AND i.app_id = sqlc.arg(app_id) AND i.number = sqlc.arg(number)
  AND (SELECT count(*) FROM app_issue_links c WHERE c.org_id = i.org_id AND c.app_id = i.app_id AND c.issue_id = i.id) < 20
ON CONFLICT (org_id, app_id, issue_id, url) DO NOTHING
RETURNING id, issue_id, created_at;

-- name: RemoveIssueLink :one
DELETE FROM app_issue_links l USING app_issues i
WHERE l.org_id = sqlc.arg(org_id) AND l.app_id = sqlc.arg(app_id) AND l.id = sqlc.arg(id)
  AND i.org_id = l.org_id AND i.app_id = l.app_id AND i.id = l.issue_id AND i.number = sqlc.arg(number)
RETURNING l.issue_id, l.url;

-- name: AddLinkActivity :exec
INSERT INTO app_issue_activity (org_id, app_id, issue_id, kind, actor_id, value)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(issue_id), 'link', sqlc.arg(actor_id), sqlc.arg(value));

-- Build sizes, S9 (ADR-0055).

-- name: PutBuildSize :exec
INSERT INTO app_build_sizes (org_id, app_id, platform, app_version, app_build, format, download, install, categories, files)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(app_version), sqlc.arg(app_build), sqlc.arg(format),
        sqlc.arg(download), sqlc.arg(install), sqlc.arg(categories), sqlc.arg(files))
ON CONFLICT (org_id, app_id, platform, app_version, app_build) DO UPDATE SET format = EXCLUDED.format, download = EXCLUDED.download,
    install = EXCLUDED.install, categories = EXCLUDED.categories, files = EXCLUDED.files, updated_at = now();

-- ListBuildSizes is an app's newest 100 build summaries, newest first, each with its platform's previous build's sizes.
-- name: ListBuildSizes :many
SELECT platform, app_version, app_build, format, download, install, categories, files, updated_at,
       coalesce(lag(download) OVER w, -1)::bigint AS prev_download, coalesce(lag(install) OVER w, -1)::bigint AS prev_install,
       coalesce(lag(app_version) OVER w, '')::text AS prev_version, coalesce(lag(app_build) OVER w, '')::text AS prev_build
FROM app_build_sizes
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
WINDOW w AS (PARTITION BY platform ORDER BY updated_at, app_version, app_build)
ORDER BY updated_at DESC, platform LIMIT 100;

-- Session replay, S10 (ADR-0056).

-- name: SetReplaySampleRate :exec
INSERT INTO app_monitoring_settings (org_id, app_id, replay_sample_rate) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(replay_sample_rate))
ON CONFLICT (org_id, app_id) DO UPDATE SET replay_sample_rate = excluded.replay_sample_rate, updated_at = now();

-- ListReplays are an app's recorded sessions with a stored segment, newest first, with the session's release and
-- platform while its row is kept and how many errors it had.
-- name: ListReplays :many
WITH r AS (
    SELECT session_id, min(segment_at) AS first_at, max(segment_at) AS last_at, count(*) FILTER (WHERE state = 'ready') AS ready
    FROM app_attachments
    WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND kind = 'replay' AND state <> 'purging'
    GROUP BY session_id
)
SELECT r.session_id::uuid AS session_id, r.first_at::timestamptz AS first_at, r.last_at::timestamptz AS last_at, r.ready::int AS ready,
       coalesce(s.app_version, '')::text AS app_version, coalesce(s.app_build, '')::text AS app_build, coalesce(s.platform, '')::text AS platform,
       (SELECT count(*) FROM app_error_events e WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.session_id = r.session_id)::int AS errors
FROM r
LEFT JOIN LATERAL (SELECT x.app_version, x.app_build, x.platform FROM app_sessions x
                   WHERE x.org_id = sqlc.arg(org_id) AND x.app_id = sqlc.arg(app_id) AND x.id = r.session_id LIMIT 1) s ON true
WHERE r.ready > 0
ORDER BY r.last_at DESC LIMIT 100;

-- ReplaySegments are one recorded session's stored segments, in order.
-- name: ReplaySegments :many
SELECT id, segment, segment_at, frame_times FROM app_attachments
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND kind = 'replay' AND session_id = sqlc.arg(session_id) AND state = 'ready'
ORDER BY segment;

-- SessionErrors are the errors a session had, oldest first, with their issue.
-- name: SessionErrors :many
SELECT e.occurred_at, i.number, i.type FROM app_error_events e
JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
WHERE e.org_id = sqlc.arg(org_id) AND e.app_id = sqlc.arg(app_id) AND e.session_id = sqlc.arg(session_id)
ORDER BY e.occurred_at LIMIT 100;

-- User feedback, S11 (ADR-0057).

-- ListFeedback is an app's feedback with a status (or any, with ''), newest first, at most 100, each with the issue of
-- the error it is about while that error's event is kept; with an issue number, only feedback about that issue.
-- name: ListFeedback :many
SELECT f.id, f.occurred_at, f.platform, f.app_version, f.app_build, f.message, coalesce(f.name, '')::text AS name,
       coalesce(f.email, '')::text AS email, f.status, f.resolved_at, coalesce(i.number, 0)::int AS issue_number, coalesce(i.type, '')::text AS issue_type
FROM app_feedback f
LEFT JOIN app_error_events e ON e.org_id = f.org_id AND e.app_id = f.app_id AND e.id = f.error_id
LEFT JOIN app_issues i ON i.org_id = e.org_id AND i.app_id = e.app_id AND i.id = e.issue_id
WHERE f.org_id = sqlc.arg(org_id) AND f.app_id = sqlc.arg(app_id)
  AND (sqlc.arg(status)::text = '' OR f.status = sqlc.arg(status)::text)
  AND (sqlc.arg(issue_number)::int = 0 OR i.number = sqlc.arg(issue_number)::int)
ORDER BY f.occurred_at DESC, f.id LIMIT 100;

-- name: SetFeedbackStatus :execrows
UPDATE app_feedback SET status = sqlc.arg(status)::text,
       resolved_at = CASE WHEN sqlc.arg(status)::text = 'resolved' THEN now() END,
       resolved_by = CASE WHEN sqlc.arg(status)::text = 'resolved' THEN sqlc.arg(actor_id)::uuid END
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- UI profiling, S13 (ADR-0058).

-- name: SetProfileSampleRate :exec
INSERT INTO app_monitoring_settings (org_id, app_id, profile_sample_rate) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(profile_sample_rate))
ON CONFLICT (org_id, app_id) DO UPDATE SET profile_sample_rate = excluded.profile_sample_rate, updated_at = now();

-- ListProfiles are an app's newest profiles since a time, of one screen or all, at most 50.
-- name: ListProfiles :many
SELECT id, occurred_at, platform, app_version, app_build, trace_id, coalesce(screen, '')::text AS screen, duration_ms
FROM app_profiles
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND occurred_at >= sqlc.arg(since)::timestamptz
  AND (sqlc.arg(screen)::text = '' OR screen = sqlc.arg(screen)::text)
ORDER BY occurred_at DESC, id LIMIT 50;

-- name: ProfileByID :one
SELECT id, occurred_at, platform, app_version, app_build, trace_id, coalesce(screen, '')::text AS screen, duration_ms, profile
FROM app_profiles WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- ProfileBodies are the newest 200 profiles' samples since a time, of one screen or all, for self time.
-- name: ProfileBodies :many
SELECT profile FROM app_profiles
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND occurred_at >= sqlc.arg(since)::timestamptz
  AND (sqlc.arg(screen)::text = '' OR screen = sqlc.arg(screen)::text)
ORDER BY occurred_at DESC LIMIT 200;
