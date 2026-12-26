-- Customer sign-in queries (P2.1). Every expiry comparison uses the database
-- clock (now()), so app and database clocks never disagree.

-- name: DeleteExpiredLoginFlows :exec
DELETE FROM auth.login_flows WHERE expires_at <= now();

-- name: InsertLoginFlow :exec
INSERT INTO auth.login_flows (state_hash, code_verifier, nonce, return_to, expires_at)
VALUES (
    sqlc.arg(state_hash), sqlc.arg(code_verifier), sqlc.arg(nonce), sqlc.arg(return_to),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
);

-- name: TakeLoginFlow :one
-- Deletes and returns an unexpired flow in one statement: a state works once.
DELETE FROM auth.login_flows
WHERE state_hash = sqlc.arg(state_hash) AND expires_at > now()
RETURNING code_verifier, nonce, return_to;

-- name: UpsertIdentity :one
INSERT INTO auth.identities (issuer, subject, email, display_name, two_factor, username)
VALUES (sqlc.arg(issuer), sqlc.arg(subject), sqlc.arg(email), sqlc.arg(display_name), sqlc.arg(two_factor), sqlc.arg(username))
ON CONFLICT (issuer, subject) DO UPDATE
SET email = EXCLUDED.email, display_name = EXCLUDED.display_name, two_factor = EXCLUDED.two_factor,
    username = EXCLUDED.username, last_login_at = now()
RETURNING id;

-- name: InsertSession :exec
INSERT INTO auth.sessions (identity_id, token_hash, auth_time, idle_expires_at, absolute_expires_at)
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
    i.two_factor,
    i.username,
    s.auth_time,
    (now() - s.last_seen_at) > interval '1 minute' AS needs_touch
FROM auth.sessions s
JOIN auth.identities i ON i.id = s.identity_id
WHERE s.token_hash = sqlc.arg(token_hash)
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > now()
  AND s.absolute_expires_at > now();

-- name: TouchSession :exec
-- Slides the idle expiry, never past the absolute expiry.
UPDATE auth.sessions
SET last_seen_at = now(),
    idle_expires_at = LEAST(now() + make_interval(secs => sqlc.arg(idle_seconds)::double precision), absolute_expires_at)
WHERE id = sqlc.arg(id);

-- name: RevokeSession :exec
UPDATE auth.sessions SET revoked_at = now()
WHERE token_hash = sqlc.arg(token_hash) AND revoked_at IS NULL;

-- name: RevokeIdentitySessions :exec
-- Ends every live session of one identity (sign out everywhere, kill switch).
UPDATE auth.sessions SET revoked_at = now()
WHERE identity_id = sqlc.arg(identity_id) AND revoked_at IS NULL;

-- name: RevokeSubjectSessions :one
-- Ends every live session of the identity the IdP knows as (issuer, subject),
-- for OIDC back-channel logout. Returns the identity ID; no row if unknown.
WITH target AS (
    SELECT id FROM auth.identities WHERE issuer = sqlc.arg(issuer) AND subject = sqlc.arg(subject)
), revoked AS (
    UPDATE auth.sessions SET revoked_at = now()
    WHERE identity_id = (SELECT id FROM target) AND revoked_at IS NULL
)
SELECT id FROM target;

-- name: InsertEvent :exec
-- Sign-in and sign-out events (P2.4). IDs only.
INSERT INTO auth.events (identity_id, action, outcome, request_id)
VALUES (sqlc.narg(identity_id), sqlc.arg(action), sqlc.arg(outcome), sqlc.arg(request_id));
