-- Editing and deleting an app (ADR-0040, founder decisions 2026-12-30). An
-- owner schedules the deletion 30 days ahead; meanwhile the app and every row
-- of it are hidden from the customer API (so no member call or API token can
-- read or change it) unless a restore or the owner's list asks to see it.
-- Then the worker purges it.

-- +goose Up
ALTER TABLE apps ADD COLUMN delete_after timestamptz;
GRANT UPDATE (delete_after) ON apps TO pp_customer_api;
GRANT UPDATE (store_id) ON app_platforms TO pp_customer_api;

-- The customer API sees an app being deleted only while app.deleted_apps is
-- 'visible', which DeleteApp, RestoreApp and an owner's ListApps set for their
-- own transaction.
CREATE POLICY apps_live ON apps AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (delete_after IS NULL OR current_setting('app.deleted_apps', true) = 'visible');

-- Every table with app_id follows its app: a row is visible and writable for
-- the customer API only while its app is (apps_live above). usage_ledger is a
-- billing record and stays, as it stays after the purge.
-- +goose StatementBegin
DO $$
DECLARE t record;
BEGIN
    FOR t IN
        SELECT c.table_schema, c.table_name FROM information_schema.columns c
        JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
        WHERE c.column_name = 'app_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'usage_ledger'
    LOOP
        EXECUTE format('CREATE POLICY %I ON %I.%I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
                       t.table_name || '_app_live', t.table_schema, t.table_name, t.table_name, t.table_name);
    END LOOP;
END $$;
-- +goose StatementEnd

-- usage_ledger is the billing record of activations and outlives a purged
-- app, so it no longer points at the app's updates. Rows are only written
-- from events of published deployments (InsertDayLedger).
ALTER TABLE usage_ledger DROP CONSTRAINT usage_ledger_org_id_app_id_update_id_fkey;

-- The worker finds apps due for purge across organizations, reading only
-- which app is due and when.
GRANT SELECT (org_id, id, delete_after) ON apps TO pp_worker;
CREATE POLICY apps_purge_due ON apps FOR SELECT TO pp_worker USING (delete_after IS NOT NULL AND delete_after <= now());

-- purge_app deletes every row of one app whose grace period is over (holds on
-- its deployments too), retrying tables a foreign key still blocks, then the
-- app. One transaction. usage_ledger stays (billing).
-- +goose StatementBegin
CREATE FUNCTION purge_app(target_org uuid, target_app uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    pending  text[];
    t        text;
    progress boolean;
BEGIN
    PERFORM set_config('app.purge_org_id', target_org::text, true);
    IF NOT EXISTS (SELECT 1 FROM apps WHERE org_id = target_org AND id = target_app AND delete_after IS NOT NULL AND delete_after <= now()) THEN
        RAISE EXCEPTION 'app % is not due for purge', target_app;
    END IF;
    DELETE FROM deployment_holds h USING deployments d
    WHERE h.org_id = target_org AND d.org_id = target_org AND d.id = h.deployment_id AND d.app_id = target_app;
    SELECT array_agg(format('%I.%I', c.table_schema, c.table_name)) INTO pending
    FROM information_schema.columns c
    JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
    WHERE c.column_name = 'app_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'usage_ledger';
    LOOP
        progress := false;
        FOREACH t IN ARRAY pending LOOP
            BEGIN
                EXECUTE format('DELETE FROM %s WHERE org_id = $1 AND app_id = $2', t) USING target_org, target_app;
                pending := array_remove(pending, t);
                progress := true;
            EXCEPTION WHEN foreign_key_violation THEN
                NULL;
            END;
        END LOOP;
        EXIT WHEN cardinality(pending) = 0;
        IF NOT progress THEN
            RAISE EXCEPTION 'purge of app % is blocked by %', target_app, pending;
        END IF;
    END LOOP;
    DELETE FROM apps WHERE org_id = target_org AND id = target_app;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION purge_app(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION purge_app(uuid, uuid) TO pp_worker;

-- +goose Down
DROP FUNCTION purge_app(uuid, uuid);
DROP POLICY apps_purge_due ON apps;
REVOKE SELECT (org_id, id, delete_after) ON apps FROM pp_worker;
-- +goose StatementBegin
DO $$
DECLARE p record;
BEGIN
    FOR p IN SELECT schemaname, tablename, policyname FROM pg_policies WHERE policyname LIKE '%\_app\_live' ESCAPE '\' AND schemaname IN ('public', 'ops')
    LOOP
        EXECUTE format('DROP POLICY %I ON %I.%I', p.policyname, p.schemaname, p.tablename);
    END LOOP;
END $$;
-- +goose StatementEnd
DROP POLICY apps_live ON apps;
-- NOT VALID: rows of apps purged meanwhile have no update to point at.
ALTER TABLE usage_ledger ADD CONSTRAINT usage_ledger_org_id_app_id_update_id_fkey
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id) NOT VALID;
REVOKE UPDATE (store_id) ON app_platforms FROM pp_customer_api;
REVOKE UPDATE (delete_after) ON apps FROM pp_customer_api;
ALTER TABLE apps DROP COLUMN delete_after;
