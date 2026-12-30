-- Apps, platforms, channels, runtimes and releases (ADR-0012). Every query runs
-- inside the tenant context (app.org_id) set by the authorization gate, and
-- still filters by org_id so a query never depends on RLS alone.

-- name: InsertApp :one
INSERT INTO apps (org_id, name, slug, framework, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(framework), sqlc.arg(created_by))
RETURNING id, name, slug, framework, created_at;

-- name: ListApps :many
-- One page by (lower(name), id) after an optional cursor. search (a LIKE
-- pattern, already escaped) matches the name or slug; platform ('' for any)
-- keeps apps that ship on it.
-- Apps waiting for their purge appear only when the transaction set
-- app.deleted_apps (an owner's list, ADR-0040).
SELECT a.id, a.name, a.slug, a.framework, a.created_at, lower(a.name)::text AS sort_key, a.delete_after
FROM apps a
WHERE a.org_id = sqlc.arg(org_id)
  AND (sqlc.narg(after_key)::text IS NULL
       OR (lower(a.name), a.id) > (sqlc.narg(after_key)::text, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR a.name ILIKE sqlc.arg(search)::text OR a.slug ILIKE sqlc.arg(search)::text)
  AND (sqlc.arg(platform)::text = ''
       OR EXISTS (SELECT 1 FROM app_platforms p WHERE p.org_id = a.org_id AND p.app_id = a.id AND p.platform = sqlc.arg(platform)::text))
ORDER BY lower(a.name), a.id
LIMIT sqlc.arg(max_rows);

-- name: GetApp :one
SELECT id, name, slug, framework, created_at, record_country, delete_after
FROM apps WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id);

-- name: RenameApp :execrows
UPDATE apps SET name = sqlc.arg(name)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id);

-- name: UpsertAppPlatform :exec
-- Adds a platform or changes its store ID; platforms are never removed (ADR-0040).
INSERT INTO app_platforms (org_id, app_id, platform, store_id)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(store_id))
ON CONFLICT (org_id, app_id, platform) DO UPDATE SET store_id = excluded.store_id;

-- name: ScheduleAppDeletion :one
-- The caller set app.deleted_apps, so the row stays visible after the update.
UPDATE apps SET delete_after = now() + interval '30 days'
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id) AND delete_after IS NULL
RETURNING delete_after;

-- name: RestoreApp :execrows
UPDATE apps SET delete_after = NULL
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id) AND delete_after IS NOT NULL AND delete_after > now();

-- name: SetAppFramework :execrows
UPDATE apps SET framework = sqlc.arg(framework)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id);

-- name: SetAppCountry :execrows
UPDATE apps SET record_country = sqlc.arg(record_country)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id);

-- name: LockAppFramework :one
-- FOR SHARE: registering code and changing the framework can't interleave.
SELECT framework FROM apps WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id) FOR SHARE;

-- name: AppHasCode :one
-- True once the app has a runtime or an update: it then stays React Native.
SELECT (EXISTS (SELECT 1 FROM runtimes r WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id))
    OR EXISTS (SELECT 1 FROM updates u WHERE u.org_id = sqlc.arg(org_id) AND u.app_id = sqlc.arg(app_id)))::boolean AS has_code;

-- name: InsertAppPlatform :exec
INSERT INTO app_platforms (org_id, app_id, platform, store_id)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(store_id));

-- name: ListAppPlatforms :many
SELECT app_id, platform, store_id
FROM app_platforms WHERE org_id = sqlc.arg(org_id) AND app_id = ANY(sqlc.arg(app_ids)::uuid[])
ORDER BY app_id, platform;

-- name: InsertChannel :exec
INSERT INTO channels (org_id, app_id, name, protected)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(name), sqlc.arg(protected));

-- name: ListChannels :many
SELECT id, name, protected, created_at
FROM channels WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
ORDER BY protected DESC, name;

-- name: FindRuntime :one
SELECT id, fingerprint, framework_version, engine_version, build_variant, created_at
FROM runtimes
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform) AND fingerprint = sqlc.arg(fingerprint);

-- name: InsertRuntime :one
INSERT INTO runtimes (org_id, app_id, platform, fingerprint, inputs, framework_version, engine_version, build_variant, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(fingerprint), sqlc.arg(inputs),
        sqlc.arg(framework_version), sqlc.arg(engine_version), sqlc.arg(build_variant), sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING id, created_at;

-- name: ListRuntimes :many
-- One page, newest first by (created_at, id). search matches the fingerprint,
-- framework or engine version, or build variant.
SELECT r.id, r.platform, r.fingerprint, r.framework_version, r.engine_version, r.build_variant, r.created_at,
       (SELECT count(*) FROM releases rel WHERE rel.org_id = r.org_id AND rel.runtime_id = r.id)::int AS release_count
FROM runtimes r
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (r.created_at, r.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR r.fingerprint ILIKE sqlc.arg(search)::text
       OR r.framework_version ILIKE sqlc.arg(search)::text OR r.engine_version ILIKE sqlc.arg(search)::text
       OR r.build_variant ILIKE sqlc.arg(search)::text)
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(max_rows);

-- name: InsertRelease :one
INSERT INTO releases (org_id, app_id, platform, runtime_id, version, build, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(runtime_id), sqlc.arg(version), sqlc.arg(build),
        sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING id, created_at;

-- name: ListReleases :many
-- One page, newest first by (created_at, id). search matches the version,
-- build or runtime fingerprint.
SELECT rel.id, rel.platform, rel.version, rel.build, rel.created_by_type, rel.created_at,
       rt.id AS runtime_id, rt.fingerprint
FROM releases rel
JOIN runtimes rt ON rt.org_id = rel.org_id AND rt.id = rel.runtime_id
WHERE rel.org_id = sqlc.arg(org_id) AND rel.app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (rel.created_at, rel.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR rel.version ILIKE sqlc.arg(search)::text
       OR rel.build::text ILIKE sqlc.arg(search)::text OR rt.fingerprint ILIKE sqlc.arg(search)::text)
ORDER BY rel.created_at DESC, rel.id DESC
LIMIT sqlc.arg(max_rows);

-- name: SetChannelProtection :execrows
UPDATE channels SET protected = sqlc.arg(protected)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);
