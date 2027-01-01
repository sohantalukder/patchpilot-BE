-- Monitors, U8 (ADR-0048): an app's alert rules, their firings, the last send
-- per issue for quiet periods, and Slack channels with their deliveries.
-- monitor_fire queues one monitor.fired event for a monitor's own targets;
-- monitor_pause is the release guardrail.

-- +goose Up
CREATE TABLE slack_channels (
    org_id     uuid NOT NULL REFERENCES organizations (id),
    id         uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    -- AES-256-GCM over the incoming-webhook URL, the channel ID as additional data.
    url_sealed bytea NOT NULL CHECK (octet_length(url_sealed) BETWEEN 28 AND 600),
    created_by uuid NOT NULL REFERENCES auth.identities (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, id)
);

CREATE TABLE slack_deliveries (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id          uuid NOT NULL,
    channel_id      uuid NOT NULL,
    event_id        uuid NOT NULL,
    state           text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'succeeded', 'failed')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 20),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_attempt_at timestamptz,
    error           text CHECK (char_length(error) <= 300),
    created_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (org_id, channel_id) REFERENCES slack_channels (org_id, id) ON DELETE CASCADE,
    FOREIGN KEY (org_id, event_id) REFERENCES webhook_events (org_id, id) ON DELETE CASCADE
);
CREATE INDEX slack_deliveries_due ON slack_deliveries (next_attempt_at) WHERE state IN ('pending', 'sending');
CREATE INDEX slack_deliveries_event ON slack_deliveries (event_id);
CREATE INDEX slack_deliveries_channel ON slack_deliveries (org_id, channel_id);

CREATE TABLE app_monitors (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    id                uuid NOT NULL DEFAULT uuidv7(),
    name              text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    kind              text NOT NULL CHECK (kind IN ('issue', 'metric')),
    spec              jsonb NOT NULL CHECK (jsonb_typeof(spec) = 'object' AND octet_length(spec::text) <= 4096),
    email_to          uuid[] NOT NULL DEFAULT '{}',
    webhook_ids       uuid[] NOT NULL DEFAULT '{}',
    slack_ids         uuid[] NOT NULL DEFAULT '{}',
    pause_deployments boolean NOT NULL DEFAULT false,
    quiet_minutes     integer NOT NULL CHECK (quiet_minutes BETWEEN 5 AND 10080),
    muted             boolean NOT NULL DEFAULT false,
    level             text NOT NULL DEFAULT 'ok' CHECK (level IN ('ok', 'warning', 'critical')),
    level_since       timestamptz NOT NULL DEFAULT now(),
    -- Issue monitors look at what changed since this; a save or unmute moves it to now.
    checked_at        timestamptz NOT NULL DEFAULT now(),
    version           integer NOT NULL DEFAULT 1,
    created_by        uuid,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_by        uuid,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    CHECK (cardinality(email_to) + cardinality(webhook_ids) + cardinality(slack_ids) <= 20),
    CHECK (kind = 'metric' OR NOT pause_deployments)
);

CREATE TABLE app_monitor_firings (
    org_id       uuid NOT NULL,
    app_id       uuid NOT NULL,
    monitor_id   uuid NOT NULL,
    id           uuid NOT NULL DEFAULT uuidv7(),
    -- fired: an issue monitor; warning, critical, resolved: a number monitor's new level.
    level        text NOT NULL CHECK (level IN ('fired', 'warning', 'critical', 'resolved')),
    reason       text NOT NULL CHECK (reason IN ('new', 'regressed', 'escalating', 'frequency', 'users', 'threshold')),
    value        double precision,
    issue_number integer,
    issue_type   text CHECK (char_length(issue_type) <= 200),
    -- sent counts the deliveries queued; 0 in a quiet period or with no targets left.
    sent         integer NOT NULL DEFAULT 0,
    quiet        boolean NOT NULL DEFAULT false,
    paused       jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(paused) = 'array'),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, monitor_id) REFERENCES app_monitors (org_id, app_id, id) ON DELETE CASCADE
);
CREATE INDEX app_monitor_firings_monitor ON app_monitor_firings (org_id, app_id, monitor_id, created_at DESC);
CREATE INDEX app_monitor_firings_app ON app_monitor_firings (org_id, app_id, created_at DESC);
CREATE INDEX app_monitor_firings_time ON app_monitor_firings (created_at);

CREATE TABLE app_monitor_issue_sends (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    monitor_id uuid NOT NULL,
    issue_id   uuid NOT NULL,
    sent_at    timestamptz NOT NULL,
    PRIMARY KEY (org_id, app_id, monitor_id, issue_id),
    FOREIGN KEY (org_id, app_id, monitor_id) REFERENCES app_monitors (org_id, app_id, id) ON DELETE CASCADE
);
CREATE INDEX app_monitor_issue_sends_time ON app_monitor_issue_sends (sent_at);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['slack_channels', 'slack_deliveries', 'app_monitors', 'app_monitor_firings', 'app_monitor_issue_sends'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
            ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)',
            t || '_purge', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['app_monitors', 'app_monitor_firings', 'app_monitor_issue_sends'] LOOP
        EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
            t || '_app_live', t, t, t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The worker finds organizations with monitors, claims due Slack sends in
-- every tenant and reads their channel; the rest runs in a tenant context.
CREATE POLICY app_monitors_worker_find ON app_monitors FOR SELECT TO pp_worker USING (true);
CREATE POLICY slack_deliveries_worker ON slack_deliveries TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY slack_channels_worker ON slack_channels FOR SELECT TO pp_worker USING (true);

GRANT SELECT, INSERT, DELETE ON slack_channels TO pp_customer_api;
GRANT SELECT, INSERT, DELETE, UPDATE (name, spec, email_to, webhook_ids, slack_ids, pause_deployments, quiet_minutes, muted, checked_at,
    version, updated_by, updated_at) ON app_monitors TO pp_customer_api;
GRANT SELECT ON app_monitor_firings TO pp_customer_api;
GRANT SELECT (org_id, id, url_sealed) ON slack_channels TO pp_worker;
GRANT SELECT, UPDATE (state, attempts, next_attempt_at, last_attempt_at, error) ON slack_deliveries TO pp_worker;
GRANT SELECT, UPDATE (level, level_since, checked_at) ON app_monitors TO pp_worker;
GRANT SELECT, INSERT, DELETE ON app_monitor_firings TO pp_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON app_monitor_issue_sends TO pp_worker;
GRANT SELECT (monitoring) ON app_monitoring_settings TO pp_worker;

-- +goose StatementBegin
-- monitor_fire records one monitor.fired event, naming the app, and queues it
-- for the monitor's targets that still exist: current members with an email
-- address, webhook endpoints and Slack channels. It returns how many
-- deliveries it queued; with none it records nothing.
CREATE FUNCTION monitor_fire(p_org uuid, p_app uuid, p_data jsonb, p_email uuid[], p_webhooks uuid[], p_slack uuid[])
    RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    ev uuid;
    n  integer := 0;
    k  integer;
BEGIN
    ev := uuidv7();
    INSERT INTO webhook_events (id, org_id, type, data)
    SELECT ev, p_org, 'monitor.fired', p_data || jsonb_build_object('app', jsonb_build_object('id', a.id, 'name', a.name, 'slug', a.slug))
    FROM apps a WHERE a.org_id = p_org AND a.id = p_app;
    IF NOT FOUND THEN
        RETURN 0;
    END IF;
    INSERT INTO webhook_deliveries (org_id, endpoint_id, event_id)
    SELECT p_org, id, ev FROM webhook_endpoints WHERE org_id = p_org AND id = ANY (p_webhooks);
    GET DIAGNOSTICS k = ROW_COUNT;
    n := n + k;
    INSERT INTO email_alert_deliveries (org_id, identity_id, event_id, to_email, org_name)
    SELECT p_org, m.identity_id, ev, i.email, o.name
    FROM memberships m
    JOIN auth.identities i ON i.id = m.identity_id
    JOIN organizations o ON o.id = p_org
    WHERE m.org_id = p_org AND m.identity_id = ANY (p_email) AND i.email <> '';
    GET DIAGNOSTICS k = ROW_COUNT;
    n := n + k;
    INSERT INTO slack_deliveries (org_id, channel_id, event_id)
    SELECT p_org, id, ev FROM slack_channels WHERE org_id = p_org AND id = ANY (p_slack);
    GET DIAGNOSTICS k = ROW_COUNT;
    n := n + k;
    IF n = 0 THEN
        DELETE FROM webhook_events WHERE org_id = p_org AND id = ev;
    END IF;
    RETURN n;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- monitor_pause is the release guardrail: it pauses the app's active
-- deployments on p_channel and p_platform ('' for any), audits each as
-- deployment.monitor_pause and returns what it paused. It never rolls back.
CREATE FUNCTION monitor_pause(p_org uuid, p_app uuid, p_channel text, p_platform text, p_ref text)
    RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    out jsonb := '[]';
    r   record;
BEGIN
    FOR r IN
        UPDATE deployments d SET state = 'paused'
        FROM channels c
        WHERE d.org_id = p_org AND d.app_id = p_app AND d.state = 'active' AND c.org_id = d.org_id AND c.id = d.channel_id
          AND (p_channel = '' OR c.name = p_channel) AND (p_platform = '' OR d.platform = p_platform)
        RETURNING d.id, d.platform, d.update_id, c.name AS channel
    LOOP
        INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
        VALUES (p_org, 'deployment.monitor_pause', 'success', p_ref, 'system', 'deployment', r.id);
        out := out || jsonb_build_array(jsonb_build_object('id', r.id, 'channel', r.channel, 'platform', r.platform,
            'update', (SELECT u.number FROM updates u WHERE u.org_id = p_org AND u.id = r.update_id)));
    END LOOP;
    RETURN out;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION monitor_fire(uuid, uuid, jsonb, uuid[], uuid[], uuid[]), monitor_pause(uuid, uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION monitor_fire(uuid, uuid, jsonb, uuid[], uuid[], uuid[]), monitor_pause(uuid, uuid, text, text, text) TO pp_worker;

-- +goose Down
DROP FUNCTION monitor_pause(uuid, uuid, text, text, text);
DROP FUNCTION monitor_fire(uuid, uuid, jsonb, uuid[], uuid[], uuid[]);
REVOKE SELECT (monitoring) ON app_monitoring_settings FROM pp_worker;
DROP TABLE app_monitor_issue_sends;
DROP TABLE app_monitor_firings;
DROP TABLE app_monitors;
DROP TABLE slack_deliveries;
DROP TABLE slack_channels;
