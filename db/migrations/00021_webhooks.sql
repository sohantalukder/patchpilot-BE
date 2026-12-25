-- P9.6: alert webhooks (ADR-0026). Owners and admins register HTTPS
-- endpoints for chosen event types. Events come from two places: a trigger
-- on audit_events turns successful deployment actions (from customer-api,
-- admin-api's hold functions and the worker's guardrail) into events in the
-- same transaction, and the worker emits quota thresholds through
-- webhook_emit. Each event gets one delivery row per subscribed endpoint,
-- which the worker sends, retries and logs.

-- +goose Up
CREATE TABLE webhook_endpoints (
    id                uuid PRIMARY KEY,
    org_id            uuid NOT NULL REFERENCES organizations (id),
    url               text NOT NULL CHECK (char_length(url) BETWEEN 12 AND 2000 AND url LIKE 'https://%'),
    event_types       text[] NOT NULL CHECK (cardinality(event_types) BETWEEN 1 AND 20),
    -- AES-256-GCM over the signing secret, the endpoint ID as additional data.
    secret_sealed     bytea NOT NULL CHECK (octet_length(secret_sealed) BETWEEN 28 AND 200),
    secret_hint       text NOT NULL CHECK (secret_hint ~ '^ppwh_[A-Za-z0-9_-]{6}$'),
    created_by        uuid NOT NULL REFERENCES auth.identities (id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    secret_rotated_at timestamptz,
    UNIQUE (org_id, id)
);
CREATE INDEX webhook_endpoints_org ON webhook_endpoints (org_id, created_at);

CREATE TABLE webhook_events (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id     uuid NOT NULL REFERENCES organizations (id),
    type       text NOT NULL CHECK (type ~ '^[a-z]+\.[a-z_]+$'),
    data       jsonb NOT NULL,
    -- Set for events that must go out once (quota:2026-12:80); NULLs never conflict.
    dedupe_key text CHECK (char_length(dedupe_key) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, id),
    UNIQUE (org_id, dedupe_key)
);
CREATE INDEX webhook_events_time ON webhook_events (created_at);

CREATE TABLE webhook_deliveries (
    id               uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id           uuid NOT NULL,
    endpoint_id      uuid NOT NULL,
    event_id         uuid NOT NULL,
    -- sending: claimed by a worker until next_attempt_at; a crashed send is claimed again then.
    state            text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'succeeded', 'failed')),
    attempts         integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 20),
    next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    last_attempt_at  timestamptz,
    status_code      integer CHECK (status_code BETWEEN 100 AND 599),
    duration_ms      integer CHECK (duration_ms >= 0),
    error            text CHECK (char_length(error) <= 300),
    response_snippet text CHECK (char_length(response_snippet) <= 256),
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, id),
    FOREIGN KEY (org_id, endpoint_id) REFERENCES webhook_endpoints (org_id, id) ON DELETE CASCADE,
    FOREIGN KEY (org_id, event_id) REFERENCES webhook_events (org_id, id) ON DELETE CASCADE
);
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (next_attempt_at) WHERE state IN ('pending', 'sending');
CREATE INDEX webhook_deliveries_endpoint ON webhook_deliveries (endpoint_id, created_at DESC);
CREATE INDEX webhook_deliveries_event ON webhook_deliveries (event_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['webhook_endpoints', 'webhook_events', 'webhook_deliveries'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        -- webhook_emit and the audit trigger run as the owner, which forced RLS also covers.
        EXECUTE format('CREATE POLICY %I ON %I TO pp_owner USING (true) WITH CHECK (true)', t || '_owner', t);
    END LOOP;
END $$;
-- +goose StatementEnd
-- The worker claims due deliveries in every tenant, reads their endpoint and
-- event, and deletes old events.
CREATE POLICY webhook_deliveries_worker ON webhook_deliveries TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY webhook_endpoints_worker ON webhook_endpoints FOR SELECT TO pp_worker USING (true);
CREATE POLICY webhook_events_worker ON webhook_events FOR SELECT TO pp_worker USING (true);
CREATE POLICY webhook_events_worker_delete ON webhook_events FOR DELETE TO pp_worker USING (true);

GRANT SELECT, INSERT, DELETE ON webhook_endpoints TO pp_customer_api;
GRANT UPDATE (secret_sealed, secret_hint, secret_rotated_at) ON webhook_endpoints TO pp_customer_api;
GRANT SELECT, INSERT ON webhook_events, webhook_deliveries TO pp_customer_api;
GRANT SELECT (id, org_id, url, secret_sealed) ON webhook_endpoints TO pp_worker;
GRANT SELECT, DELETE ON webhook_events TO pp_worker;
GRANT SELECT, UPDATE (state, attempts, next_attempt_at, last_attempt_at, status_code, duration_ms, error, response_snippet)
    ON webhook_deliveries TO pp_worker;
-- Quota alerts: the worker counts the month's activations in the tenant context.
GRANT SELECT (org_id, month) ON usage_ledger TO pp_worker;

-- +goose StatementBegin
-- webhook_emit records an event and queues it for every endpoint of the
-- organization subscribed to its type. Without such an endpoint it records
-- nothing, so a deduplicated event still goes out once to an endpoint added later.
CREATE FUNCTION webhook_emit(p_org uuid, p_type text, p_data jsonb, p_dedupe text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    ev uuid;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = p_org AND p_type = ANY (event_types)) THEN
        RETURN;
    END IF;
    INSERT INTO webhook_events (org_id, type, data, dedupe_key) VALUES (p_org, p_type, p_data, p_dedupe)
    ON CONFLICT (org_id, dedupe_key) DO NOTHING RETURNING id INTO ev;
    IF ev IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO webhook_deliveries (org_id, endpoint_id, event_id)
    SELECT p_org, id, ev FROM webhook_endpoints WHERE org_id = p_org AND p_type = ANY (event_types);
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- webhook_from_audit maps a successful deployment action to its event type
-- and describes the deployment as it is after the action. It runs in the
-- acting transaction, whose app.org_id is the audit row's organization.
CREATE FUNCTION webhook_from_audit() RETURNS trigger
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

CREATE TRIGGER audit_events_webhooks AFTER INSERT ON audit_events FOR EACH ROW
    WHEN (NEW.outcome = 'success' AND NEW.action IN ('deployment.approve', 'deployment.approval_waived', 'deployment.publish',
        'deployment.pause', 'deployment.resume', 'deployment.hold', 'deployment.release', 'deployment.auto_pause'))
    EXECUTE FUNCTION webhook_from_audit();

REVOKE ALL ON FUNCTION webhook_emit(uuid, text, jsonb, text), webhook_from_audit() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION webhook_emit(uuid, text, jsonb, text) TO pp_worker;

-- +goose Down
DROP TRIGGER audit_events_webhooks ON audit_events;
DROP FUNCTION webhook_from_audit();
DROP FUNCTION webhook_emit(uuid, text, jsonb, text);
REVOKE SELECT (org_id, month) ON usage_ledger FROM pp_worker;
DROP TABLE webhook_deliveries;
DROP TABLE webhook_events;
DROP TABLE webhook_endpoints;
