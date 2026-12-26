-- Customer sign-in queries (P2.1). Every expiry comparison uses the database
-- clock (now()), so app and database clocks never disagree.

-- name: DeleteExpiredLoginFlows :exec
DELETE FROM auth.login_flows WHERE expires_at <= now();

-- name: InsertLoginFlow :exec
INSERT INTO auth.login_flows (state_hash, code_verifier, nonce, return_to, step_up, expires_at)
VALUES (
    sqlc.arg(state_hash), sqlc.arg(code_verifier), sqlc.arg(nonce), sqlc.arg(return_to), sqlc.arg(step_up),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
);

-- name: TakeLoginFlow :one
-- Deletes and returns an unexpired flow in one statement: a state works once.
DELETE FROM auth.login_flows
WHERE state_hash = sqlc.arg(state_hash) AND expires_at > now()
RETURNING code_verifier, nonce, return_to, step_up;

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
    i.email_code_off,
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

-- Email one-time codes (P12). Every comparison uses the database clock.

-- name: DeleteExpiredPendingLogins :exec
DELETE FROM auth.pending_logins WHERE expires_at <= now();

-- name: InsertPendingLogin :one
INSERT INTO auth.pending_logins (token_hash, identity_id, auth_time, return_to, code_hash, refresh_token_id, refresh_token_sealed, code_expires_at, expires_at)
VALUES (
    sqlc.arg(token_hash), sqlc.arg(identity_id), sqlc.narg(auth_time), sqlc.arg(return_to), sqlc.arg(code_hash),
    sqlc.narg(refresh_token_id), sqlc.narg(refresh_token_sealed),
    now() + make_interval(secs => sqlc.arg(code_ttl_seconds)::double precision),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
)
RETURNING id;

-- name: AttemptPendingLogin :one
-- Counts one attempt and returns what checking it needs; no row once the
-- pending sign-in has expired or used every attempt.
UPDATE auth.pending_logins p SET attempts = attempts + 1
WHERE p.token_hash = sqlc.arg(token_hash) AND p.expires_at > now() AND p.attempts < sqlc.arg(max_attempts)::integer
RETURNING p.id, p.identity_id, p.auth_time, p.return_to, p.code_hash, p.code_expires_at > now() AS code_live, p.attempts,
          p.refresh_token_id, p.refresh_token_sealed;

-- name: DeletePendingLogin :exec
DELETE FROM auth.pending_logins WHERE id = sqlc.arg(id);

-- name: ResendPendingLoginCode :one
-- Replaces the code if resends remain and the last one is old enough.
UPDATE auth.pending_logins p
SET code_hash = sqlc.arg(code_hash), sends = sends + 1, last_sent_at = now(), attempts = 0,
    code_expires_at = now() + make_interval(secs => sqlc.arg(code_ttl_seconds)::double precision)
FROM auth.identities i
WHERE p.token_hash = sqlc.arg(token_hash) AND i.id = p.identity_id AND p.expires_at > now()
  AND p.sends < sqlc.arg(max_sends)::integer
  AND p.last_sent_at < now() - make_interval(secs => sqlc.arg(min_gap_seconds)::double precision)
RETURNING p.id, i.id AS identity_id, i.email;

-- name: GetPendingLogin :one
SELECT p.id, i.email, p.code_expires_at, p.sends, p.attempts,
       (p.last_sent_at + make_interval(secs => sqlc.arg(min_gap_seconds)::double precision))::timestamptz AS resend_at
FROM auth.pending_logins p JOIN auth.identities i ON i.id = p.identity_id
WHERE p.token_hash = sqlc.arg(token_hash) AND p.expires_at > now();

-- name: InsertRefreshToken :exec
INSERT INTO auth.idp_refresh_tokens (id, session_id, sealed)
SELECT sqlc.arg(id), s.id, sqlc.arg(sealed) FROM auth.sessions s WHERE s.token_hash = sqlc.arg(session_token_hash);

-- name: GetRefreshToken :one
-- Only a live session's token.
SELECT t.id, t.sealed
FROM auth.idp_refresh_tokens t JOIN auth.sessions s ON s.id = t.session_id
WHERE s.token_hash = sqlc.arg(session_token_hash) AND s.revoked_at IS NULL
  AND s.idle_expires_at > now() AND s.absolute_expires_at > now();

-- name: UpdateRefreshToken :exec
UPDATE auth.idp_refresh_tokens SET sealed = sqlc.arg(sealed), updated_at = now() WHERE id = sqlc.arg(id);

-- name: DeleteRefreshToken :exec
DELETE FROM auth.idp_refresh_tokens WHERE id = sqlc.arg(id);

-- name: SetIdentityProfile :exec
UPDATE auth.identities SET display_name = sqlc.arg(display_name), username = sqlc.arg(username) WHERE id = sqlc.arg(id);

-- name: GetEmailCodeOff :one
SELECT email_code_off FROM auth.identities WHERE id = sqlc.arg(id);

-- name: SetEmailCodeOff :exec
UPDATE auth.identities SET email_code_off = sqlc.arg(email_code_off) WHERE id = sqlc.arg(id);
