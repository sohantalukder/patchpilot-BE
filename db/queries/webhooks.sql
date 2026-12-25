-- Alert webhooks (ADR-0026), as customer-api in the caller's tenant context.

-- name: CountWebhookEndpoints :one
SELECT count(*) FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id);

-- name: InsertWebhookEndpoint :one
INSERT INTO webhook_endpoints (id, org_id, url, event_types, secret_sealed, secret_hint, created_by)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(url), sqlc.arg(event_types), sqlc.arg(secret_sealed), sqlc.arg(secret_hint), sqlc.arg(created_by))
RETURNING created_at;

-- name: ListWebhookEndpoints :many
SELECT id, url, event_types, secret_hint, created_at, secret_rotated_at
FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id) ORDER BY created_at, id;

-- name: RotateWebhookSecret :one
UPDATE webhook_endpoints SET secret_sealed = sqlc.arg(secret_sealed), secret_hint = sqlc.arg(secret_hint), secret_rotated_at = now()
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id)
RETURNING id, url, event_types, secret_hint, created_at, secret_rotated_at;

-- name: DeleteWebhookEndpoint :execrows
DELETE FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: WebhookEndpointExists :one
SELECT EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id));

-- name: InsertWebhookEvent :one
INSERT INTO webhook_events (org_id, type, data) VALUES (sqlc.arg(org_id), sqlc.arg(type), sqlc.arg(data)) RETURNING id;

-- name: InsertWebhookDelivery :one
INSERT INTO webhook_deliveries (org_id, endpoint_id, event_id) VALUES (sqlc.arg(org_id), sqlc.arg(endpoint_id), sqlc.arg(event_id))
RETURNING id;

-- name: GetWebhookDeliveryEvent :one
SELECT endpoint_id, event_id FROM webhook_deliveries WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(id);

-- name: ListWebhookDeliveries :many
-- The endpoint's newest deliveries with their event's type. No payload and no secret.
SELECT d.id, ev.type, d.state, d.attempts, d.status_code, d.duration_ms, d.error, d.response_snippet,
       d.created_at, d.last_attempt_at, d.next_attempt_at
FROM webhook_deliveries d JOIN webhook_events ev ON ev.org_id = d.org_id AND ev.id = d.event_id
WHERE d.org_id = sqlc.arg(org_id) AND d.endpoint_id = sqlc.arg(endpoint_id)
ORDER BY d.created_at DESC, d.id DESC LIMIT 25;
