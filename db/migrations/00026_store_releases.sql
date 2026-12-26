-- P10.1: store release adapters (ADR-0031). store_connections holds one row
-- per app platform once anyone sets it up: the production approval switch
-- (on unless a row says otherwise) and, optionally, a sealed store key that
-- the worker uses for status syncs and queued actions. store_releases is
-- what the CLI reported or a sync read, one row per build and track.
-- store_actions are production steps waiting for, or holding, a second
-- member's approval, and the steps the worker runs with a stored key.

-- +goose Up
CREATE TABLE store_connections (
    id                  uuid NOT NULL DEFAULT uuidv7(),
    org_id              uuid NOT NULL,
    app_id              uuid NOT NULL,
    platform            text NOT NULL,
    kind                text NOT NULL CHECK (kind IN ('google_play', 'app_store_connect')),
    -- AES-256-GCM over the store key (Play service account JSON, or the App
    -- Store Connect issuer ID, key ID and .p8 as JSON), the row ID as additional data.
    credential_sealed   bytea CHECK (octet_length(credential_sealed) BETWEEN 28 AND 16384),
    -- The service account email, or the key ID and issuer: safe to show.
    credential_hint     text CHECK (char_length(credential_hint) BETWEEN 1 AND 200),
    credential_set_at   timestamptz,
    -- none: no stored key; unchecked: stored, not verified yet.
    status              text NOT NULL DEFAULT 'none' CHECK (status IN ('none', 'unchecked', 'ok', 'failing')),
    last_error          text CHECK (char_length(last_error) <= 300),
    last_checked_at     timestamptz,
    last_synced_at      timestamptz,
    production_approval boolean NOT NULL DEFAULT true,
    created_by          uuid NOT NULL REFERENCES auth.identities (id),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, platform),
    FOREIGN KEY (org_id, app_id, platform) REFERENCES app_platforms (org_id, app_id, platform),
    CHECK ((kind = 'google_play') = (platform = 'android')),
    CHECK ((credential_sealed IS NULL) = (credential_hint IS NULL)),
    CHECK ((credential_sealed IS NULL) = (credential_set_at IS NULL)),
    CHECK ((credential_sealed IS NULL) = (status = 'none'))
);

CREATE TABLE store_releases (
    id               uuid NOT NULL DEFAULT uuidv7(),
    org_id           uuid NOT NULL,
    app_id           uuid NOT NULL,
    platform         text NOT NULL,
    version          text NOT NULL CHECK (version ~ '^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$'),
    -- Android version code(s), or the iOS build number (CFBundleVersion).
    build            text NOT NULL CHECK (build ~ '^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$'),
    store_build_id   text CHECK (store_build_id ~ '^[A-Za-z0-9._:-]{1,100}$'),
    -- A Play track name, or testflight / app_store on iOS.
    track            text NOT NULL CHECK (track ~ '^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,99}$'),
    status           text NOT NULL CHECK (status IN ('processing', 'ready', 'failed', 'draft', 'in_progress', 'halted', 'completed',
                                                     'submitted', 'approved', 'rejected', 'superseded')),
    rollout_fraction double precision CHECK (rollout_fraction > 0 AND rollout_fraction < 1),
    phased_state     text CHECK (phased_state IN ('inactive', 'active', 'paused', 'complete')),
    phased_day       smallint CHECK (phased_day BETWEEN 0 AND 7),
    -- Apple's appVersionState, e.g. WAITING_FOR_REVIEW.
    review_state     text CHECK (review_state ~ '^[A-Z_]{1,60}$'),
    in_app_priority  smallint CHECK (in_app_priority BETWEEN 0 AND 5),
    source           text NOT NULL CHECK (source IN ('cli', 'sync', 'worker')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, platform, track, build),
    FOREIGN KEY (org_id, app_id, platform) REFERENCES app_platforms (org_id, app_id, platform),
    CHECK (platform = 'android' OR track IN ('testflight', 'app_store')),
    CHECK (platform = 'ios' OR (phased_state IS NULL AND phased_day IS NULL AND review_state IS NULL)),
    CHECK (platform = 'android' OR in_app_priority IS NULL),
    CHECK (rollout_fraction IS NULL OR status IN ('in_progress', 'halted'))
);
CREATE INDEX store_releases_app_time ON store_releases (org_id, app_id, updated_at DESC);

CREATE TABLE store_actions (
    id                    uuid NOT NULL DEFAULT uuidv7(),
    org_id                uuid NOT NULL,
    app_id                uuid NOT NULL,
    platform              text NOT NULL,
    op                    text NOT NULL CHECK (op IN ('promote', 'rollout', 'halt', 'resume', 'complete', 'submit')),
    -- The canonical action and its SHA-256, fixed at creation.
    request               bytea NOT NULL CHECK (octet_length(request) BETWEEN 1 AND 4096),
    digest                text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    production            boolean NOT NULL,
    approval_required     boolean NOT NULL,
    -- cli: the customer's CLI runs it with its own key; worker: the stored key.
    runner                text NOT NULL CHECK (runner IN ('cli', 'worker')),
    state                 text NOT NULL CHECK (state IN ('awaiting_approval', 'approved', 'rejected', 'executing', 'succeeded', 'failed')),
    requested_by_type     text NOT NULL CHECK (requested_by_type IN ('identity', 'api_token')),
    requested_by          uuid NOT NULL,
    -- The person behind the request (for a token: its creator).
    requested_by_identity uuid NOT NULL,
    decided_by            uuid,
    decided_at            timestamptz,
    -- Approval and use must both happen before this.
    expires_at            timestamptz NOT NULL,
    result                text CHECK (char_length(result) <= 300),
    started_at            timestamptz,
    finished_at           timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    FOREIGN KEY (org_id, app_id, platform) REFERENCES app_platforms (org_id, app_id, platform),
    CHECK (decided_by IS NULL OR decided_by <> requested_by_identity),
    CHECK ((decided_by IS NULL) = (decided_at IS NULL)),
    CHECK (state <> 'awaiting_approval' OR approval_required),
    CHECK (NOT approval_required OR state IN ('awaiting_approval', 'rejected') OR decided_by IS NOT NULL),
    CHECK (approval_required OR runner = 'worker')
);
CREATE INDEX store_actions_app_time ON store_actions (org_id, app_id, created_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['store_connections', 'store_releases', 'store_actions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
    END LOOP;
END $$;
-- +goose StatementEnd
-- The periodic sync finds every stored key, in every tenant.
CREATE POLICY store_connections_worker ON store_connections FOR SELECT TO pp_worker USING (true);

-- customer-api never reads a sealed key back: it may write one, not select it.
GRANT SELECT (id, org_id, app_id, platform, kind, credential_hint, credential_set_at, status, last_error, last_checked_at,
              last_synced_at, production_approval, created_by, created_at, updated_at) ON store_connections TO pp_customer_api;
GRANT INSERT ON store_connections TO pp_customer_api;
GRANT UPDATE (credential_sealed, credential_hint, credential_set_at, status, last_error, last_checked_at, production_approval, updated_at)
    ON store_connections TO pp_customer_api;
GRANT SELECT, INSERT ON store_releases, store_actions TO pp_customer_api;
GRANT UPDATE (version, store_build_id, status, rollout_fraction, phased_state, phased_day, review_state, in_app_priority, source, updated_at)
    ON store_releases TO pp_customer_api;
GRANT UPDATE (state, decided_by, decided_at, result, started_at, finished_at) ON store_actions TO pp_customer_api;

GRANT SELECT (id, org_id, app_id, platform, kind, credential_sealed, credential_set_at, status) ON store_connections TO pp_worker;
GRANT UPDATE (status, last_error, last_checked_at, last_synced_at, updated_at) ON store_connections TO pp_worker;
GRANT SELECT, INSERT ON store_releases TO pp_worker;
GRANT UPDATE (version, store_build_id, status, rollout_fraction, phased_state, phased_day, review_state, in_app_priority, source, updated_at)
    ON store_releases TO pp_worker;
GRANT SELECT (id, org_id, app_id, platform, op, request, runner, state, expires_at) ON store_actions TO pp_worker;
GRANT UPDATE (state, result, started_at, finished_at) ON store_actions TO pp_worker;
-- The store's own app ID: the Android package or iOS bundle ID.
GRANT SELECT (org_id, app_id, platform, store_id) ON app_platforms TO pp_worker;

-- /v1/store/check reads the live production releases only.
GRANT SELECT (org_id, app_id, platform, version, build, track, status, in_app_priority) ON store_releases TO pp_delivery_api;

-- Token scopes (ADR-0031).
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write',
        'updates:write', 'deployments:write', 'data:read', 'data:write', 'store:read', 'store:write']::text[]);

-- Staff may retry the read-only store jobs; store_execute is not idempotent.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION staff_retry_job(p_id bigint) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER SET search_path = river, pg_temp AS $$
    WITH updated AS (
        UPDATE river.river_job
        SET state = 'available',
            max_attempts = CASE WHEN attempt = max_attempts THEN max_attempts + 1 ELSE max_attempts END,
            finalized_at = NULL,
            metadata = metadata - 'cancel_attempted_at',
            scheduled_at = now()
        WHERE id = p_id
          AND state IN ('discarded', 'cancelled', 'retryable')
          AND kind IN ('telemetry_rollup', 'telemetry_retention', 'billing_sweep', 'billing_reconcile', 'billing_event',
                       'artifact_verify', 'artifact_expire', 'ticket_attachment_check', 'store_verify_connection', 'store_sync')
        RETURNING 1)
    SELECT EXISTS (SELECT 1 FROM updated)
$$;
-- +goose StatementEnd

-- Webhooks (ADR-0026): store release changes, described by the release as it is now.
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
    IF NEW.action LIKE 'store\_release.%' THEN
        SELECT jsonb_build_object(
            'storeRelease', jsonb_build_object('id', r.id, 'platform', r.platform, 'version', r.version, 'build', r.build,
                'track', r.track, 'status', r.status, 'rolloutFraction', r.rollout_fraction, 'phasedState', r.phased_state,
                'phasedDay', r.phased_day, 'reviewState', r.review_state, 'inAppUpdatePriority', r.in_app_priority, 'source', r.source),
            'app', jsonb_build_object('id', a.id, 'name', a.name, 'slug', a.slug),
            'actor', NEW.actor_type)
        INTO data
        FROM store_releases r
        JOIN apps a ON a.org_id = r.org_id AND a.id = r.app_id
        WHERE r.org_id = NEW.org_id AND r.id = NEW.target_id;
        IF NOT FOUND THEN
            RETURN NULL;
        END IF;
        PERFORM webhook_emit(NEW.org_id, CASE NEW.action
            WHEN 'store_release.upload' THEN 'store.uploaded'
            WHEN 'store_release.promote' THEN 'store.promoted'
            WHEN 'store_release.rollout' THEN 'store.rollout_changed'
            WHEN 'store_release.halt' THEN 'store.halted'
            WHEN 'store_release.complete' THEN 'store.completed'
            WHEN 'store_release.submit' THEN 'store.submitted'
            WHEN 'store_release.sync' THEN 'store.synced'
        END, data, NULL);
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
DROP TRIGGER audit_events_webhooks ON audit_events;
CREATE TRIGGER audit_events_webhooks AFTER INSERT ON audit_events FOR EACH ROW
    WHEN (NEW.outcome = 'success' AND NEW.action IN ('deployment.approve', 'deployment.approval_waived', 'deployment.publish',
        'deployment.pause', 'deployment.resume', 'deployment.hold', 'deployment.release', 'deployment.auto_pause',
        'store_release.upload', 'store_release.promote', 'store_release.rollout', 'store_release.halt', 'store_release.complete',
        'store_release.submit', 'store_release.sync'))
    EXECUTE FUNCTION webhook_from_audit();

-- +goose Down
-- Rolling back removes P10.1 data: store keys, releases and actions, store
-- webhook subscriptions and events, and tokens holding a store scope. The
-- owner is subject to forced RLS; lift it for this cleanup only.
DROP TRIGGER audit_events_webhooks ON audit_events;
CREATE TRIGGER audit_events_webhooks AFTER INSERT ON audit_events FOR EACH ROW
    WHEN (NEW.outcome = 'success' AND NEW.action IN ('deployment.approve', 'deployment.approval_waived', 'deployment.publish',
        'deployment.pause', 'deployment.resume', 'deployment.hold', 'deployment.release', 'deployment.auto_pause'))
    EXECUTE FUNCTION webhook_from_audit();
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

ALTER TABLE webhook_events NO FORCE ROW LEVEL SECURITY;
ALTER TABLE webhook_endpoints NO FORCE ROW LEVEL SECURITY;
DELETE FROM webhook_events WHERE type LIKE 'store.%';
UPDATE webhook_endpoints SET event_types = ARRAY(SELECT t FROM unnest(event_types) t WHERE t NOT LIKE 'store.%')
WHERE EXISTS (SELECT 1 FROM unnest(event_types) t WHERE t LIKE 'store.%')
  AND EXISTS (SELECT 1 FROM unnest(event_types) t WHERE t NOT LIKE 'store.%');
DELETE FROM webhook_endpoints WHERE event_types <@ ARRAY(SELECT t FROM unnest(event_types) t WHERE t LIKE 'store.%');
ALTER TABLE webhook_endpoints FORCE ROW LEVEL SECURITY;
ALTER TABLE webhook_events FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION staff_retry_job(p_id bigint) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER SET search_path = river, pg_temp AS $$
    WITH updated AS (
        UPDATE river.river_job
        SET state = 'available',
            max_attempts = CASE WHEN attempt = max_attempts THEN max_attempts + 1 ELSE max_attempts END,
            finalized_at = NULL,
            metadata = metadata - 'cancel_attempted_at',
            scheduled_at = now()
        WHERE id = p_id
          AND state IN ('discarded', 'cancelled', 'retryable')
          AND kind IN ('telemetry_rollup', 'telemetry_retention', 'billing_sweep', 'billing_reconcile', 'billing_event',
                       'artifact_verify', 'artifact_expire', 'ticket_attachment_check')
        RETURNING 1)
    SELECT EXISTS (SELECT 1 FROM updated)
$$;
-- +goose StatementEnd

ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE scopes && ARRAY['store:read', 'store:write']::text[];
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write',
        'updates:write', 'deployments:write', 'data:read', 'data:write']::text[]);

REVOKE SELECT (org_id, app_id, platform, store_id) ON app_platforms FROM pp_worker;
DROP TABLE store_actions;
DROP TABLE store_releases;
DROP TABLE store_connections;
