-- Contact requests, staff side (ADR-0033). Every query runs in a transaction
-- where admin-api has set app.staff_id; the database shows confirmed requests
-- only while that identity holds the support role. Writes go through functions.

-- name: StaffListContactRequests :many
-- One page, newest first by (created_at, id). search matches the email or name.
SELECT id, email, name, topic, state, created_at, last_reply_at, read_at, closed_at
FROM contact_requests
WHERE (sqlc.arg(state)::text = '' OR state = sqlc.arg(state)::text)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR email ILIKE sqlc.arg(search)::text OR name ILIKE sqlc.arg(search)::text)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffGetContactRequest :one
SELECT id, email, name, topic, message, state, created_at, confirmed_at, closed_at, last_reply_at, read_at
FROM contact_requests WHERE id = $1;

-- name: StaffListContactReplies :many
SELECT r.id, r.body, r.created_at, r.sent_at,
       left(coalesce(nullif(i.display_name, ''), nullif(i.email, ''), 'PatchPilot support'), 200)::text AS staff_name
FROM contact_replies r JOIN staff.identities i ON i.id = r.staff_id
WHERE r.request_id = $1 ORDER BY r.created_at, r.id;

-- name: StaffReadContactRequest :exec
SELECT staff_contact_read(sqlc.arg(request_id), sqlc.arg(staff_id), sqlc.arg(audit_request_id));

-- name: StaffReplyContactRequest :one
SELECT staff_contact_reply(sqlc.arg(request_id), sqlc.arg(staff_id), sqlc.arg(body), sqlc.arg(audit_request_id))::uuid;

-- name: StaffCloseContactRequest :exec
SELECT staff_contact_close(sqlc.arg(request_id), sqlc.arg(staff_id), sqlc.arg(audit_request_id));
