-- Support tickets, customer side (ADR-0023), under the tenant policies.

-- name: LockOrgTickets :exec
-- Serializes ticket numbers and attachment counts within one organization.
SELECT pg_advisory_xact_lock(hashtext('tickets:' || sqlc.arg(org_id)::text));

-- name: TicketIdentityName :one
SELECT left(coalesce(nullif(display_name, ''), nullif(email, ''), 'A member'), 200)::text FROM auth.identities WHERE id = $1;

-- name: InsertTicket :one
INSERT INTO tickets (org_id, number, org_name, subject, status, created_by, created_by_name)
SELECT o.id, coalesce((SELECT max(t.number) FROM tickets t WHERE t.org_id = o.id), 0) + 1, o.name,
       sqlc.arg(subject), 'open', sqlc.arg(created_by), sqlc.arg(created_by_name)
FROM organizations o WHERE o.id = sqlc.arg(org_id)
RETURNING id, number, created_at;

-- name: ListTickets :many
-- One page, most recently updated first by (updated_at, id). search matches
-- the subject, number or who opened it.
SELECT t.id, t.number, t.subject, t.status, t.created_by_name, t.created_at, t.updated_at,
       (SELECT count(*) FROM ticket_messages m
        WHERE m.ticket_id = t.id AND m.author_type = 'staff'
          AND m.created_at > coalesce((SELECT r.read_at FROM ticket_reads r WHERE r.ticket_id = t.id AND r.identity_id = sqlc.arg(identity_id)), '-infinity'))::int AS unread
FROM tickets t
WHERE t.org_id = sqlc.arg(org_id) AND (sqlc.arg(see_all)::bool OR t.created_by = sqlc.arg(identity_id))
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (t.updated_at, t.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR t.subject ILIKE sqlc.arg(search)::text
       OR t.number::text ILIKE sqlc.arg(search)::text OR t.created_by_name ILIKE sqlc.arg(search)::text)
ORDER BY t.updated_at DESC, t.id DESC
LIMIT sqlc.arg(max_rows);

-- name: GetTicketByNumber :one
SELECT id, number, subject, status, created_by, created_by_name, created_at, updated_at, resolved_at
FROM tickets WHERE org_id = $1 AND number = $2;

-- name: ListTicketMessages :many
SELECT id, author_type, author_id, author_name, body, created_at
FROM ticket_messages WHERE org_id = $1 AND ticket_id = $2 ORDER BY created_at, id;

-- name: ListTicketAttachments :many
SELECT id, message_id, file_name, size_bytes, content_type, state, reject_reason, created_at
FROM ticket_attachments WHERE org_id = $1 AND ticket_id = $2 ORDER BY created_at, id;

-- name: ListTicketGrants :many
SELECT id, staff_name, purpose, status, requested_at, expires_at
FROM support_grants WHERE org_id = $1 AND ticket_id = $2 ORDER BY requested_at DESC;

-- name: MarkTicketRead :exec
INSERT INTO ticket_reads (org_id, ticket_id, identity_id) VALUES ($1, $2, $3)
ON CONFLICT (ticket_id, identity_id) DO UPDATE SET read_at = now();

-- name: InsertTicketMessage :one
INSERT INTO ticket_messages (org_id, ticket_id, author_type, author_id, author_name, body)
VALUES ($1, $2, 'customer', $3, $4, $5)
RETURNING id, created_at;

-- name: SetTicketStatus :exec
UPDATE tickets
SET status = sqlc.arg(status)::text, updated_at = now(),
    resolved_at = CASE WHEN sqlc.arg(status)::text = 'resolved' THEN now() END
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: GetTicketMessageAuthor :one
SELECT author_type, author_id FROM ticket_messages WHERE org_id = $1 AND ticket_id = $2 AND id = $3;

-- name: CountMessageAttachments :one
SELECT count(*)::int FROM ticket_attachments WHERE org_id = $1 AND message_id = $2 AND state <> 'rejected';

-- name: InsertTicketAttachment :one
INSERT INTO ticket_attachments (org_id, ticket_id, message_id, file_name, size_bytes, content_type, sha256, upload_expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, state, created_at;

-- name: GetTicketAttachment :one
SELECT id, message_id, file_name, size_bytes, content_type, state, reject_reason, created_at
FROM ticket_attachments WHERE org_id = $1 AND ticket_id = $2 AND id = $3;
