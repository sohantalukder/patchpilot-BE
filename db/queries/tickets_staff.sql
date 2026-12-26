-- Support tickets, staff side (ADR-0023). Every query runs in a transaction
-- where admin-api has set app.staff_id; the database shows ticket rows only
-- while that identity holds the support role. Writes go through functions.

-- name: StaffListTickets :many
-- One page, most recently updated first by (updated_at, id). search matches
-- the subject, number, organization name or who opened it.
SELECT id, org_id, number, org_name, subject, status, created_by_name, assigned_to, assigned_name, created_at, updated_at
FROM tickets
WHERE (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
  AND CASE sqlc.arg(assignee)::text
        WHEN 'me' THEN assigned_to = sqlc.arg(staff_id)::uuid
        WHEN 'unassigned' THEN assigned_to IS NULL
        ELSE true END
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (updated_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR subject ILIKE sqlc.arg(search)::text OR number::text ILIKE sqlc.arg(search)::text
       OR org_name ILIKE sqlc.arg(search)::text OR created_by_name ILIKE sqlc.arg(search)::text)
ORDER BY updated_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffGetTicket :one
SELECT id, org_id, number, org_name, subject, status, created_by_name, assigned_to, assigned_name, created_at, updated_at, resolved_at
FROM tickets WHERE id = $1;

-- name: StaffListTicketMessages :many
SELECT id, author_type, author_name, body, created_at FROM ticket_messages WHERE ticket_id = $1 ORDER BY created_at, id;

-- name: StaffListTicketAttachments :many
SELECT id, message_id, file_name, size_bytes, content_type, state, reject_reason, created_at
FROM ticket_attachments WHERE ticket_id = $1 ORDER BY created_at, id;

-- name: StaffTicketReply :one
SELECT staff_ticket_reply(sqlc.arg(ticket_id), sqlc.arg(staff_id), sqlc.arg(body), sqlc.arg(request_id))::uuid;

-- name: StaffSetTicketStatus :one
SELECT staff_ticket_set_status(sqlc.arg(ticket_id), sqlc.arg(staff_id), sqlc.arg(status), sqlc.arg(request_id))::uuid;

-- name: StaffAssignTicket :one
SELECT staff_ticket_assign(sqlc.arg(ticket_id), sqlc.arg(staff_id), sqlc.narg(assignee)::uuid)::uuid;

-- name: StaffTicketAttachment :one
SELECT staff_ticket_attachment(sqlc.arg(ticket_id), sqlc.arg(attachment_id), sqlc.arg(staff_id), sqlc.arg(request_id))::uuid;

-- name: StaffSupportPeople :many
SELECT i.id, left(coalesce(nullif(i.display_name, ''), nullif(i.email, ''), 'Support'), 200)::text AS name
FROM staff.identities i JOIN staff.role_assignments r ON r.identity_id = i.id AND r.role = 'support'
ORDER BY 2;

-- name: StaffTicketGrants :many
-- The caller's own grants for this ticket (the staff policy shows only those).
SELECT id, status, requested_at, expires_at FROM support_grants WHERE ticket_id = $1 ORDER BY requested_at DESC;

-- name: SupportRequestTicketGrant :one
INSERT INTO support_grants (org_id, staff_id, staff_name, purpose, ticket_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, requested_at;
