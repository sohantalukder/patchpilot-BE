-- P12: the customer's IdP username (preferred_username), shown in Settings >
-- Account next to the name and email. Updated on every sign-in.

-- +goose Up
ALTER TABLE auth.identities ADD COLUMN username text NOT NULL DEFAULT '';
GRANT UPDATE (username) ON auth.identities TO pp_customer_api;

-- +goose Down
REVOKE UPDATE (username) ON auth.identities FROM pp_customer_api;
ALTER TABLE auth.identities DROP COLUMN username;
