-- P12: whether a customer's latest sign-in proved a second factor (ID token
-- amr, RFC 8176). Shown as "Two-factor authentication: on/off" in Settings,
-- as of that sign-in. The factor itself lives at the IdP (ADR-0003).

-- +goose Up
ALTER TABLE auth.identities ADD COLUMN two_factor boolean NOT NULL DEFAULT false;
GRANT UPDATE (two_factor) ON auth.identities TO pp_customer_api;

-- +goose Down
REVOKE UPDATE (two_factor) ON auth.identities FROM pp_customer_api;
ALTER TABLE auth.identities DROP COLUMN two_factor;
