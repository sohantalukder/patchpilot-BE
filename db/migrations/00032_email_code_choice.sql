-- P12: each customer chooses whether ordinary sign-ins ask for the emailed
-- code (founder decision 2026-12-26, ADR-0003 amendment 3e). On by default.
-- A step-up sign-in (approvals, exports, support access, turning on two-factor)
-- always asks for it, so login flows remember whether they are a step-up.

-- +goose Up
ALTER TABLE auth.identities ADD COLUMN email_code_off boolean NOT NULL DEFAULT false;
GRANT UPDATE (email_code_off) ON auth.identities TO pp_customer_api;
ALTER TABLE auth.login_flows ADD COLUMN step_up boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE auth.login_flows DROP COLUMN step_up;
REVOKE UPDATE (email_code_off) ON auth.identities FROM pp_customer_api;
ALTER TABLE auth.identities DROP COLUMN email_code_off;
