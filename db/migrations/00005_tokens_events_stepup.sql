-- P2.4: scoped API tokens for the CLI and CI, sign-in audit events, and the
-- authentication time on sessions for step-up checks.
--
-- API tokens are tenant rows (ADR-0004). Before a token is authenticated its
-- organization is unknown, so one more transaction-local setting,
-- app.api_token_hash (hex SHA-256 of the presented token), makes that single
-- token row readable, exactly like app.invite_hash for invitations.

-- +goose Up
CREATE TABLE api_tokens (
    id           uuid NOT NULL DEFAULT uuidv7(),
    org_id       uuid NOT NULL REFERENCES organizations (id),
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    prefix       text NOT NULL CHECK (prefix ~ '^ppat_[A-Za-z0-9_-]{8}$'),
    token_hash   bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    scopes       text[] NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read']::text[]),
    created_by   uuid NOT NULL REFERENCES auth.identities (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    CHECK (expires_at > created_at AND expires_at <= created_at + interval '366 days')
);

ALTER TABLE api_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY api_tokens_tenant ON api_tokens
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY api_tokens_by_hash ON api_tokens FOR SELECT
    USING (token_hash = decode(NULLIF(current_setting('app.api_token_hash', true), ''), 'hex'));

GRANT SELECT, INSERT ON api_tokens TO pp_customer_api;
GRANT UPDATE (last_used_at, revoked_at) ON api_tokens TO pp_customer_api;

-- Customer sign-in and sign-out events. Global (not tenant) rows, append-only
-- for the customer role; IDs only.
CREATE TABLE auth.events (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    identity_id uuid REFERENCES auth.identities (id),
    action      text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 100),
    outcome     text NOT NULL CHECK (outcome IN ('success', 'denied', 'failure')),
    request_id  text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 64)
);
CREATE INDEX auth_events_time ON auth.events (occurred_at DESC);
GRANT SELECT, INSERT ON auth.events TO pp_customer_api;

-- When the person last authenticated at the IdP (ID token auth_time). Staff
-- step-up checks it; NULL never counts as recent.
ALTER TABLE auth.sessions ADD COLUMN auth_time timestamptz;
ALTER TABLE staff.sessions ADD COLUMN auth_time timestamptz;

-- +goose Down
ALTER TABLE staff.sessions DROP COLUMN auth_time;
ALTER TABLE auth.sessions DROP COLUMN auth_time;
DROP TABLE auth.events;
DROP TABLE api_tokens;
