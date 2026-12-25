-- Organization data export (ADR-0025). Each query returns one JSON array
-- for one file of the archive. They run inside the tenant context set by the
-- authorization gate and still filter by org_id. Never selected: token
-- hashes, signed update manifests, envelopes, approval requests, rollout
-- seeds, payment provider IDs. Data revisions are the exception for payloads:
-- the manifest bytes are the customer's own config, flags and resource list.

-- name: LockOrgExport :one
-- One export per organization at a time; released when the transaction ends.
SELECT pg_try_advisory_xact_lock(hashtextextended('export:' || sqlc.arg(org_id)::uuid::text, 0));

-- name: LastOrgExport :one
SELECT coalesce(max(occurred_at), 'epoch'::timestamptz)::timestamptz FROM audit_events
WHERE org_id = sqlc.arg(org_id) AND action = 'organization.export' AND outcome = 'success';

-- name: ExportOrganization :one
SELECT jsonb_build_object('id', id, 'name', name, 'createdAt', created_at) FROM organizations WHERE id = sqlc.arg(org_id);

-- name: ExportMembers :one
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', m.id, 'identityId', m.identity_id, 'name', i.display_name, 'email', i.email, 'role', m.role, 'joinedAt', m.created_at)
    ORDER BY m.created_at, m.id), '[]')::jsonb
FROM memberships m JOIN auth.identities i ON i.id = m.identity_id
WHERE m.org_id = sqlc.arg(org_id);

-- name: ExportApps :one
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', a.id, 'name', a.name, 'slug', a.slug, 'framework', a.framework, 'createdAt', a.created_at,
    'platforms', (SELECT coalesce(jsonb_agg(jsonb_build_object('platform', p.platform, 'storeId', p.store_id, 'createdAt', p.created_at) ORDER BY p.platform), '[]')
                  FROM app_platforms p WHERE p.org_id = a.org_id AND p.app_id = a.id),
    'channels', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', c.id, 'name', c.name, 'approvalRequired', c.protected, 'createdAt', c.created_at) ORDER BY c.name), '[]')
                 FROM channels c WHERE c.org_id = a.org_id AND c.app_id = a.id),
    'signingRoots', (SELECT coalesce(jsonb_agg(jsonb_build_object('version', r.version, 'payloadSha256', r.payload_sha256, 'expiresAt', r.expires_at, 'createdAt', r.created_at) ORDER BY r.version), '[]')
                     FROM app_roots r WHERE r.org_id = a.org_id AND r.app_id = a.id))
    ORDER BY a.created_at, a.id), '[]')::jsonb
FROM apps a WHERE a.org_id = sqlc.arg(org_id);

-- name: ExportReleases :one
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', r.id, 'appId', r.app_id, 'platform', r.platform, 'version', r.version, 'build', r.build,
    'runtimeId', r.runtime_id, 'runtimeFingerprint', rt.fingerprint, 'reactNativeVersion', rt.framework_version,
    'createdByType', r.created_by_type, 'createdBy', r.created_by, 'createdAt', r.created_at)
    ORDER BY r.created_at, r.id), '[]')::jsonb
FROM releases r JOIN runtimes rt ON rt.org_id = r.org_id AND rt.id = r.runtime_id
WHERE r.org_id = sqlc.arg(org_id);

-- name: ExportUpdates :one
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', id, 'appId', app_id, 'platform', platform, 'number', number, 'runtimeId', runtime_id, 'format', format, 'status', status,
    'manifestSha256', payload_sha256, 'artifactCount', artifact_count, 'rootVersion', root_version, 'signerKeyIds', signer_keyids,
    'signedAt', signed_at, 'createdByType', created_by_type, 'createdBy', created_by, 'createdAt', created_at)
    ORDER BY created_at, id), '[]')::jsonb
FROM updates WHERE org_id = sqlc.arg(org_id);

-- name: ExportDataSchemas :one
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', id, 'appId', app_id, 'name', name, 'major', major, 'keys', keys,
    'createdByType', created_by_type, 'createdBy', created_by, 'createdAt', created_at)
    ORDER BY created_at, id), '[]')::jsonb
FROM data_schemas WHERE org_id = sqlc.arg(org_id);

-- name: ExportDataRevisions :one
-- payload is the exact manifest text as stored (and as signed, once signed).
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', r.id, 'appId', r.app_id, 'platform', r.platform, 'number', r.number, 'schemaId', r.schema_id,
    'schema', jsonb_build_object('name', s.name, 'major', s.major), 'status', r.status,
    'payloadSha256', r.payload_sha256, 'payload', convert_from(r.payload, 'UTF8'),
    'rootVersion', r.root_version, 'signerKeyIds', r.signer_keyids, 'signedAt', r.signed_at,
    'createdByType', r.created_by_type, 'createdBy', r.created_by, 'createdAt', r.created_at)
    ORDER BY r.created_at, r.id), '[]')::jsonb
FROM data_revisions r JOIN data_schemas s ON s.org_id = r.org_id AND s.id = r.schema_id
WHERE r.org_id = sqlc.arg(org_id);

-- name: ExportDeployments :one
-- steps is the state history: each prepared activation or withdrawal, and
-- holds are PatchPilot's incident holds.
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', d.id, 'appId', d.app_id, 'platform', d.platform, 'channel', c.name, 'updateId', d.update_id, 'revisionId', d.revision_id, 'state', d.state,
    'maxPercent', d.max_basis_points / 100.0, 'approvalRequired', d.approval_required, 'requestedByType', d.requested_by_type,
    'requestedBy', d.requested_by, 'decidedBy', d.decided_by, 'decidedAt', d.decided_at, 'createdAt', d.created_at,
    'steps', (SELECT coalesce(jsonb_agg(jsonb_build_object(
                  'generation', s.generation, 'action', s.action, 'percent', s.basis_points / 100.0, 'status', s.status,
                  'rootVersion', s.root_version, 'signerKeyIds', s.signer_keyids, 'publishedAt', s.published_at,
                  'createdByType', s.created_by_type, 'createdBy', s.created_by, 'createdAt', s.created_at) ORDER BY s.created_at, s.id), '[]')
              FROM deployment_steps s WHERE s.org_id = d.org_id AND s.deployment_id = d.id),
    'holds', (SELECT coalesce(jsonb_agg(jsonb_build_object(
                  'heldBy', h.staff_name, 'reason', h.reason, 'heldAt', h.held_at, 'releasedAt', h.released_at, 'releaseNote', h.release_note)
                  ORDER BY h.held_at), '[]')
              FROM deployment_holds h WHERE h.org_id = d.org_id AND h.deployment_id = d.id))
    ORDER BY d.created_at, d.id), '[]')::jsonb
FROM deployments d JOIN channels c ON c.org_id = d.org_id AND c.id = d.channel_id
WHERE d.org_id = sqlc.arg(org_id);

-- name: ExportAuditEvents :one
-- The newest max_rows events, oldest first.
SELECT coalesce(jsonb_agg(e ORDER BY e."occurredAt", e.id), '[]')::jsonb FROM (
    SELECT id, occurred_at AS "occurredAt", action, outcome, actor_type AS "actorType", actor_id AS "actorId",
           target_type AS "targetType", target_id AS "targetId", request_id AS "requestId"
    FROM audit_events WHERE org_id = sqlc.arg(org_id)
    ORDER BY occurred_at DESC, id DESC LIMIT sqlc.arg(max_rows)) e;

-- name: ExportAPITokens :one
-- Metadata only: the hash never leaves the database.
SELECT coalesce(jsonb_agg(jsonb_build_object(
    'id', id, 'name', name, 'prefix', prefix, 'scopes', scopes, 'createdBy', created_by, 'createdAt', created_at,
    'expiresAt', expires_at, 'lastUsedAt', last_used_at, 'revokedAt', revoked_at)
    ORDER BY created_at, id), '[]')::jsonb
FROM api_tokens WHERE org_id = sqlc.arg(org_id);

-- name: ExportBilling :one
SELECT jsonb_build_object(
    'subscription', (SELECT jsonb_build_object('plan', p.name, 'planCode', p.code, 'planVersion', p.version, 'status', s.status,
                         'periodStart', s.period_start, 'periodEnd', s.period_end, 'cancelAt', s.cancel_at)
                     FROM subscriptions s JOIN plans p ON p.id = s.plan_id WHERE s.org_id = sqlc.arg(org_id)),
    'invoices', (SELECT coalesce(jsonb_agg(jsonb_build_object('invoiceNumber', t.invoice_number, 'status', t.status, 'currency', t.currency,
                     'totalMinor', t.total_minor, 'billedAt', t.billed_at) ORDER BY t.billed_at NULLS LAST), '[]')
                 FROM billing_transactions t WHERE t.org_id = sqlc.arg(org_id)))::jsonb;
