-- Tenancy queries (P2.3). Every query runs inside tenancy.Service's
-- transaction, which has already set app.identity_id and, once membership is
-- verified, app.org_id. Queries still filter by org_id (ADR-0004: RLS is
-- defence in depth, not the only check).

-- name: SetTenantSetting :exec
SELECT set_config(sqlc.arg(name)::text, sqlc.arg(value)::text, true);

-- name: GetMembership :one
SELECT m.id, m.role
FROM memberships m
WHERE m.org_id = sqlc.arg(org_id) AND m.identity_id = sqlc.arg(identity_id);

-- name: LockOrganization :one
-- Serializes membership changes within one organization (final-owner rule).
SELECT id FROM organizations WHERE id = sqlc.arg(org_id) FOR UPDATE;

-- name: InsertOrganization :one
INSERT INTO organizations (id, name) VALUES (sqlc.arg(id), sqlc.arg(name))
RETURNING id, name, created_at;

-- name: GetOrganization :one
SELECT id, name, created_at FROM organizations WHERE id = sqlc.arg(org_id);

-- name: UpdateOrganizationName :one
UPDATE organizations SET name = sqlc.arg(name) WHERE id = sqlc.arg(org_id)
RETURNING id, name, created_at;

-- name: ListMyOrganizations :many
-- One page by (lower(name), id) after an optional cursor; search matches the name.
SELECT o.id, o.name, o.created_at, m.role, lower(o.name)::text AS sort_key
FROM memberships m
JOIN organizations o ON o.id = m.org_id
WHERE m.identity_id = sqlc.arg(identity_id)
  AND (sqlc.narg(after_key)::text IS NULL
       OR (lower(o.name), o.id) > (sqlc.narg(after_key)::text, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR o.name ILIKE sqlc.arg(search)::text)
ORDER BY lower(o.name), o.id
LIMIT sqlc.arg(max_rows);

-- name: InsertMembership :one
INSERT INTO memberships (org_id, identity_id, role)
VALUES (sqlc.arg(org_id), sqlc.arg(identity_id), sqlc.arg(role))
RETURNING id;

-- name: ListMembers :many
-- One page by the shown name (display name, else email), lowercased, then id.
-- search matches the display name or email.
SELECT m.id, m.identity_id, m.role, m.created_at, i.email, i.display_name,
       lower(coalesce(nullif(i.display_name, ''), i.email))::text AS sort_key
FROM memberships m
JOIN auth.identities i ON i.id = m.identity_id
WHERE m.org_id = sqlc.arg(org_id)
  AND (sqlc.narg(after_key)::text IS NULL
       OR (lower(coalesce(nullif(i.display_name, ''), i.email)), m.id) > (sqlc.narg(after_key)::text, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR i.display_name ILIKE sqlc.arg(search)::text OR i.email ILIKE sqlc.arg(search)::text)
ORDER BY lower(coalesce(nullif(i.display_name, ''), i.email)), m.id
LIMIT sqlc.arg(max_rows);

-- name: GetMember :one
SELECT id, identity_id, role FROM memberships
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(member_id);

-- name: CountOwners :one
SELECT count(*) FROM memberships WHERE org_id = sqlc.arg(org_id) AND role = 'owner';

-- name: UpdateMemberRole :exec
UPDATE memberships SET role = sqlc.arg(role)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(member_id);

-- name: DeleteMember :exec
DELETE FROM memberships WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(member_id);

-- name: InsertInvitation :one
INSERT INTO invitations (org_id, email, role, token_hash, invited_by, expires_at)
VALUES (
    sqlc.arg(org_id), sqlc.arg(email), sqlc.arg(role), sqlc.arg(token_hash), sqlc.arg(invited_by),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
)
RETURNING id, expires_at;

-- name: ListPendingInvitations :many
-- One page, oldest first by (created_at, id). search matches the email or role.
SELECT id, email, role, created_at, expires_at
FROM invitations
WHERE org_id = sqlc.arg(org_id) AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now()
  AND (sqlc.narg(after_time)::timestamptz IS NULL
       OR (created_at, id) > (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR email ILIKE sqlc.arg(search)::text OR role ILIKE sqlc.arg(search)::text)
ORDER BY created_at, id
LIMIT sqlc.arg(max_rows);

-- name: RevokeInvitation :execrows
UPDATE invitations SET revoked_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(invitation_id) AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: GetInvitationByToken :one
-- Visible only through the app.invite_hash policy (or the org's own context).
SELECT id, org_id, email, role, (accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now())::boolean AS usable
FROM invitations WHERE token_hash = sqlc.arg(token_hash);

-- name: MarkInvitationAccepted :execrows
UPDATE invitations SET accepted_at = now(), accepted_by = sqlc.arg(identity_id)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(invitation_id)
  AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now();

-- name: GetIdentityEmail :one
SELECT email FROM auth.identities WHERE id = sqlc.arg(identity_id);

-- name: InsertAuditEvent :exec
INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, actor_id, target_type, target_id)
VALUES (
    sqlc.arg(org_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.arg(request_id),
    sqlc.arg(actor_type), sqlc.arg(actor_id), sqlc.narg(target_type), sqlc.narg(target_id)
);

-- name: ListAuditEvents :many
-- actor_name says who in words, so the console never shows an ID. Pages go
-- newest first by (occurred_at, id) below an optional cursor. search (a LIKE
-- pattern, already escaped) matches actor_name or the action in words, as the
-- console shows it ("deployment.hold" reads "deployment hold"); empty lists everything.
SELECT * FROM (
    SELECT e.id, e.occurred_at, e.action, e.outcome, e.actor_type, e.actor_id, e.target_type, e.target_id, e.request_id,
           (CASE e.actor_type
              WHEN 'identity' THEN coalesce(nullif(i.display_name, ''), i.email, 'A former member')
              WHEN 'api_token' THEN coalesce('API token "' || t.name || '"', 'An API token')
              ELSE 'PatchPilot'
            END)::text AS actor_name
    FROM audit_events e
    LEFT JOIN auth.identities i ON e.actor_type = 'identity' AND i.id = e.actor_id
    LEFT JOIN api_tokens t ON e.actor_type = 'api_token' AND t.org_id = e.org_id AND t.id = e.actor_id
    WHERE e.org_id = sqlc.arg(org_id)
      AND (sqlc.narg(before_time)::timestamptz IS NULL
           OR (e.occurred_at, e.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
) x
WHERE sqlc.arg(search)::text = ''
   OR x.actor_name ILIKE sqlc.arg(search)::text
   OR translate(x.action, '._', '  ') ILIKE sqlc.arg(search)::text
ORDER BY x.occurred_at DESC, x.id DESC
LIMIT sqlc.arg(max_rows);

-- name: InsertAPIToken :one
INSERT INTO api_tokens (org_id, name, prefix, token_hash, scopes, created_by, expires_at)
VALUES (
    sqlc.arg(org_id), sqlc.arg(name), sqlc.arg(prefix), sqlc.arg(token_hash), sqlc.arg(scopes)::text[], sqlc.arg(created_by),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
)
RETURNING id, created_at, expires_at;

-- name: ListAPITokens :many
-- One page, newest first by (created_at, id). search matches the name or prefix.
SELECT id, name, prefix, scopes, created_by, created_at, expires_at, last_used_at, revoked_at
FROM api_tokens WHERE org_id = sqlc.arg(org_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR name ILIKE sqlc.arg(search)::text OR prefix ILIKE sqlc.arg(search)::text)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: RevokeAPIToken :execrows
UPDATE api_tokens SET revoked_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(token_id) AND revoked_at IS NULL;

-- name: GetActiveAPIToken :one
-- Visible only through the app.api_token_hash policy.
SELECT id, org_id, scopes, created_by, (last_used_at IS NULL OR now() - last_used_at > interval '1 minute')::boolean AS needs_touch
FROM api_tokens
WHERE token_hash = sqlc.arg(token_hash) AND revoked_at IS NULL AND expires_at > now();

-- name: TouchAPIToken :exec
UPDATE api_tokens SET last_used_at = now() WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(token_id);
