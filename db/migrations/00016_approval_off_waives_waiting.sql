-- Turning a channel's approval off waives it for the deployments waiting on
-- that channel (founder, 2026-12-25; ADR-0015 amendment). They become
-- approved without approval, like a deployment created with approval off;
-- nobody is recorded as their approver, so the two-person rule is untouched.

-- +goose Up
GRANT UPDATE (approval_required) ON deployments TO pp_customer_api;

-- +goose Down
REVOKE UPDATE (approval_required) ON deployments FROM pp_customer_api;
