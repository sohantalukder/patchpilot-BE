-- Plans, entitlements, usage and invoices for the customer API (ADR-0019),
-- inside the tenant context set by the authorization gate. Plans are global.

-- name: CurrentPlans :many
-- The highest published version of each plan code, cheapest first. Not paged:
-- a fixed catalog of a few plans, capped all the same.
SELECT * FROM (
    SELECT DISTINCT ON (code) * FROM plans WHERE status = 'published' ORDER BY code, version DESC
) current ORDER BY price_cents, code
LIMIT 100;

-- name: CurrentPlan :one
SELECT * FROM plans WHERE code = sqlc.arg(code) AND status = 'published' ORDER BY version DESC LIMIT 1;

-- name: GetSubscription :one
SELECT sqlc.embed(s), sqlc.embed(p) FROM subscriptions s JOIN plans p ON p.id = s.plan_id WHERE s.org_id = sqlc.arg(org_id);

-- name: LockOrgEntitlements :exec
-- Serializes entitlement checks (apps, seats) of one organization until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('entitlements:' || sqlc.arg(org_id)::uuid::text, 0));

-- name: CountApps :one
SELECT count(*) FROM apps WHERE org_id = sqlc.arg(org_id);

-- name: CountSeats :one
-- Members and pending invitations, approvers left out (ADR-0019 §4).
SELECT (SELECT count(*) FROM memberships m WHERE m.org_id = sqlc.arg(org_id) AND m.role <> 'approver')
     + (SELECT count(*) FROM invitations i WHERE i.org_id = sqlc.arg(org_id) AND i.role <> 'approver'
          AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()) AS seats;

-- name: MonthActivations :one
SELECT count(*) FROM usage_ledger WHERE org_id = sqlc.arg(org_id) AND month = sqlc.arg(month);

-- name: QuotaPassedAt :one
-- When the month's ledger passed the limit: the time of row number limit+1. No row: not passed.
SELECT recorded_at FROM usage_ledger
WHERE org_id = sqlc.arg(org_id) AND month = sqlc.arg(month)
ORDER BY recorded_at, app_id, installation_id, update_id
OFFSET sqlc.arg(activation_limit)::bigint LIMIT 1;

-- name: ActivationsByMonth :many
SELECT month, count(*) AS activations FROM usage_ledger
WHERE org_id = sqlc.arg(org_id) AND month >= sqlc.arg(since)
GROUP BY month ORDER BY month;

-- name: ListInvoices :many
SELECT * FROM billing_transactions
WHERE org_id = sqlc.arg(org_id) AND status IN ('paid', 'completed', 'past_due')
ORDER BY billed_at DESC NULLS LAST, provider_transaction_id DESC
LIMIT 24;

-- name: InvoiceExists :one
SELECT EXISTS (
    SELECT 1 FROM billing_transactions
    WHERE org_id = sqlc.arg(org_id) AND provider_transaction_id = sqlc.arg(transaction_id) AND status IN ('paid', 'completed', 'past_due')
);

-- name: PublishedOnTarget :one
-- Whether the update was ever published on this target: a new deployment of it is a rollback.
SELECT EXISTS (
    SELECT 1 FROM deployments d
    JOIN deployment_steps s ON s.org_id = d.org_id AND s.deployment_id = d.id
    WHERE d.org_id = sqlc.arg(org_id) AND d.app_id = sqlc.arg(app_id) AND d.platform = sqlc.arg(platform)
      AND d.runtime_id = sqlc.arg(runtime_id) AND d.channel_id = sqlc.arg(channel_id) AND d.update_id = sqlc.arg(update_id)
      AND s.status = 'published' AND s.action = 'activate'
);

-- name: InsertBillingEvent :exec
-- A verified webhook delivery; a repeat of the same event ID stores nothing.
INSERT INTO billing_events (event_id, event_type, occurred_at, payload)
VALUES (sqlc.arg(event_id), sqlc.arg(event_type), sqlc.arg(occurred_at), sqlc.arg(payload))
ON CONFLICT DO NOTHING;

-- name: ActivationsByApp :many
SELECT app_id, count(*) AS activations FROM usage_ledger
WHERE org_id = sqlc.arg(org_id) AND month = sqlc.arg(month)
GROUP BY app_id ORDER BY activations DESC, app_id;

-- name: ActivationsByDay :many
-- This month's activations per UTC day they were recorded.
SELECT (recorded_at AT TIME ZONE 'UTC')::date AS day, count(*)::bigint AS activations FROM usage_ledger
WHERE org_id = sqlc.arg(org_id) AND month = sqlc.arg(month)
GROUP BY 1 ORDER BY 1;
