-- P10.2: data schemas, revisions, resources and data deployments (ADR-0028).
-- A schema never changes; a new major replaces it. A revision is drafted with
-- server-built manifest bytes and signed by the customer, like an update.
-- Resources are artifacts of kind data_resource. Data deployments reuse the
-- deployment tables: a target, deployment or step has either the code key
-- (runtime_id, update_id) or the data key (schema_id, revision_id).

-- +goose Up
CREATE TABLE data_schemas (
    id              uuid NOT NULL DEFAULT uuidv7(),
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    name            text NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,38}$'),
    major           integer NOT NULL CHECK (major BETWEEN 1 AND 1000000),
    -- Key definitions, checked by the customer API (ADR-0028 §1).
    keys            jsonb NOT NULL CHECK (jsonb_typeof(keys) = 'array' AND jsonb_array_length(keys) <= 500),
    created_by_type text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by      uuid NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, id),
    UNIQUE (org_id, app_id, name, major),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

CREATE TABLE data_revisions (
    id              uuid NOT NULL,
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    platform        text NOT NULL CHECK (platform IN ('android', 'ios')),
    schema_id       uuid NOT NULL,
    number          integer NOT NULL CHECK (number >= 1),
    status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'signed')),
    -- The manifest bytes to sign. 768 KiB keeps the base64 envelope under 1 MiB.
    payload         bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 786432),
    payload_sha256  text NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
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
    UNIQUE (org_id, app_id, platform, schema_id, id),
    UNIQUE (org_id, app_id, number),
    FOREIGN KEY (org_id, app_id, schema_id) REFERENCES data_schemas (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, root_version) REFERENCES app_roots (org_id, app_id, version),
    CHECK ((status = 'signed') = (envelope IS NOT NULL AND root_version IS NOT NULL AND signed_at IS NOT NULL
                                  AND signer_keyids IS NOT NULL AND cardinality(signer_keyids) BETWEEN 1 AND 4))
);
CREATE INDEX data_revisions_app_time ON data_revisions (org_id, app_id, created_at DESC);

-- +goose StatementBegin
CREATE FUNCTION data_revisions_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'signed' THEN
        RAISE EXCEPTION 'signed data revisions are immutable' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER data_revisions_guard BEFORE UPDATE ON data_revisions FOR EACH ROW EXECUTE FUNCTION data_revisions_guard();

ALTER TABLE data_schemas ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_schemas FORCE ROW LEVEL SECURITY;
CREATE POLICY data_schemas_tenant ON data_schemas
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE data_revisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_revisions FORCE ROW LEVEL SECURITY;
CREATE POLICY data_revisions_tenant ON data_revisions
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

-- Schemas are insert-only; only signing fills a revision's signature columns.
GRANT SELECT, INSERT ON data_schemas TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (status, envelope, root_version, signer_keyids, signed_at) ON data_revisions TO pp_customer_api;
GRANT SELECT (id, org_id, app_id, name, major) ON data_schemas TO pp_delivery_api;
GRANT SELECT (id, org_id, app_id, platform, schema_id, status, payload, envelope) ON data_revisions TO pp_delivery_api;

-- Resources: artifacts of kind data_resource with a declared, non-executable content type.
ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check CHECK (kind IN ('hermes_bundle', 'asset', 'data_resource'));
ALTER TABLE artifacts ADD COLUMN content_type text
    CHECK (content_type IN ('application/json', 'text/plain', 'image/png', 'image/jpeg', 'image/webp', 'image/svg+xml'));
ALTER TABLE artifacts ADD CONSTRAINT artifacts_data_resource CHECK ((kind = 'data_resource') = (content_type IS NOT NULL)
    AND (kind <> 'data_resource' OR size_bytes <= 10485760));
GRANT UPDATE (content_type) ON artifacts TO pp_customer_api;

-- Targets: a code target keys on the runtime, a data target on the schema.
ALTER TABLE deployments DROP CONSTRAINT deployments_org_id_app_id_platform_runtime_id_channel_id_fkey;
ALTER TABLE deployment_steps DROP CONSTRAINT deployment_steps_org_id_app_id_platform_runtime_id_channel_fkey;
ALTER TABLE deployment_targets DROP CONSTRAINT deployment_targets_pkey;
ALTER TABLE deployment_targets
    ALTER COLUMN runtime_id DROP NOT NULL,
    ADD COLUMN track text NOT NULL DEFAULT 'code' CHECK (track IN ('code', 'data')),
    ADD COLUMN schema_id uuid,
    ADD CONSTRAINT deployment_targets_code_key UNIQUE (org_id, app_id, platform, runtime_id, channel_id),
    ADD CONSTRAINT deployment_targets_data_key UNIQUE (org_id, app_id, platform, schema_id, channel_id),
    ADD CONSTRAINT deployment_targets_schema_fkey FOREIGN KEY (org_id, app_id, schema_id) REFERENCES data_schemas (org_id, app_id, id),
    ADD CONSTRAINT deployment_targets_track CHECK (CASE track WHEN 'code' THEN runtime_id IS NOT NULL AND schema_id IS NULL
                                                             ELSE runtime_id IS NULL AND schema_id IS NOT NULL END);

ALTER TABLE deployments
    ALTER COLUMN runtime_id DROP NOT NULL,
    ALTER COLUMN update_id DROP NOT NULL,
    ADD COLUMN schema_id uuid,
    ADD COLUMN revision_id uuid,
    ADD CONSTRAINT deployments_code_target_fkey FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id),
    ADD CONSTRAINT deployments_data_target_fkey FOREIGN KEY (org_id, app_id, platform, schema_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, schema_id, channel_id),
    ADD CONSTRAINT deployments_revision_fkey FOREIGN KEY (org_id, app_id, platform, schema_id, revision_id)
        REFERENCES data_revisions (org_id, app_id, platform, schema_id, id),
    -- Exactly one of update_id and revision_id, with its target key; guardrails are for code only.
    ADD CONSTRAINT deployments_track CHECK (
        (update_id IS NOT NULL AND runtime_id IS NOT NULL AND revision_id IS NULL AND schema_id IS NULL)
        OR (update_id IS NULL AND runtime_id IS NULL AND revision_id IS NOT NULL AND schema_id IS NOT NULL
            AND guardrail_max_rollback_bp IS NULL));

ALTER TABLE deployment_steps
    ALTER COLUMN runtime_id DROP NOT NULL,
    ADD COLUMN schema_id uuid,
    ADD CONSTRAINT deployment_steps_code_target_fkey FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id),
    ADD CONSTRAINT deployment_steps_data_target_fkey FOREIGN KEY (org_id, app_id, platform, schema_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, schema_id, channel_id),
    ADD CONSTRAINT deployment_steps_track CHECK ((runtime_id IS NULL) <> (schema_id IS NULL));
CREATE UNIQUE INDEX deployment_steps_published_data_generation
    ON deployment_steps (org_id, app_id, platform, schema_id, channel_id, generation) WHERE status = 'published' AND schema_id IS NOT NULL;
CREATE INDEX deployment_steps_data_target_latest
    ON deployment_steps (org_id, app_id, platform, schema_id, channel_id, generation DESC) WHERE status = 'published' AND schema_id IS NOT NULL;

-- The staff support view (ADR-0020) lists data deployments by revision number, so staff can hold them.
GRANT SELECT (revision_id) ON deployments TO pp_admin_api;
GRANT SELECT (id, org_id, number) ON data_revisions TO pp_admin_api;
CREATE POLICY data_revisions_support ON data_revisions FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));
CREATE POLICY data_revisions_support_only ON data_revisions AS RESTRICTIVE FOR SELECT TO pp_admin_api USING (support_grant_allows(org_id));

-- Token scopes (ADR-0028 §8).
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write',
        'updates:write', 'deployments:write', 'data:read', 'data:write']::text[]);

-- Webhooks (ADR-0026): describe a data deployment by its revision and schema.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION webhook_from_audit() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    st   text;
    data jsonb;
BEGIN
    IF NEW.target_id IS NULL OR NOT EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = NEW.org_id) THEN
        RETURN NULL;
    END IF;
    SELECT d.state, jsonb_build_object(
        'deployment', jsonb_build_object('id', d.id, 'state', d.state, 'platform', d.platform, 'channel', c.name,
            'track', CASE WHEN d.revision_id IS NULL THEN 'code' ELSE 'data' END,
            'maxBasisPoints', d.max_basis_points,
            'guardrail', CASE WHEN d.guardrail_max_rollback_bp IS NULL THEN NULL ELSE jsonb_build_object(
                'maxRollbackBasisPoints', d.guardrail_max_rollback_bp, 'minStarts', d.guardrail_min_starts) END),
        'app', jsonb_build_object('id', a.id, 'name', a.name, 'slug', a.slug),
        'update', CASE WHEN u.id IS NULL THEN NULL ELSE jsonb_build_object('id', u.id, 'number', u.number) END,
        'revision', CASE WHEN r.id IS NULL THEN NULL ELSE jsonb_build_object('id', r.id, 'number', r.number,
            'schema', jsonb_build_object('name', s.name, 'major', s.major)) END,
        'actor', NEW.actor_type)
    INTO st, data
    FROM deployments d
    JOIN apps a ON a.org_id = d.org_id AND a.id = d.app_id
    JOIN channels c ON c.org_id = d.org_id AND c.id = d.channel_id
    LEFT JOIN updates u ON u.org_id = d.org_id AND u.id = d.update_id
    LEFT JOIN data_revisions r ON r.org_id = d.org_id AND r.id = d.revision_id
    LEFT JOIN data_schemas s ON s.org_id = d.org_id AND s.id = d.schema_id
    WHERE d.org_id = NEW.org_id AND d.id = NEW.target_id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM webhook_emit(NEW.org_id, CASE NEW.action
        WHEN 'deployment.approve' THEN 'deployment.approved'
        WHEN 'deployment.approval_waived' THEN 'deployment.approved'
        WHEN 'deployment.publish' THEN CASE WHEN st = 'withdrawn' THEN 'deployment.withdrawn' ELSE 'deployment.published' END
        WHEN 'deployment.pause' THEN 'deployment.paused'
        WHEN 'deployment.resume' THEN 'deployment.resumed'
        WHEN 'deployment.hold' THEN 'deployment.held'
        WHEN 'deployment.release' THEN 'deployment.released'
        WHEN 'deployment.auto_pause' THEN 'guardrail.paused'
    END, data, NULL);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- Rolling back removes P10.2 data: data deployments, revisions, schemas,
-- resources and tokens holding a data scope. The owner is subject to forced
-- RLS; lift it for this cleanup only.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION webhook_from_audit() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    st   text;
    data jsonb;
BEGIN
    IF NEW.target_id IS NULL OR NOT EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = NEW.org_id) THEN
        RETURN NULL;
    END IF;
    SELECT d.state, jsonb_build_object(
        'deployment', jsonb_build_object('id', d.id, 'state', d.state, 'platform', d.platform, 'channel', c.name,
            'maxBasisPoints', d.max_basis_points,
            'guardrail', CASE WHEN d.guardrail_max_rollback_bp IS NULL THEN NULL ELSE jsonb_build_object(
                'maxRollbackBasisPoints', d.guardrail_max_rollback_bp, 'minStarts', d.guardrail_min_starts) END),
        'app', jsonb_build_object('id', a.id, 'name', a.name, 'slug', a.slug),
        'update', jsonb_build_object('id', u.id, 'number', u.number),
        'actor', NEW.actor_type)
    INTO st, data
    FROM deployments d
    JOIN apps a ON a.org_id = d.org_id AND a.id = d.app_id
    JOIN channels c ON c.org_id = d.org_id AND c.id = d.channel_id
    JOIN updates u ON u.org_id = d.org_id AND u.id = d.update_id
    WHERE d.org_id = NEW.org_id AND d.id = NEW.target_id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM webhook_emit(NEW.org_id, CASE NEW.action
        WHEN 'deployment.approve' THEN 'deployment.approved'
        WHEN 'deployment.approval_waived' THEN 'deployment.approved'
        WHEN 'deployment.publish' THEN CASE WHEN st = 'withdrawn' THEN 'deployment.withdrawn' ELSE 'deployment.published' END
        WHEN 'deployment.pause' THEN 'deployment.paused'
        WHEN 'deployment.resume' THEN 'deployment.resumed'
        WHEN 'deployment.hold' THEN 'deployment.held'
        WHEN 'deployment.release' THEN 'deployment.released'
        WHEN 'deployment.auto_pause' THEN 'guardrail.paused'
    END, data, NULL);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE scopes && ARRAY['data:read', 'data:write']::text[];
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write', 'updates:write', 'deployments:write']::text[]);

DROP POLICY data_revisions_support_only ON data_revisions;
DROP POLICY data_revisions_support ON data_revisions;
REVOKE SELECT (revision_id) ON deployments FROM pp_admin_api;

ALTER TABLE deployment_holds NO FORCE ROW LEVEL SECURITY;
ALTER TABLE deployment_steps NO FORCE ROW LEVEL SECURITY;
ALTER TABLE deployments NO FORCE ROW LEVEL SECURITY;
ALTER TABLE deployment_targets NO FORCE ROW LEVEL SECURITY;
ALTER TABLE artifacts NO FORCE ROW LEVEL SECURITY;
DELETE FROM deployment_holds h USING deployments d WHERE d.id = h.deployment_id AND d.revision_id IS NOT NULL;
DELETE FROM deployment_steps WHERE schema_id IS NOT NULL;
DELETE FROM deployments WHERE revision_id IS NOT NULL;
DELETE FROM deployment_targets WHERE track = 'data';
DELETE FROM artifacts WHERE kind = 'data_resource';
ALTER TABLE artifacts FORCE ROW LEVEL SECURITY;
ALTER TABLE deployment_targets FORCE ROW LEVEL SECURITY;
ALTER TABLE deployments FORCE ROW LEVEL SECURITY;
ALTER TABLE deployment_steps FORCE ROW LEVEL SECURITY;
ALTER TABLE deployment_holds FORCE ROW LEVEL SECURITY;

DROP INDEX deployment_steps_data_target_latest;
DROP INDEX deployment_steps_published_data_generation;
ALTER TABLE deployment_steps
    DROP CONSTRAINT deployment_steps_track,
    DROP CONSTRAINT deployment_steps_data_target_fkey,
    DROP CONSTRAINT deployment_steps_code_target_fkey,
    DROP COLUMN schema_id,
    ALTER COLUMN runtime_id SET NOT NULL;
ALTER TABLE deployments
    DROP CONSTRAINT deployments_track,
    DROP CONSTRAINT deployments_revision_fkey,
    DROP CONSTRAINT deployments_data_target_fkey,
    DROP CONSTRAINT deployments_code_target_fkey,
    DROP COLUMN revision_id,
    DROP COLUMN schema_id,
    ALTER COLUMN update_id SET NOT NULL,
    ALTER COLUMN runtime_id SET NOT NULL;
ALTER TABLE deployment_targets
    DROP CONSTRAINT deployment_targets_track,
    DROP CONSTRAINT deployment_targets_schema_fkey,
    DROP CONSTRAINT deployment_targets_data_key,
    DROP CONSTRAINT deployment_targets_code_key,
    DROP COLUMN schema_id,
    DROP COLUMN track,
    ALTER COLUMN runtime_id SET NOT NULL,
    ADD CONSTRAINT deployment_targets_pkey PRIMARY KEY (org_id, app_id, platform, runtime_id, channel_id);
ALTER TABLE deployments ADD CONSTRAINT deployments_org_id_app_id_platform_runtime_id_channel_id_fkey
    FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id) REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id);
ALTER TABLE deployment_steps ADD CONSTRAINT deployment_steps_org_id_app_id_platform_runtime_id_channel_fkey
    FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id) REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id);

REVOKE UPDATE (content_type) ON artifacts FROM pp_customer_api;
ALTER TABLE artifacts DROP CONSTRAINT artifacts_data_resource;
ALTER TABLE artifacts DROP COLUMN content_type;
ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check CHECK (kind IN ('hermes_bundle', 'asset'));

DROP TABLE data_revisions;
DROP TABLE data_schemas;
DROP FUNCTION data_revisions_guard();
