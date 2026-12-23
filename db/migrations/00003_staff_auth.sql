-- Staff sign-in (P2.2): the staff mirror of P2.1. Staff identities, login
-- flows and sessions live in schema `staff`, reachable only by the admin API
-- role, so a customer session can never be presented to admin-api (or the
-- reverse) and neither API role can read the other's tables (ADR-0003).

-- +goose Up
CREATE SCHEMA staff;
REVOKE ALL ON SCHEMA staff FROM PUBLIC;
GRANT USAGE ON SCHEMA staff TO pp_admin_api;

CREATE TABLE staff.identities (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    issuer        text NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 512),
    subject       text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    email         text NOT NULL DEFAULT '' CHECK (char_length(email) <= 320),
    display_name  text NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 200),
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (issuer, subject)
);

CREATE TABLE staff.login_flows (
    state_hash    bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    code_verifier text NOT NULL CHECK (char_length(code_verifier) BETWEEN 43 AND 128),
    nonce         text NOT NULL CHECK (char_length(nonce) BETWEEN 16 AND 128),
    return_to     text NOT NULL CHECK (char_length(return_to) BETWEEN 1 AND 2048),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX login_flows_expires_at ON staff.login_flows (expires_at);

CREATE TABLE staff.sessions (
    id                  uuid PRIMARY KEY DEFAULT uuidv7(),
    identity_id         uuid NOT NULL REFERENCES staff.identities (id),
    token_hash          bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at          timestamptz NOT NULL DEFAULT now(),
    last_seen_at        timestamptz NOT NULL DEFAULT now(),
    idle_expires_at     timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    revoked_at          timestamptz,
    CHECK (idle_expires_at <= absolute_expires_at)
);
CREATE INDEX sessions_identity_id ON staff.sessions (identity_id);

GRANT SELECT, INSERT ON staff.identities TO pp_admin_api;
GRANT UPDATE (email, display_name, last_login_at) ON staff.identities TO pp_admin_api;
GRANT SELECT, INSERT, DELETE ON staff.login_flows TO pp_admin_api;
GRANT SELECT, INSERT ON staff.sessions TO pp_admin_api;
GRANT UPDATE (last_seen_at, idle_expires_at, revoked_at) ON staff.sessions TO pp_admin_api;

-- +goose Down
DROP TABLE staff.sessions;
DROP TABLE staff.login_flows;
DROP TABLE staff.identities;
DROP SCHEMA staff;
