-- Alert webhooks (ADR-0026), as customer-api in the caller's tenant context.

-- name: CountWebhookEndpoints :one
SELECT count(*) FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id);

-- name: InsertWebhookEndpoint :one
INSERT INTO webhook_endpoints (id, org_id, url, event_types, secret_sealed, secret_hint, created_by)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(url), sqlc.arg(event_types), sqlc.arg(secret_sealed), sqlc.arg(secret_hint), sqlc.arg(created_by))
RETURNING created_at;

-- name: ListWebhookEndpoints :many
-- One page, oldest first by (created_at, id). search matches the URL.
SELECT id, url, event_types, secret_hint, created_at, secret_rotated_at
FROM webhook_endpoints WHERE org_id = sqlc.arg(org_id)
  AND (sqlc.narg(after_time)::timestamptz IS NULL
       OR (created_at, id) > (sqlc.narg(after_time)::timestamptz, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR url ILIKE sqlc.arg(search)::text)
ORDER BY created_at, id
LIMIT sqlc.arg(max_rows);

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
-- One page of the endpoint's deliveries, newest first, with their event's
-- type. No payload and no secret. search matches the event type, state or HTTP status.
SELECT d.id, ev.type, d.state, d.attempts, d.status_code, d.duration_ms, d.error, d.response_snippet,
       d.created_at, d.last_attempt_at, d.next_attempt_at
FROM webhook_deliveries d JOIN webhook_events ev ON ev.org_id = d.org_id AND ev.id = d.event_id
WHERE d.org_id = sqlc.arg(org_id) AND d.endpoint_id = sqlc.arg(endpoint_id)
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (d.created_at, d.id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR ev.type ILIKE sqlc.arg(search)::text
       OR d.state ILIKE sqlc.arg(search)::text OR d.status_code::text ILIKE sqlc.arg(search)::text)
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg(max_rows);
-- name: GetEmailAlerts :one
-- The caller's email alert choice in the tenant; ErrNoRows when they chose none.
SELECT event_types FROM email_alert_subscriptions WHERE org_id = sqlc.arg(org_id) AND identity_id = sqlc.arg(identity_id);

-- name: SetEmailAlerts :exec
INSERT INTO email_alert_subscriptions (org_id, identity_id, event_types)
VALUES (sqlc.arg(org_id), sqlc.arg(identity_id), sqlc.arg(event_types)::text[])
ON CONFLICT (org_id, identity_id) DO UPDATE SET event_types = EXCLUDED.event_types, updated_at = now();

-- name: DeleteEmailAlerts :exec
DELETE FROM email_alert_subscriptions WHERE org_id = sqlc.arg(org_id) AND identity_id = sqlc.arg(identity_id);
