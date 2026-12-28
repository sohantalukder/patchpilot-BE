-- P12 slice 4: sealing-key rotation (docs/ops/key-rotation.md). While a
-- previous key is configured, the worker re-seals webhook secrets and store
-- credentials under the current key, one organization at a time in its tenant
-- context, so the existing tenant policies apply. It already reads both
-- columns; this lets it rewrite only those columns.

-- +goose Up
GRANT UPDATE (secret_sealed) ON webhook_endpoints TO pp_worker;
GRANT UPDATE (credential_sealed) ON store_connections TO pp_worker;

-- +goose Down
REVOKE UPDATE (credential_sealed) ON store_connections FROM pp_worker;
REVOKE UPDATE (secret_sealed) ON webhook_endpoints FROM pp_worker;
