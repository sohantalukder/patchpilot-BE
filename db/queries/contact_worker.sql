-- Contact requests, worker side (ADR-0033): confirmation and reply emails,
-- and retention.

-- name: SetContactConfirmToken :one
-- A new link for a pending request; any earlier link stops working.
UPDATE contact_requests
SET confirm_token_hash = sqlc.arg(token_hash), confirm_expires_at = now() + make_interval(secs => sqlc.arg(ttl_seconds)::int)
WHERE id = sqlc.arg(id) AND state = 'pending'
RETURNING email, name;

-- name: GetContactReplyForSend :one
SELECT r.body, r.sent_at, q.email, q.name
FROM contact_replies r JOIN contact_requests q ON q.id = r.request_id
WHERE r.id = $1;

-- name: MarkContactReplySent :exec
UPDATE contact_replies SET sent_at = now() WHERE id = $1 AND sent_at IS NULL;

-- name: DeleteExpiredContactRequests :execrows
-- Unconfirmed after 72 hours, closed for 12 months; replies go with them.
DELETE FROM contact_requests
WHERE (state = 'pending' AND created_at < now() - interval '72 hours')
   OR (state = 'closed' AND closed_at < now() - interval '12 months');

-- name: ClearOldContactIPHashes :execrows
UPDATE contact_requests SET ip_hash = NULL WHERE ip_hash IS NOT NULL AND created_at < now() - interval '30 days';
