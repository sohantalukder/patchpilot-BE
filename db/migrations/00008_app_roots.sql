-- P4.2: trust roots (ADR-0014). Each app has an append-only chain of signed
-- root documents; the customer API verifies each version against the one
-- before it before storing it. The server never holds a private key.

-- +goose Up
CREATE TABLE app_roots (
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    version         bigint NOT NULL CHECK (version >= 1),
    -- The DSSE envelope exactly as uploaded (at most 64 KiB, protocol limit).
    envelope        bytea NOT NULL CHECK (octet_length(envelope) BETWEEN 1 AND 65536),
    payload_sha256  text NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
    expires_at      timestamptz NOT NULL,
    created_by_type text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by      uuid NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, version),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    CHECK (expires_at > created_at)
);

ALTER TABLE app_roots ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_roots FORCE ROW LEVEL SECURITY;
CREATE POLICY app_roots_tenant ON app_roots
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

-- Append-only: no UPDATE or DELETE for any runtime role.
GRANT SELECT, INSERT ON app_roots TO pp_customer_api;

ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write']::text[]);

-- +goose Down
-- Rolling back removes P4.2 data, including tokens that hold the P4.2 scope.
-- The owner is subject to forced RLS too; lift it for this cleanup only
-- (the migration runs in one transaction).
ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE 'roots:write' = ANY (scopes);
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write']::text[]);
DROP TABLE app_roots;
