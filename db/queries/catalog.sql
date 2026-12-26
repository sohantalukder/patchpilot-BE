-- Apps, platforms, channels, runtimes and releases (ADR-0012). Every query runs
-- inside the tenant context (app.org_id) set by the authorization gate, and
-- still filters by org_id so a query never depends on RLS alone.

-- name: InsertApp :one
INSERT INTO apps (org_id, name, slug, framework, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(framework), sqlc.arg(created_by))
RETURNING id, name, slug, framework, created_at;

-- name: ListApps :many
SELECT id, name, slug, framework, created_at
FROM apps WHERE org_id = sqlc.arg(org_id)
ORDER BY name, id;

-- name: GetApp :one
SELECT id, name, slug, framework, created_at
FROM apps WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id);

-- name: SetAppFramework :execrows
UPDATE apps SET framework = sqlc.arg(framework)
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
SELECT r.id, r.platform, r.fingerprint, r.framework_version, r.engine_version, r.build_variant, r.created_at,
       (SELECT count(*) FROM releases rel WHERE rel.org_id = r.org_id AND rel.runtime_id = r.id)::int AS release_count
FROM runtimes r
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id)
ORDER BY r.created_at DESC
LIMIT 200;

-- name: InsertRelease :one
INSERT INTO releases (org_id, app_id, platform, runtime_id, version, build, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(runtime_id), sqlc.arg(version), sqlc.arg(build),
        sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING id, created_at;

-- name: ListReleases :many
-- shortcut: newest 200 releases, no pagination yet; add a cursor before an app passes that.
SELECT rel.id, rel.platform, rel.version, rel.build, rel.created_by_type, rel.created_at,
       rt.id AS runtime_id, rt.fingerprint
FROM releases rel
JOIN runtimes rt ON rt.org_id = rel.org_id AND rt.id = rel.runtime_id
WHERE rel.org_id = sqlc.arg(org_id) AND rel.app_id = sqlc.arg(app_id)
ORDER BY rel.created_at DESC, rel.id DESC
LIMIT 200;

-- name: SetChannelProtection :execrows
UPDATE channels SET protected = sqlc.arg(protected)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);
