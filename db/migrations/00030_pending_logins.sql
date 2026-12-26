-- P12: email one-time codes on every customer sign-in (founder decision
-- 2026-12-26, ADR-0003 amendment). A sign-in that proved no second factor at
-- the IdP waits here until the person enters the code PatchPilot emailed.
-- Only hashes are stored; rows expire after 15 minutes.

-- +goose Up
CREATE TABLE auth.pending_logins (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    token_hash    bytea NOT NULL UNIQUE,
    identity_id   uuid NOT NULL REFERENCES auth.identities (id) ON DELETE CASCADE,
    auth_time     timestamptz,
    return_to     text NOT NULL,
    code_hash     bytea NOT NULL,
    code_expires_at timestamptz NOT NULL,
    attempts      integer NOT NULL DEFAULT 0,
    sends         integer NOT NULL DEFAULT 1,
    last_sent_at  timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX pending_logins_expires ON auth.pending_logins (expires_at);
GRANT SELECT, INSERT, DELETE ON auth.pending_logins TO pp_customer_api;
GRANT UPDATE (code_hash, code_expires_at, attempts, sends, last_sent_at) ON auth.pending_logins TO pp_customer_api;

-- +goose Down
DROP TABLE auth.pending_logins;
