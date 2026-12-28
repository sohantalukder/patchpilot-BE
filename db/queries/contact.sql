-- Contact requests, customer-api side (ADR-0033): insert pending rows and
-- confirm them. customer-api cannot read a request back.

-- name: InsertContactRequest :exec
INSERT INTO contact_requests (id, email, name, topic, message, ip_hash)
VALUES (sqlc.arg(id), sqlc.arg(email), sqlc.arg(name), sqlc.arg(topic), sqlc.arg(message), sqlc.arg(ip_hash));

-- name: ConfirmContactRequest :one
SELECT contact_confirm(sqlc.arg(token_hash)::bytea)::boolean;
