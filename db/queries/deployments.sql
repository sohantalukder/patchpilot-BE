-- Deployments, approvals and steps for the customer API (ADR-0015). Runs
-- inside the tenant context set by the authorization gate and still filters by org_id.

-- name: GetChannelByName :one
SELECT id, name, protected FROM channels
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND name = sqlc.arg(name);

-- name: GetUpdateForDeployment :one
SELECT id, platform, runtime_id, status, payload FROM updates
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);

-- name: EnsureTarget :exec
-- A code target has a runtime, a data target a schema (ADR-0028 §5).
INSERT INTO deployment_targets (org_id, app_id, platform, runtime_id, schema_id, track, channel_id)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.narg(runtime_id), sqlc.narg(schema_id),
        CASE WHEN sqlc.narg(schema_id)::uuid IS NULL THEN 'code' ELSE 'data' END, sqlc.arg(channel_id))
ON CONFLICT DO NOTHING;

-- name: LockTarget :one
SELECT generation, active_deployment_id FROM deployment_targets
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND runtime_id IS NOT DISTINCT FROM sqlc.narg(runtime_id)::uuid
  AND schema_id IS NOT DISTINCT FROM sqlc.narg(schema_id)::uuid AND channel_id = sqlc.arg(channel_id)
FOR UPDATE;

-- name: AdvanceTarget :execrows
UPDATE deployment_targets SET generation = sqlc.arg(generation), active_deployment_id = sqlc.narg(active_deployment_id)
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND runtime_id IS NOT DISTINCT FROM sqlc.narg(runtime_id)::uuid
  AND schema_id IS NOT DISTINCT FROM sqlc.narg(schema_id)::uuid AND channel_id = sqlc.arg(channel_id) AND generation = sqlc.arg(generation)::bigint - 1;

-- name: ActiveUpdatePayload :one
-- The manifest of the deployment currently active on a target.
SELECT u.payload FROM deployments d JOIN updates u ON u.org_id = d.org_id AND u.app_id = d.app_id AND u.id = d.update_id
WHERE d.org_id = sqlc.arg(org_id) AND d.id = sqlc.arg(id);

-- name: InsertDeployment :one
INSERT INTO deployments (org_id, app_id, platform, runtime_id, schema_id, channel_id, update_id, revision_id, state, max_basis_points, rollout_seed,
                         policy_version, approval_request, approval_digest, approval_required, requested_by_type, requested_by, requested_by_identity)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(platform), sqlc.narg(runtime_id), sqlc.narg(schema_id), sqlc.arg(channel_id),
        sqlc.narg(update_id), sqlc.narg(revision_id), sqlc.arg(state),
        sqlc.arg(max_basis_points), sqlc.arg(rollout_seed), sqlc.arg(policy_version), sqlc.arg(approval_request), sqlc.arg(approval_digest),
        sqlc.arg(approval_required), sqlc.arg(requested_by_type), sqlc.arg(requested_by), sqlc.arg(requested_by_identity))
RETURNING id, created_at;

-- name: GetDeployment :one
SELECT d.*, c.name AS channel_name, c.protected AS channel_protected,
       coalesce((SELECT u.number FROM updates u WHERE u.org_id = d.org_id AND u.id = d.update_id), 0)::integer AS update_number,
       coalesce((SELECT r.number FROM data_revisions r WHERE r.org_id = d.org_id AND r.id = d.revision_id), 0)::integer AS revision_number,
       coalesce(s.name, '')::text AS schema_name, coalesce(s.major, 0)::integer AS schema_major,
       t.generation AS target_generation, t.active_deployment_id AS target_active
FROM deployments d
JOIN channels c ON c.org_id = d.org_id AND c.id = d.channel_id
JOIN deployment_targets t ON t.org_id = d.org_id AND t.app_id = d.app_id AND t.platform = d.platform AND t.channel_id = d.channel_id
     AND t.runtime_id IS NOT DISTINCT FROM d.runtime_id AND t.schema_id IS NOT DISTINCT FROM d.schema_id
LEFT JOIN data_schemas s ON s.org_id = d.org_id AND s.id = d.schema_id
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id) AND d.id = sqlc.arg(id);

-- name: LockDeployment :one
SELECT id FROM deployments WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id) FOR UPDATE;

-- name: ListDeployments :many
-- One page, newest first by (created_at, id). search matches the channel
-- name, state (in words) or data schema name.
SELECT d.id, d.platform, d.runtime_id, d.update_id, d.revision_id, d.state, d.max_basis_points, d.approval_required, d.requested_by_type, d.created_at,
       c.name AS channel_name,
       coalesce((SELECT u.number FROM updates u WHERE u.org_id = d.org_id AND u.id = d.update_id), 0)::integer AS update_number,
       coalesce((SELECT r.number FROM data_revisions r WHERE r.org_id = d.org_id AND r.id = d.revision_id), 0)::integer AS revision_number,
       coalesce(s.name, '')::text AS schema_name, coalesce(s.major, 0)::integer AS schema_major,
       coalesce((SELECT s.basis_points FROM deployment_steps s WHERE s.org_id = d.org_id AND s.deployment_id = d.id AND s.status = 'published'
                 AND s.action = 'activate' ORDER BY s.generation DESC LIMIT 1), 0)::integer AS current_basis_points,
       coalesce((SELECT max(s.generation) FROM deployment_steps s WHERE s.org_id = d.org_id AND s.deployment_id = d.id AND s.status = 'published'), 0)::bigint AS latest_generation
FROM deployments d JOIN channels c ON c.org_id = d.org_id AND c.id = d.channel_id
LEFT JOIN data_schemas s ON s.org_id = d.org_id AND s.id = d.schema_id
WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (d.created_at, d.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR c.name ILIKE sqlc.arg(search)::text
       OR translate(d.state, '_', ' ') ILIKE sqlc.arg(search)::text OR s.name ILIKE sqlc.arg(search)::text)
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg(max_rows);

-- name: DecideDeployment :execrows
UPDATE deployments
SET state = sqlc.arg(state), decided_by = sqlc.arg(decided_by), decided_at = now(), approval_expires_at = sqlc.narg(approval_expires_at)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = 'awaiting_approval';

-- name: MoveDeployment :execrows
UPDATE deployments SET state = sqlc.arg(to_state)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND state = ANY(sqlc.arg(from_states)::text[]);

-- name: DiscardPreparedSteps :exec
UPDATE deployment_steps SET status = 'discarded'
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND platform = sqlc.arg(platform)
  AND runtime_id IS NOT DISTINCT FROM sqlc.narg(runtime_id)::uuid
  AND schema_id IS NOT DISTINCT FROM sqlc.narg(schema_id)::uuid AND channel_id = sqlc.arg(channel_id) AND status = 'prepared';

-- name: InsertStep :one
INSERT INTO deployment_steps (org_id, app_id, deployment_id, platform, runtime_id, schema_id, channel_id, generation, action, basis_points,
                              payload, payload_sha256, expires_at, created_by_type, created_by)
VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(deployment_id), sqlc.arg(platform), sqlc.narg(runtime_id), sqlc.narg(schema_id), sqlc.arg(channel_id),
        sqlc.arg(generation), sqlc.arg(action), sqlc.arg(basis_points), sqlc.arg(payload), sqlc.arg(payload_sha256), sqlc.arg(expires_at),
        sqlc.arg(created_by_type), sqlc.arg(created_by))
RETURNING *;

-- name: LockStep :one
SELECT * FROM deployment_steps
WHERE org_id = sqlc.arg(org_id) AND deployment_id = sqlc.arg(deployment_id) AND id = sqlc.arg(id)
FOR UPDATE;

-- name: PublishStep :execrows
UPDATE deployment_steps
SET status = 'published', envelope = sqlc.arg(envelope), root_version = sqlc.arg(root_version), signer_keyids = sqlc.arg(signer_keyids), published_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id) AND status = 'prepared';

-- name: ListSteps :many
SELECT * FROM deployment_steps
WHERE org_id = sqlc.arg(org_id) AND deployment_id = sqlc.arg(deployment_id) AND status <> 'discarded'
ORDER BY created_at DESC, id DESC LIMIT 200;

-- name: LatestPublishedStep :one
SELECT * FROM deployment_steps
WHERE org_id = sqlc.arg(org_id) AND deployment_id = sqlc.arg(deployment_id) AND status = 'published'
ORDER BY generation DESC LIMIT 1;

-- name: WaiveWaitingOnChannel :many
-- An owner turning a channel's approval off waives it for what is waiting on
-- the channel: approved without approval, like a deployment created with it off.
UPDATE deployments
SET state = 'approved', approval_required = false
WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND channel_id = sqlc.arg(channel_id) AND state = 'awaiting_approval'
RETURNING id;

-- name: GetRevisionForDeployment :one
SELECT r.id, r.platform, r.schema_id, r.status, r.payload, s.name AS schema_name, s.major AS schema_major
FROM data_revisions r JOIN data_schemas s ON s.org_id = r.org_id AND s.id = r.schema_id
WHERE r.org_id = sqlc.arg(org_id) AND r.app_id = sqlc.arg(app_id) AND r.number = sqlc.arg(number);

-- name: GetRevisionPayload :one
SELECT payload FROM data_revisions WHERE org_id = sqlc.arg(org_id) AND app_id = sqlc.arg(app_id) AND id = sqlc.arg(id);
