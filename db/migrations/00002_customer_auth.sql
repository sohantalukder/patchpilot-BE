-- Customer sign-in (P2.1): identities, single-use login flows and server-side
-- sessions. These rows are global, not tenant-owned, so they live in schema
-- `auth` instead of `public` (where every table has forced tenant RLS), and only
-- the customer API role can reach them. Only SHA-256 hashes of state values and
-- session tokens are stored.

-- +goose Up
CREATE SCHEMA auth;
REVOKE ALL ON SCHEMA auth FROM PUBLIC;
GRANT USAGE ON SCHEMA auth TO pp_customer_api;

CREATE TABLE auth.identities (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    issuer        text NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 512),
    subject       text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    email         text NOT NULL DEFAULT '' CHECK (char_length(email) <= 320),
    display_name  text NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 200),
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (issuer, subject)
);

CREATE TABLE auth.login_flows (
    state_hash    bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    code_verifier text NOT NULL CHECK (char_length(code_verifier) BETWEEN 43 AND 128),
    nonce         text NOT NULL CHECK (char_length(nonce) BETWEEN 16 AND 128),
    return_to     text NOT NULL CHECK (char_length(return_to) BETWEEN 1 AND 2048),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX login_flows_expires_at ON auth.login_flows (expires_at);

CREATE TABLE auth.sessions (
    id                  uuid PRIMARY KEY DEFAULT uuidv7(),
    identity_id         uuid NOT NULL REFERENCES auth.identities (id),
    token_hash          bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at          timestamptz NOT NULL DEFAULT now(),
    last_seen_at        timestamptz NOT NULL DEFAULT now(),
    idle_expires_at     timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    revoked_at          timestamptz,
    CHECK (idle_expires_at <= absolute_expires_at)
);
CREATE INDEX sessions_identity_id ON auth.sessions (identity_id);

GRANT SELECT, INSERT ON auth.identities TO pp_customer_api;
GRANT UPDATE (email, display_name, last_login_at) ON auth.identities TO pp_customer_api;
GRANT SELECT, INSERT, DELETE ON auth.login_flows TO pp_customer_api;
GRANT SELECT, INSERT ON auth.sessions TO pp_customer_api;
GRANT UPDATE (last_seen_at, idle_expires_at, revoked_at) ON auth.sessions TO pp_customer_api;

-- +goose Down
DROP TABLE auth.sessions;
DROP TABLE auth.login_flows;
DROP TABLE auth.identities;
DROP SCHEMA auth;
