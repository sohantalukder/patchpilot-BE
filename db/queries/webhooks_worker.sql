-- Alert webhooks (ADR-0026), as the worker. Claims, sends and retention use
-- the worker's cross-tenant policies; QuotaState runs in a tenant context.

-- name: ClaimWebhookDeliveries :many
-- Claims due deliveries and leases them until next_attempt_at, so a send
-- that dies with its worker is claimed again after the lease.
UPDATE webhook_deliveries d
SET state = 'sending', attempts = d.attempts + 1, next_attempt_at = now() + make_interval(secs => sqlc.arg(lease_seconds)::int)
WHERE d.id IN (
    SELECT w.id FROM webhook_deliveries w
    WHERE w.state IN ('pending', 'sending') AND w.next_attempt_at <= now()
    ORDER BY w.next_attempt_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED)
RETURNING d.id, d.org_id, d.attempts;

-- name: GetWebhookSend :one
SELECT e.id AS endpoint_id, e.url, e.secret_sealed, ev.id AS event_id, ev.type, ev.data, ev.created_at
FROM webhook_deliveries d
JOIN webhook_endpoints e ON e.org_id = d.org_id AND e.id = d.endpoint_id
JOIN webhook_events ev ON ev.org_id = d.org_id AND ev.id = d.event_id
WHERE d.id = sqlc.arg(id);

-- name: RecordWebhookAttempt :exec
UPDATE webhook_deliveries
SET state = sqlc.arg(state), next_attempt_at = sqlc.arg(next_attempt_at), last_attempt_at = now(),
    status_code = sqlc.narg(status_code), duration_ms = sqlc.arg(duration_ms), error = sqlc.narg(error),
    response_snippet = sqlc.narg(response_snippet)
WHERE id = sqlc.arg(id) AND state = 'sending';

-- name: DeleteOldWebhookEvents :execrows
-- Events and, by cascade, their deliveries go after 45 days, longer than any
-- month, so a quota event's dedupe key outlives its month.
DELETE FROM webhook_events WHERE id IN (
    SELECT id FROM webhook_events WHERE created_at < now() - interval '45 days' LIMIT 1000);

-- name: EmitWebhookEvent :exec
SELECT webhook_emit(sqlc.arg(org_id)::uuid, sqlc.arg(type)::text, sqlc.arg(data)::jsonb, sqlc.narg(dedupe_key)::text);

-- name: QuotaState :one
-- The month's healthy activations, the current free plan and the
-- subscription's plan, for billing.Effective (ADR-0019 §3).
SELECT (SELECT count(*) FROM usage_ledger l WHERE l.org_id = sqlc.arg(org_id) AND l.month = sqlc.arg(month)::date)::bigint AS used,
       f.name AS free_name, f.monthly_activations AS free_limit,
       s.status AS sub_status, s.past_due_since AS sub_past_due_since, p.name AS sub_plan_name, p.monthly_activations AS sub_limit
FROM (SELECT name, monthly_activations FROM plans WHERE code = 'free' AND status = 'published' ORDER BY version DESC LIMIT 1) f
LEFT JOIN subscriptions s ON s.org_id = sqlc.arg(org_id)
LEFT JOIN plans p ON p.id = s.plan_id;

-- name: ClaimEmailAlerts :many
-- Claims due alert emails and leases them until next_attempt_at, like webhook deliveries.
UPDATE email_alert_deliveries d
SET state = 'sending', attempts = d.attempts + 1, next_attempt_at = now() + make_interval(secs => sqlc.arg(lease_seconds)::int)
WHERE d.id IN (
    SELECT e.id FROM email_alert_deliveries e
    WHERE e.state IN ('pending', 'sending') AND e.next_attempt_at <= now()
    ORDER BY e.next_attempt_at LIMIT sqlc.arg(max_rows)::int FOR UPDATE SKIP LOCKED)
RETURNING d.id, d.org_id, d.attempts;

-- name: GetEmailAlertSend :one
-- The email, its event and the recipient's current role; role is empty once
-- they left the organization.
SELECT d.to_email, d.org_name, ev.type, ev.data, COALESCE(email_alert_role(d.org_id, d.identity_id), '')::text AS role
FROM email_alert_deliveries d
JOIN webhook_events ev ON ev.org_id = d.org_id AND ev.id = d.event_id
WHERE d.id = sqlc.arg(id);

-- name: RecordEmailAlertAttempt :exec
UPDATE email_alert_deliveries
SET state = sqlc.arg(state), next_attempt_at = sqlc.arg(next_attempt_at), last_attempt_at = now(), error = sqlc.narg(error)
WHERE id = sqlc.arg(id) AND state = 'sending';
