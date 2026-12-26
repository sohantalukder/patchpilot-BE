-- Staff sign-in queries (P2.2), the staff mirror of auth.sql. Every expiry comparison uses the database
-- clock (now()), so app and database clocks never disagree.

-- name: DeleteExpiredLoginFlows :exec
DELETE FROM staff.login_flows WHERE expires_at <= now();

-- name: InsertLoginFlow :exec
INSERT INTO staff.login_flows (state_hash, code_verifier, nonce, return_to, expires_at)
VALUES (
    sqlc.arg(state_hash), sqlc.arg(code_verifier), sqlc.arg(nonce), sqlc.arg(return_to),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
);

-- name: TakeLoginFlow :one
-- Deletes and returns an unexpired flow in one statement: a state works once.
DELETE FROM staff.login_flows
WHERE state_hash = sqlc.arg(state_hash) AND expires_at > now()
RETURNING code_verifier, nonce, return_to;

-- name: UpsertIdentity :one
INSERT INTO staff.identities (issuer, subject, email, display_name)
VALUES (sqlc.arg(issuer), sqlc.arg(subject), sqlc.arg(email), sqlc.arg(display_name))
ON CONFLICT (issuer, subject) DO UPDATE
SET email = EXCLUDED.email, display_name = EXCLUDED.display_name, last_login_at = now()
RETURNING id;

-- name: InsertSession :exec
INSERT INTO staff.sessions (identity_id, token_hash, auth_time, idle_expires_at, absolute_expires_at)
VALUES (
    sqlc.arg(identity_id), sqlc.arg(token_hash), sqlc.narg(auth_time),
    now() + make_interval(secs => sqlc.arg(idle_seconds)::double precision),
    now() + make_interval(secs => sqlc.arg(absolute_seconds)::double precision)
);

-- name: GetActiveSession :one
SELECT
    s.id,
    i.id AS identity_id,
    i.email,
    i.display_name,
    s.auth_time,
    (now() - s.last_seen_at) > interval '1 minute' AS needs_touch
FROM staff.sessions s
JOIN staff.identities i ON i.id = s.identity_id
WHERE s.token_hash = sqlc.arg(token_hash)
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > now()
  AND s.absolute_expires_at > now();

-- name: TouchSession :exec
-- Slides the idle expiry, never past the absolute expiry.
UPDATE staff.sessions
SET last_seen_at = now(),
    idle_expires_at = LEAST(now() + make_interval(secs => sqlc.arg(idle_seconds)::double precision), absolute_expires_at)
WHERE id = sqlc.arg(id);

-- name: RevokeSession :exec
UPDATE staff.sessions SET revoked_at = now()
WHERE token_hash = sqlc.arg(token_hash) AND revoked_at IS NULL;

-- name: RevokeIdentitySessions :exec
-- Ends every live session of one identity (sign out everywhere, kill switch).
UPDATE staff.sessions SET revoked_at = now()
WHERE identity_id = sqlc.arg(identity_id) AND revoked_at IS NULL;

-- name: RevokeSubjectSessions :one
-- Ends every live session of the identity the IdP knows as (issuer, subject),
-- for OIDC back-channel logout. Returns the identity ID; no row if unknown.
WITH target AS (
    SELECT id FROM staff.identities WHERE issuer = sqlc.arg(issuer) AND subject = sqlc.arg(subject)
), revoked AS (
    UPDATE staff.sessions SET revoked_at = now()
    WHERE identity_id = (SELECT id FROM target) AND revoked_at IS NULL
)
SELECT id FROM target;

-- Staff roles and audit (P2.3).

-- name: ListStaffRoles :many
SELECT role FROM staff.role_assignments WHERE identity_id = sqlc.arg(identity_id) ORDER BY role;

-- name: ListStaffMembers :many
-- One page by (email, id) after an optional cursor. search matches the name or email.
SELECT i.id, i.email, i.display_name, i.last_login_at,
       coalesce(array_agg(r.role ORDER BY r.role) FILTER (WHERE r.role IS NOT NULL), '{}')::text[] AS roles
FROM staff.identities i
LEFT JOIN staff.role_assignments r ON r.identity_id = i.id
WHERE (sqlc.narg(after_key)::text IS NULL OR (i.email, i.id) > (sqlc.narg(after_key)::text, sqlc.narg(after_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR i.email ILIKE sqlc.arg(search)::text OR i.display_name ILIKE sqlc.arg(search)::text)
GROUP BY i.id
ORDER BY i.email, i.id
LIMIT sqlc.arg(max_rows);

-- name: StaffIdentityExists :one
SELECT EXISTS (SELECT 1 FROM staff.identities WHERE id = sqlc.arg(identity_id));

-- name: GrantStaffRole :execrows
INSERT INTO staff.role_assignments (identity_id, role, granted_by)
VALUES (sqlc.arg(identity_id), sqlc.arg(role), sqlc.arg(granted_by))
ON CONFLICT DO NOTHING;

-- name: RevokeStaffRole :execrows
DELETE FROM staff.role_assignments WHERE identity_id = sqlc.arg(identity_id) AND role = sqlc.arg(role);

-- name: InsertStaffAuditEvent :exec
INSERT INTO staff.audit_events (actor_id, action, outcome, target_type, target_id, request_id)
VALUES (sqlc.narg(actor_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.narg(target_type), sqlc.narg(target_id), sqlc.arg(request_id));

-- Platform telemetry totals (ADR-0017 §10): no tenant identifiers exist in this table.
-- name: PlatformUsage :many
SELECT day, active_installs, apps, orgs, computed_at FROM telemetry_platform_daily
WHERE day >= sqlc.arg(since)::date ORDER BY day;

-- Staff finance (ADR-0019 §7): plans, subscription states and webhook status.
-- No customer names, emails, payloads or payment data are read here.

-- name: StaffListPlans :many
-- Every plan version. Not paged: a fixed catalog of a few plans, capped all the same.
SELECT * FROM plans ORDER BY code, version DESC LIMIT 500;

-- name: StaffGetPlan :one
SELECT * FROM plans WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: StaffInsertPlan :one
INSERT INTO plans (code, version, name, price_cents, max_apps, monthly_activations, seats, retention_days, provider_price_id, proposed_by)
SELECT sqlc.arg(code), coalesce(max(version), 0) + 1, sqlc.arg(name), sqlc.arg(price_cents), sqlc.arg(max_apps),
       sqlc.arg(monthly_activations), sqlc.arg(seats), sqlc.arg(retention_days), sqlc.narg(provider_price_id), sqlc.arg(proposed_by)
FROM plans WHERE code = sqlc.arg(code)
RETURNING *;

-- name: StaffPublishPlan :execrows
UPDATE plans SET status = 'published', approved_by = sqlc.arg(approved_by), published_at = now()
WHERE id = sqlc.arg(id) AND status = 'draft' AND proposed_by IS DISTINCT FROM sqlc.arg(approved_by);

-- name: StaffSetPlanPrice :execrows
UPDATE plans SET provider_price_id = sqlc.arg(provider_price_id)
WHERE id = sqlc.arg(id) AND provider_price_id IS NULL AND price_cents > 0;

-- name: StaffListSubscriptions :many
SELECT s.org_id, p.code, p.version, p.price_cents, s.status, s.period_end, s.past_due_since, s.cancel_at, s.updated_at
FROM subscriptions s JOIN plans p ON p.id = s.plan_id
ORDER BY s.updated_at DESC LIMIT 200;

-- name: StaffRecentAdjustments :many
SELECT org_id, provider_adjustment_id, provider_transaction_id, action, status, currency, total_minor, provider_updated_at
FROM billing_adjustments ORDER BY provider_updated_at DESC LIMIT 50;

-- name: StaffListBillingEvents :many
-- One page, most recently received first by (received_at, event_id). search
-- matches the event type, event ID or error.
SELECT event_id, event_type, occurred_at, received_at, status, error, attempts, processed_at FROM billing_events
WHERE (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.narg(before_time)::timestamptz IS NULL
       OR (received_at, event_id) < (sqlc.narg(before_time)::timestamptz, sqlc.narg(before_key)::text))
  AND (sqlc.arg(search)::text = '' OR event_type ILIKE sqlc.arg(search)::text
       OR event_id ILIKE sqlc.arg(search)::text OR error ILIKE sqlc.arg(search)::text)
ORDER BY received_at DESC, event_id DESC
LIMIT sqlc.arg(max_rows);

-- name: StaffRetryBillingEvent :execrows
UPDATE billing_events SET status = 'pending' WHERE event_id = sqlc.arg(event_id) AND status = 'failed';
