-- P14 app monitoring, phase A2 (ADR-0036 §14, §17, §18, §27): issues. The
-- worker drains app_error_inbox: it groups each error into an issue by its
-- hashes, counts it by hour, records its installation for the day, keeps the
-- full event when sampling says so, and deletes the inbox row. Deletion
-- requests by installation wait in monitor_deletions for the worker.

-- +goose Up
CREATE TABLE app_issues (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    id                uuid NOT NULL,
    number            integer NOT NULL CHECK (number > 0),
    type              text NOT NULL,
    message           text NOT NULL,
    culprit           text NOT NULL,
    language          text NOT NULL,
    mechanism         text NOT NULL,
    handled           boolean NOT NULL,
    platforms         text[] NOT NULL,
    state             text NOT NULL DEFAULT 'unresolved' CHECK (state IN ('unresolved', 'resolved', 'ignored')),
    unsymbolicated    boolean NOT NULL,
    overflow          boolean NOT NULL DEFAULT false,
    first_seen        timestamptz NOT NULL,
    last_seen         timestamptz NOT NULL,
    first_app_version text NOT NULL,
    last_app_version  text NOT NULL,
    first_update_id   uuid,
    last_update_id    uuid,
    events            bigint NOT NULL DEFAULT 0,
    verified_events   bigint NOT NULL DEFAULT 0,
    resolved_at       timestamptz,
    regressed_at      timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    UNIQUE (org_id, app_id, number),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX app_issues_last_seen ON app_issues (org_id, app_id, last_seen DESC);
CREATE INDEX app_issues_created ON app_issues (org_id, app_id, created_at);
-- At most one overflow issue per app (monitor-v1 "Issues").
CREATE UNIQUE INDEX app_issues_overflow ON app_issues (org_id, app_id) WHERE overflow;

-- What each grouping hash points at. A hash never moves to another issue.
CREATE TABLE app_issue_hashes (
    org_id   uuid NOT NULL,
    app_id   uuid NOT NULL,
    hash     text NOT NULL CHECK (hash ~ '^[0-9a-f]{32}$'),
    kind     text NOT NULL CHECK (kind IN ('app', 'system', 'value')),
    issue_id uuid NOT NULL,
    PRIMARY KEY (org_id, app_id, hash),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE
);

-- Events per issue per UTC hour: all, verified, and kept in full.
CREATE TABLE app_issue_hours (
    org_id   uuid NOT NULL,
    app_id   uuid NOT NULL,
    issue_id uuid NOT NULL,
    hour     timestamptz NOT NULL,
    events   integer NOT NULL CHECK (events >= 0),
    verified integer NOT NULL CHECK (verified >= 0),
    kept     integer NOT NULL CHECK (kept >= 0),
    PRIMARY KEY (org_id, app_id, issue_id, hour),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE
);

-- Which installations an issue reached each UTC day (review fault 13), so
-- "installations affected" over a range counts each once. Kept 90 days.
CREATE TABLE app_issue_installations (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    day               date NOT NULL,
    issue_id          uuid NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    verified          boolean NOT NULL,
    PRIMARY KEY (org_id, app_id, day, issue_id, installation_hash)
) PARTITION BY RANGE (day);

-- The error events sampling kept, partitioned like log records.
CREATE TABLE app_error_events (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    retention_days    smallint NOT NULL CHECK (retention_days IN (7, 30, 90)),
    day               date NOT NULL,
    id                uuid NOT NULL,
    issue_id          uuid NOT NULL,
    occurred_at       timestamptz NOT NULL,
    received_at       timestamptz NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    session_id        uuid NOT NULL,
    platform          text NOT NULL CHECK (platform IN ('android', 'ios')),
    verified          boolean NOT NULL,
    sdk_name          text NOT NULL,
    sdk_version       text NOT NULL,
    app_version       text NOT NULL,
    update_id         uuid,
    channel           text,
    os_version        text,
    session           jsonb NOT NULL,
    device            jsonb NOT NULL,
    record            jsonb NOT NULL
) PARTITION BY LIST (retention_days);
CREATE TABLE app_error_events_r7 PARTITION OF app_error_events FOR VALUES IN (7) PARTITION BY RANGE (day);
CREATE TABLE app_error_events_r30 PARTITION OF app_error_events FOR VALUES IN (30) PARTITION BY RANGE (day);
CREATE TABLE app_error_events_r90 PARTITION OF app_error_events FOR VALUES IN (90) PARTITION BY RANGE (day);
CREATE INDEX app_error_events_issue ON app_error_events (org_id, app_id, issue_id, occurred_at DESC);
CREATE INDEX app_error_events_installation ON app_error_events (org_id, app_id, installation_hash, occurred_at DESC);

-- An installation's records, for the Sessions and devices screen and deletion.
CREATE INDEX app_log_records_installation ON app_log_records (org_id, app_id, installation_hash, occurred_at DESC);
CREATE INDEX app_sessions_installation ON app_sessions (org_id, app_id, installation_hash, started_at DESC);

-- Deletion of one installation's stored records, asked by the SDK with its
-- token or by an owner or admin (§27). The worker deletes the logs, sessions,
-- kept events and inbox rows, then this row. Issue counts stay.
CREATE TABLE monitor_deletions (
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    installation_hash bytea NOT NULL CHECK (octet_length(installation_hash) = 16),
    source            text NOT NULL CHECK (source IN ('sdk', 'console')),
    requested_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, installation_hash),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_issues', 'app_issue_hashes', 'app_issue_hours', 'app_issue_installations', 'app_error_events',
                             'app_error_events_r7', 'app_error_events_r30', 'app_error_events_r90', 'monitor_deletions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['app_issues', 'app_issue_hashes', 'app_issue_hours', 'app_issue_installations', 'app_error_events', 'monitor_deletions'] LOOP
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
                       ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)',
                       t || '_purge', t);
        EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
                       t || '_app_live', t, t, t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The worker finds which organizations have work across tenants, then does
-- the work inside each organization's tenant context.
CREATE POLICY app_error_inbox_worker_find ON app_error_inbox FOR SELECT TO pp_worker USING (true);
CREATE POLICY monitor_deletions_worker_find ON monitor_deletions FOR SELECT TO pp_worker USING (true);

GRANT SELECT, DELETE ON app_error_inbox, monitor_deletions TO pp_worker;
-- FOR UPDATE SKIP LOCKED needs an UPDATE right; one timestamp column is the narrowest.
GRANT UPDATE (received_at) ON app_error_inbox TO pp_worker;
GRANT UPDATE (requested_at) ON monitor_deletions TO pp_worker;
GRANT SELECT, INSERT, UPDATE ON app_issues, app_issue_hours TO pp_worker;
GRANT SELECT, INSERT ON app_issue_hashes, app_issue_installations, app_error_events TO pp_worker;
GRANT SELECT, DELETE ON app_error_events, app_log_records, app_sessions TO pp_worker;
GRANT DELETE ON app_issue_hours TO pp_worker;
-- issue.created names the app, like the alert events the audit triggers
-- emit, without the worker reading app names itself (ADR-0040): this runs as
-- the owner, under forced RLS, so only the caller's tenant's app is found.
-- +goose StatementBegin
CREATE FUNCTION monitor_issue_created(p_org uuid, p_app uuid, p_issue uuid, p_number integer, p_type text, p_platform text)
    RETURNS void LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp AS $$
    SELECT webhook_emit(p_org, 'issue.created',
        jsonb_build_object('app', jsonb_build_object('id', a.id, 'name', a.name, 'slug', a.slug),
                           'issue', jsonb_build_object('number', p_number, 'type', p_type, 'platform', p_platform)),
        'issue:' || p_issue)
    FROM apps a WHERE a.org_id = p_org AND a.id = p_app;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION monitor_issue_created(uuid, uuid, uuid, integer, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION monitor_issue_created(uuid, uuid, uuid, integer, text, text) TO pp_worker;

GRANT SELECT ON app_issues, app_issue_hours, app_issue_installations, app_error_events, app_log_records, app_sessions TO pp_customer_api;
GRANT UPDATE (state, resolved_at, regressed_at, updated_at) ON app_issues TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (source, requested_at) ON monitor_deletions TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (source, requested_at) ON monitor_deletions TO pp_ingest_api;

-- purge_organization skips day partitions: deleting through each parent
-- reaches their rows, and the monitoring tables now hold most of the
-- partitions, which made a purge walk over a hundred empty tables.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION purge_organization(target uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    pending  text[];
    t        text;
    progress boolean;
BEGIN
    PERFORM set_config('app.purge_org_id', target::text, true);
    IF NOT EXISTS (SELECT 1 FROM organizations WHERE id = target AND delete_after IS NOT NULL AND delete_after <= now()) THEN
        RAISE EXCEPTION 'organization % is not due for purge', target;
    END IF;
    SELECT array_agg(format('%I.%I', c.table_schema, c.table_name)) INTO pending
    FROM information_schema.columns c
    JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
    WHERE c.column_name = 'org_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'organization_deletions'
      AND NOT EXISTS (SELECT 1 FROM pg_class p JOIN pg_namespace n ON n.oid = p.relnamespace
                      WHERE n.nspname = c.table_schema AND p.relname = c.table_name AND p.relispartition);
    LOOP
        progress := false;
        FOREACH t IN ARRAY pending LOOP
            BEGIN
                EXECUTE format('DELETE FROM %s WHERE org_id = $1', t) USING target;
                pending := array_remove(pending, t);
                progress := true;
            EXCEPTION WHEN foreign_key_violation THEN
                NULL;
            END;
        END LOOP;
        EXIT WHEN cardinality(pending) = 0;
        IF NOT progress THEN
            RAISE EXCEPTION 'purge of % is blocked by %', target, pending;
        END IF;
    END LOOP;
    DELETE FROM organizations WHERE id = target;
    UPDATE organization_deletions SET purged_at = now() WHERE org_id = target;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION purge_organization(target uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    pending  text[];
    t        text;
    progress boolean;
BEGIN
    PERFORM set_config('app.purge_org_id', target::text, true);
    IF NOT EXISTS (SELECT 1 FROM organizations WHERE id = target AND delete_after IS NOT NULL AND delete_after <= now()) THEN
        RAISE EXCEPTION 'organization % is not due for purge', target;
    END IF;
    SELECT array_agg(format('%I.%I', c.table_schema, c.table_name)) INTO pending
    FROM information_schema.columns c
    JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
    WHERE c.column_name = 'org_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'organization_deletions';
    LOOP
        progress := false;
        FOREACH t IN ARRAY pending LOOP
            BEGIN
                EXECUTE format('DELETE FROM %s WHERE org_id = $1', t) USING target;
                pending := array_remove(pending, t);
                progress := true;
            EXCEPTION WHEN foreign_key_violation THEN
                NULL;
            END;
        END LOOP;
        EXIT WHEN cardinality(pending) = 0;
        IF NOT progress THEN
            RAISE EXCEPTION 'purge of % is blocked by %', target, pending;
        END IF;
    END LOOP;
    DELETE FROM organizations WHERE id = target;
    UPDATE organization_deletions SET purged_at = now() WHERE org_id = target;
END $$;
-- +goose StatementEnd
DROP FUNCTION monitor_issue_created(uuid, uuid, uuid, integer, text, text);
DROP POLICY monitor_deletions_worker_find ON monitor_deletions;
DROP POLICY app_error_inbox_worker_find ON app_error_inbox;
REVOKE SELECT, DELETE, UPDATE ON app_error_inbox FROM pp_worker;
REVOKE SELECT, DELETE ON app_log_records, app_sessions FROM pp_worker;
REVOKE SELECT ON app_log_records, app_sessions FROM pp_customer_api;
DROP INDEX app_sessions_installation;
DROP INDEX app_log_records_installation;
DROP TABLE monitor_deletions;
DROP TABLE app_error_events;
DROP TABLE app_issue_installations;
DROP TABLE app_issue_hours;
DROP TABLE app_issue_hashes;
DROP TABLE app_issues;
