-- P12: email alerts (founder decision 2026-12-26, ADR-0026 amendment). Each
-- member chooses which alert events PatchPilot emails to their verified
-- sign-in address, per organization. Events and their retention are the
-- webhook ones: webhook_emit now also queues one email per subscribed member,
-- snapshotting the address and the organization's name. The worker checks
-- before each send (email_alert_role) that the person is still a member whose
-- role may see the event. Leaving the organization deletes the choice. New event type
-- deployment.approval_requested: a deployment created waiting for approval.

-- +goose Up
CREATE TABLE email_alert_subscriptions (
    org_id      uuid NOT NULL,
    identity_id uuid NOT NULL,
    event_types text[] NOT NULL CHECK (cardinality(event_types) BETWEEN 1 AND 30),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, identity_id),
    FOREIGN KEY (org_id, identity_id) REFERENCES memberships (org_id, identity_id) ON DELETE CASCADE
);

CREATE TABLE email_alert_deliveries (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id          uuid NOT NULL,
    identity_id     uuid NOT NULL,
    event_id        uuid NOT NULL,
    to_email        text NOT NULL CHECK (char_length(to_email) BETWEEN 3 AND 320),
    org_name        text NOT NULL CHECK (char_length(org_name) <= 200),
    state           text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'succeeded', 'failed', 'skipped')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 20),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_attempt_at timestamptz,
    error           text CHECK (char_length(error) <= 300),
    created_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (org_id, event_id) REFERENCES webhook_events (org_id, id) ON DELETE CASCADE
);
CREATE INDEX email_alert_deliveries_due ON email_alert_deliveries (next_attempt_at) WHERE state IN ('pending', 'sending');
CREATE INDEX email_alert_deliveries_event ON email_alert_deliveries (event_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['email_alert_subscriptions', 'email_alert_deliveries'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I TO pp_owner USING (true) WITH CHECK (true)', t || '_owner', t);
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY email_alert_deliveries_worker ON email_alert_deliveries TO pp_worker USING (true) WITH CHECK (true);

GRANT SELECT, INSERT, UPDATE (event_types, updated_at), DELETE ON email_alert_subscriptions TO pp_customer_api;
GRANT SELECT, UPDATE (state, attempts, next_attempt_at, last_attempt_at, error) ON email_alert_deliveries TO pp_worker;

-- alert_listeners: someone in the organization wants alerts, by webhook or email.
CREATE FUNCTION alert_listeners(p_org uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = p_org)
        OR EXISTS (SELECT 1 FROM email_alert_subscriptions WHERE org_id = p_org)
$$;
REVOKE ALL ON FUNCTION alert_listeners(uuid) FROM PUBLIC;

-- +goose StatementBegin
-- email_alert_role: the recipient's current role, NULL once they left. The
-- worker checks it before each send without reading memberships itself.
-- Forced RLS limits even the owner to the tenant context, so it sets
-- app.org_id to the organization for the lookup and then puts it back.
CREATE FUNCTION email_alert_role(p_org uuid, p_identity uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('app.org_id', true);
    r    text;
BEGIN
    PERFORM set_config('app.org_id', p_org::text, true);
    SELECT role INTO r FROM memberships WHERE org_id = p_org AND identity_id = p_identity;
    PERFORM set_config('app.org_id', coalesce(prev, ''), true);
    RETURN r;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION email_alert_role(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION email_alert_role(uuid, uuid) TO pp_worker;

-- +goose StatementBegin
-- webhook_emit records an event and queues it for every webhook endpoint and
-- every member's email subscribed to its type. Without either it records
-- nothing, so a deduplicated event still goes out once to a listener added later.
CREATE OR REPLACE FUNCTION webhook_emit(p_org uuid, p_type text, p_data jsonb, p_dedupe text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    ev uuid;
BEGIN
    IF p_type IS NULL OR NOT (EXISTS (SELECT 1 FROM webhook_endpoints WHERE org_id = p_org AND p_type = ANY (event_types))
        OR EXISTS (SELECT 1 FROM email_alert_subscriptions WHERE org_id = p_org AND p_type = ANY (event_types))) THEN
        RETURN;
    END IF;
    INSERT INTO webhook_events (org_id, type, data, dedupe_key) VALUES (p_org, p_type, p_data, p_dedupe)
    ON CONFLICT (org_id, dedupe_key) DO NOTHING RETURNING id INTO ev;
    IF ev IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO webhook_deliveries (org_id, endpoint_id, event_id)
    SELECT p_org, id, ev FROM webhook_endpoints WHERE org_id = p_org AND p_type = ANY (event_types);
    INSERT INTO email_alert_deliveries (org_id, identity_id, event_id, to_email, org_name)
    SELECT p_org, s.identity_id, ev, i.email, o.name
    FROM email_alert_subscriptions s
    JOIN auth.identities i ON i.id = s.identity_id
    JOIN organizations o ON o.id = p_org
    WHERE s.org_id = p_org AND p_type = ANY (s.event_types) AND i.email <> '';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION webhook_from_audit() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    st   text;
    data jsonb;
BEGIN
    IF NEW.target_id IS NULL OR NOT alert_listeners(NEW.org_id) THEN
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
        WHEN 'deployment.create' THEN CASE WHEN st = 'awaiting_approval' THEN 'deployment.approval_requested' END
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
    WHEN (NEW.outcome = 'success' AND NEW.action IN ('deployment.create', 'deployment.approve', 'deployment.approval_waived', 'deployment.publish',
        'deployment.pause', 'deployment.resume', 'deployment.hold', 'deployment.release', 'deployment.auto_pause',
        'store_release.upload', 'store_release.promote', 'store_release.rollout', 'store_release.halt', 'store_release.complete',
        'store_release.submit', 'store_release.sync'))
    EXECUTE FUNCTION webhook_from_audit();

-- +goose Down
ALTER TABLE webhook_endpoints NO FORCE ROW LEVEL SECURITY;
DELETE FROM webhook_endpoints WHERE event_types = ARRAY['deployment.approval_requested'];
UPDATE webhook_endpoints SET event_types = array_remove(event_types, 'deployment.approval_requested')
WHERE 'deployment.approval_requested' = ANY (event_types);
ALTER TABLE webhook_endpoints FORCE ROW LEVEL SECURITY;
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
-- +goose StatementBegin
-- webhook_emit records an event and queues it for every endpoint of the
-- organization subscribed to its type. Without such an endpoint it records
-- nothing, so a deduplicated event still goes out once to an endpoint added later.
CREATE OR REPLACE FUNCTION webhook_emit(p_org uuid, p_type text, p_data jsonb, p_dedupe text)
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
DROP FUNCTION alert_listeners(uuid);
DROP FUNCTION email_alert_role(uuid, uuid);
DROP TABLE email_alert_deliveries;
DROP TABLE email_alert_subscriptions;
