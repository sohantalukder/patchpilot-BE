-- customer-api: saved Explore queries (ADR-0046) and dashboards (ADR-0047).

-- name: ListExploreQueries :many
SELECT id, name, spec, created_at FROM app_explore_queries
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id)
ORDER BY created_at, id;

-- name: CountExploreQueries :one
SELECT count(*)::int FROM app_explore_queries WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND identity_id = sqlc.arg(identity_id);

-- name: AddExploreQuery :one
INSERT INTO app_explore_queries (org_id, app_id, identity_id, name, spec)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(identity_id), sqlc.arg(name), sqlc.arg(spec))
RETURNING id, created_at;

-- name: DeleteExploreQuery :execrows
DELETE FROM app_explore_queries
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND identity_id = sqlc.arg(identity_id);

-- name: ListDashboards :many
SELECT d.id, d.name, d.days, jsonb_array_length(d.widgets)::int AS widget_count, d.version, d.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name
FROM app_dashboards d LEFT JOIN auth.identities u ON u.id = d.updated_by
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id)
ORDER BY d.name, d.id;

-- name: GetDashboard :one
SELECT d.id, d.name, d.days, d.widgets, d.version, d.updated_at,
       coalesce(nullif(u.display_name, ''), u.email, '')::text AS updated_by_name
FROM app_dashboards d LEFT JOIN auth.identities u ON u.id = d.updated_by
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id) AND d.id = sqlc.arg(id);

-- name: CountDashboards :one
SELECT count(*)::int FROM app_dashboards WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id);

-- name: AddDashboard :one
INSERT INTO app_dashboards (org_id, app_id, name, days, widgets, created_by, updated_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(name), sqlc.arg(days), sqlc.arg(widgets), sqlc.arg(actor), sqlc.arg(actor))
RETURNING id, version, updated_at;

-- UpdateDashboard saves a dashboard only at the version the editor read; no row means it changed or doesn't exist.
-- name: UpdateDashboard :one
UPDATE app_dashboards SET name = sqlc.arg(name), days = sqlc.arg(days), widgets = sqlc.arg(widgets), version = version + 1,
       updated_by = sqlc.arg(actor), updated_at = now()
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) AND version = sqlc.arg(version)
RETURNING version, updated_at;

-- name: DeleteDashboard :execrows
DELETE FROM app_dashboards WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);
