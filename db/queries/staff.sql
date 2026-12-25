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

-- Staff roles and audit (P2.3).

-- name: ListStaffRoles :many
SELECT role FROM staff.role_assignments WHERE identity_id = sqlc.arg(identity_id) ORDER BY role;

-- name: ListStaffMembers :many
SELECT i.id, i.email, i.display_name, i.last_login_at,
       coalesce(array_agg(r.role ORDER BY r.role) FILTER (WHERE r.role IS NOT NULL), '{}')::text[] AS roles
FROM staff.identities i
LEFT JOIN staff.role_assignments r ON r.identity_id = i.id
GROUP BY i.id
ORDER BY i.email, i.id;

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
