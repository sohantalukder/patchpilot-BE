-- P4.3: update drafts and content signatures (ADR-0014). The server builds a
-- manifest once and stores its exact bytes; the customer signs them locally.
-- A signed update never changes. Every artifact of an update belongs to the
-- same organization and app (composite foreign key).

-- +goose Up
ALTER TABLE artifacts ADD CONSTRAINT artifacts_org_app_id UNIQUE (org_id, app_id, id);

CREATE TABLE updates (
    id              uuid NOT NULL,
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    platform        text NOT NULL,
    runtime_id      uuid NOT NULL,
    format          text NOT NULL CHECK (format = 'rn-hermes-bundle-v1'),
    status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'signed')),
    -- The manifest bytes to sign. 768 KiB keeps the base64 envelope under 1 MiB.
    payload         bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 786432),
    payload_sha256  text NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
    artifact_count  integer NOT NULL CHECK (artifact_count BETWEEN 1 AND 2000),
    envelope        bytea CHECK (octet_length(envelope) BETWEEN 1 AND 1048576),
    root_version    bigint,
    signer_keyids   text[],
    signed_at       timestamptz,
    created_by_type text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by      uuid NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id) REFERENCES runtimes (org_id, app_id, platform, id),
    FOREIGN KEY (org_id, app_id, root_version) REFERENCES app_roots (org_id, app_id, version),
    CHECK ((status = 'signed') = (envelope IS NOT NULL AND root_version IS NOT NULL AND signed_at IS NOT NULL
                                  AND signer_keyids IS NOT NULL AND cardinality(signer_keyids) BETWEEN 1 AND 4))
);
CREATE INDEX updates_app_time ON updates (org_id, app_id, created_at DESC);

CREATE TABLE update_artifacts (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    update_id   uuid NOT NULL,
    path        text NOT NULL CHECK (octet_length(path) BETWEEN 1 AND 512),
    artifact_id uuid NOT NULL,
    PRIMARY KEY (org_id, update_id, path),
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, artifact_id) REFERENCES artifacts (org_id, app_id, id)
);

ALTER TABLE updates ENABLE ROW LEVEL SECURITY;
ALTER TABLE updates FORCE ROW LEVEL SECURITY;
CREATE POLICY updates_tenant ON updates
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE update_artifacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE update_artifacts FORCE ROW LEVEL SECURITY;
CREATE POLICY update_artifacts_tenant ON update_artifacts
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

-- +goose StatementBegin
CREATE FUNCTION updates_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'signed' THEN
        RAISE EXCEPTION 'signed updates are immutable' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER updates_guard BEFORE UPDATE ON updates FOR EACH ROW EXECUTE FUNCTION updates_guard();

-- The payload, target and format are never updatable; only signing fills the signature columns.
GRANT SELECT, INSERT, UPDATE (status, envelope, root_version, signer_keyids, signed_at) ON updates TO pp_customer_api;
GRANT SELECT, INSERT ON update_artifacts TO pp_customer_api;

ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write', 'updates:write']::text[]);

-- +goose Down
-- Rolling back removes P4.3 data, including tokens that hold the P4.3 scope.
-- The owner is subject to forced RLS too; lift it for this cleanup only.
ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE 'updates:write' = ANY (scopes);
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write']::text[]);
DROP TABLE update_artifacts;
DROP TABLE updates;
DROP FUNCTION updates_guard();
ALTER TABLE artifacts DROP CONSTRAINT artifacts_org_app_id;
