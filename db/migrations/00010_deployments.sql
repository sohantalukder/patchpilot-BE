-- P5: deployments, approvals and signed steps (ADR-0015). A target is
-- (app, platform, runtime, channel) with one generation counter; publishing a
-- signed step advances it by exactly one under a row lock. Published steps
-- never change. The approver must be a different person from the requester.

-- +goose Up
ALTER TABLE channels ADD CONSTRAINT channels_org_app_id UNIQUE (org_id, app_id, id);

CREATE TABLE deployment_targets (
    org_id               uuid NOT NULL,
    app_id               uuid NOT NULL,
    platform             text NOT NULL,
    runtime_id           uuid NOT NULL,
    channel_id           uuid NOT NULL,
    generation           bigint NOT NULL DEFAULT 0 CHECK (generation >= 0),
    active_deployment_id uuid,
    PRIMARY KEY (org_id, app_id, platform, runtime_id, channel_id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id) REFERENCES runtimes (org_id, app_id, platform, id),
    FOREIGN KEY (org_id, app_id, channel_id) REFERENCES channels (org_id, app_id, id)
);

CREATE TABLE deployments (
    id                    uuid NOT NULL DEFAULT uuidv7(),
    org_id                uuid NOT NULL,
    app_id                uuid NOT NULL,
    platform              text NOT NULL,
    runtime_id            uuid NOT NULL,
    channel_id            uuid NOT NULL,
    update_id             uuid NOT NULL,
    state                 text NOT NULL CHECK (state IN ('awaiting_approval', 'approved', 'rejected', 'active', 'paused', 'superseded', 'withdrawn')),
    max_basis_points      integer NOT NULL CHECK (max_basis_points BETWEEN 1 AND 10000),
    rollout_seed          text NOT NULL CHECK (rollout_seed ~ '^[A-Za-z0-9_-]{16,128}$'),
    policy_version        integer NOT NULL CHECK (policy_version >= 1),
    -- The canonical approval request and its SHA-256, fixed at creation.
    approval_request      bytea NOT NULL CHECK (octet_length(approval_request) BETWEEN 1 AND 4096),
    approval_digest       text NOT NULL CHECK (approval_digest ~ '^[0-9a-f]{64}$'),
    approval_required     boolean NOT NULL,
    requested_by_type     text NOT NULL CHECK (requested_by_type IN ('identity', 'api_token')),
    requested_by          uuid NOT NULL,
    -- The person behind the request (for a token: its creator).
    requested_by_identity uuid NOT NULL,
    decided_by            uuid,
    decided_at            timestamptz,
    approval_expires_at   timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id),
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id),
    CHECK (decided_by IS NULL OR decided_by <> requested_by_identity),
    CHECK ((decided_by IS NULL) = (decided_at IS NULL)),
    CHECK (state <> 'awaiting_approval' OR approval_required),
    CHECK (NOT approval_required OR state IN ('awaiting_approval', 'rejected') OR decided_by IS NOT NULL)
);
CREATE INDEX deployments_app_time ON deployments (org_id, app_id, created_at DESC);

CREATE TABLE deployment_steps (
    id             uuid NOT NULL DEFAULT uuidv7(),
    org_id         uuid NOT NULL,
    app_id         uuid NOT NULL,
    deployment_id  uuid NOT NULL,
    platform       text NOT NULL,
    runtime_id     uuid NOT NULL,
    channel_id     uuid NOT NULL,
    generation     bigint NOT NULL CHECK (generation >= 1),
    action         text NOT NULL CHECK (action IN ('activate', 'withdraw')),
    basis_points   integer NOT NULL CHECK (basis_points BETWEEN 1 AND 10000),
    -- The deployment metadata bytes to sign (protocol limit 16 KiB for the envelope).
    payload        bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 8192),
    payload_sha256 text NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
    expires_at     timestamptz NOT NULL,
    status         text NOT NULL DEFAULT 'prepared' CHECK (status IN ('prepared', 'published', 'discarded')),
    envelope       bytea CHECK (octet_length(envelope) BETWEEN 1 AND 16384),
    root_version   bigint,
    signer_keyids  text[],
    published_at   timestamptz,
    created_by_type text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    FOREIGN KEY (org_id, app_id, deployment_id) REFERENCES deployments (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, platform, runtime_id, channel_id)
        REFERENCES deployment_targets (org_id, app_id, platform, runtime_id, channel_id),
    FOREIGN KEY (org_id, app_id, root_version) REFERENCES app_roots (org_id, app_id, version),
    CHECK ((status = 'published') = (envelope IS NOT NULL AND published_at IS NOT NULL AND root_version IS NOT NULL
                                     AND signer_keyids IS NOT NULL AND cardinality(signer_keyids) BETWEEN 1 AND 4)),
    CHECK (action = 'activate' OR basis_points = 10000)
);
-- One published document per target and generation.
CREATE UNIQUE INDEX deployment_steps_published_generation
    ON deployment_steps (org_id, app_id, platform, runtime_id, channel_id, generation) WHERE status = 'published';
CREATE INDEX deployment_steps_target_latest
    ON deployment_steps (org_id, app_id, platform, runtime_id, channel_id, generation DESC) WHERE status = 'published';

-- +goose StatementBegin
CREATE FUNCTION deployment_steps_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status <> 'prepared' THEN
        RAISE EXCEPTION 'published and discarded steps are immutable' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE FUNCTION deployment_targets_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.generation <> OLD.generation AND NEW.generation <> OLD.generation + 1 THEN
        RAISE EXCEPTION 'a target generation only advances by one' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER deployment_steps_guard BEFORE UPDATE ON deployment_steps FOR EACH ROW EXECUTE FUNCTION deployment_steps_guard();
CREATE TRIGGER deployment_targets_guard BEFORE UPDATE ON deployment_targets FOR EACH ROW EXECUTE FUNCTION deployment_targets_guard();

ALTER TABLE deployment_targets ENABLE ROW LEVEL SECURITY;
ALTER TABLE deployment_targets FORCE ROW LEVEL SECURITY;
CREATE POLICY deployment_targets_tenant ON deployment_targets
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE deployments ENABLE ROW LEVEL SECURITY;
ALTER TABLE deployments FORCE ROW LEVEL SECURITY;
CREATE POLICY deployments_tenant ON deployments
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE deployment_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE deployment_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY deployment_steps_tenant ON deployment_steps
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE (generation, active_deployment_id) ON deployment_targets TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (state, decided_by, decided_at, approval_expires_at) ON deployments TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (status, envelope, root_version, signer_keyids, published_at) ON deployment_steps TO pp_customer_api;

-- The public delivery API reads only what a check needs, inside the request's tenant context.
GRANT SELECT ON deployment_targets, deployments, deployment_steps, app_roots, update_artifacts TO pp_delivery_api;
GRANT SELECT (id, org_id, app_id, platform, runtime_id, status, payload, envelope) ON updates TO pp_delivery_api;
GRANT SELECT (id, org_id, app_id, name) ON channels TO pp_delivery_api;

ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write', 'updates:write', 'deployments:write']::text[]);

-- +goose Down
-- Rolling back removes P5 data, including tokens that hold the P5 scope.
-- The owner is subject to forced RLS too; lift it for this cleanup only.
ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE 'deployments:write' = ANY (scopes);
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write', 'updates:write']::text[]);
REVOKE SELECT ON app_roots, update_artifacts FROM pp_delivery_api;
REVOKE SELECT (id, org_id, app_id, platform, runtime_id, status, payload, envelope) ON updates FROM pp_delivery_api;
REVOKE SELECT (id, org_id, app_id, name) ON channels FROM pp_delivery_api;
DROP TABLE deployment_steps;
DROP TABLE deployments;
DROP TABLE deployment_targets;
DROP FUNCTION deployment_steps_guard();
DROP FUNCTION deployment_targets_guard();
ALTER TABLE channels DROP CONSTRAINT channels_org_app_id;
