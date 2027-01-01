-- Data schemas, revisions and resources for the customer API (ADR-0028). Runs
-- inside the tenant context set by the authorization gate and still filters by org_id.

-- name: InsertDataSchema :one
INSERT INTO data_schemas (org_id, app_id, name, major, keys, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(name), sqlc.arg(major), sqlc.arg(keys), sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING *;

-- name: ListDataSchemas :many
-- One page by name, newest major first: the key is the lowercased name and the
-- major counted down (zero-padded so text order is number order), then id.
-- search matches the name.
SELECT sqlc.embed(data_schemas), (lower(name) || '/' || lpad((2147483647 - major)::text, 10, '0'))::text AS sort_key FROM data_schemas
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id)
  AND (sqlc.narg(after_key)::text IS NULL
       OR (lower(name) || '/' || lpad((2147483647 - major)::text, 10, '0'), id) > (sqlc.narg(after_key)::text, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR name ILIKE sqlc.arg(search)::text)
ORDER BY lower(name) || '/' || lpad((2147483647 - major)::text, 10, '0'), id
LIMIT sqlc.arg(max_rows);

-- name: GetDataSchemaByName :one
SELECT * FROM data_schemas
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND name = sqlc.arg(name) AND major = sqlc.arg(major);

-- name: GetDataSchema :one
SELECT * FROM data_schemas
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: LockAppDataRevisions :exec
-- Serializes revision numbering of one app until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('data_revisions:' || sqlc.arg(app_id)::uuid::text, 0));

-- name: InsertDataRevision :one
-- The number is the app's next; callers hold LockAppDataRevisions.
INSERT INTO data_revisions (id, org_id, app_id, platform, schema_id, payload, payload_sha256, created_by_type, created_by, number)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.arg(schema_id), sqlc.arg(payload),
        sqlc.arg(payload_sha256), sqlc.arg(created_by_type), sqlc.arg(created_by),
        (SELECT coalesce(max(r.number), 0) + 1 FROM data_revisions r WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id)))
RETURNING created_at, number;

-- name: GetDataRevisionByNumber :one
SELECT r.*, s.name AS schema_name, s.major AS schema_major FROM data_revisions r
JOIN data_schemas s ON s.org_id = r.org_id AND s.id = r.schema_id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id) AND r.number = sqlc.arg(number);

-- name: LockDataRevision :one
SELECT * FROM data_revisions
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND number = sqlc.arg(number)
FOR UPDATE;

-- name: ListDataRevisions :many
-- One page, highest number first below an optional cursor. search matches the
-- number, schema name or status.
SELECT r.id, r.number, r.platform, r.status, r.payload_sha256, r.root_version, r.signed_at, r.created_by_type, r.created_at,
       s.name AS schema_name, s.major AS schema_major
FROM data_revisions r JOIN data_schemas s ON s.org_id = r.org_id AND s.id = r.schema_id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_number)::bigint IS NULL OR r.number < sqlc.narg(before_number)::bigint)
  AND (sqlc.arg(search)::text = '' OR r.number::text ILIKE sqlc.arg(search)::text
       OR s.name ILIKE sqlc.arg(search)::text OR r.status ILIKE sqlc.arg(search)::text)
ORDER BY r.number DESC
LIMIT sqlc.arg(max_rows);

-- name: MarkDataRevisionSigned :execrows
UPDATE data_revisions
SET status = 'signed', envelope = sqlc.arg(envelope), root_version = sqlc.arg(root_version),
    signer_keyids = sqlc.arg(signer_keyids), signed_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'draft';

-- name: ListDataResources :many
-- One page, newest first by (created_at, id). search matches the content type,
-- SHA-256 or status.
SELECT * FROM artifacts
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND kind = 'data_resource'
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR content_type ILIKE sqlc.arg(search)::text
       OR sha256 ILIKE sqlc.arg(search)::text OR status ILIKE sqlc.arg(search)::text)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max_rows);
-- name: ListScreenDocs :many
-- The kept ui-v1 documents among an app's resources, by SHA-256 (ADR-0035).
SELECT a.sha256, d.doc FROM data_screen_docs d
JOIN artifacts a ON a.org_id = d.org_id AND a.id = d.artifact_id
WHERE d.org_id = sqlc.arg(org_id) AND a.app_id = sqlc.arg(app_id) AND a.sha256 = ANY(sqlc.arg(shas)::text[]);
