-- Organization deletion (ADR-0038, founder decisions 2026-12-30): an owner
-- schedules it 30 days ahead, the organization is locked meanwhile and can be
-- restored, then the worker purges it. organization_deletions keeps one
-- minimal record per organization after the purge.

-- +goose Up
ALTER TABLE organizations ADD COLUMN delete_after timestamptz;
GRANT UPDATE (delete_after) ON organizations TO pp_customer_api;

CREATE TABLE organization_deletions (
    org_id       uuid PRIMARY KEY,
    name         text NOT NULL,
    requested_by uuid NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    delete_after timestamptz NOT NULL,
    restored_by  uuid,
    restored_at  timestamptz,
    purged_at    timestamptz,
    CHECK (restored_at IS NULL OR purged_at IS NULL)
);
ALTER TABLE organization_deletions ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_deletions FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_deletions_tenant ON organization_deletions TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY organization_deletions_worker ON organization_deletions FOR SELECT TO pp_worker USING (true);
CREATE POLICY organization_deletions_staff ON organization_deletions FOR SELECT TO pp_admin_api USING (true);
GRANT SELECT, INSERT, UPDATE ON organization_deletions TO pp_customer_api;
GRANT SELECT ON organization_deletions TO pp_worker, pp_admin_api;

-- A purge-only policy on every tenant table: the owner role may read and
-- delete one organization's rows only while app.purge_org_id names it, which
-- only purge_organization sets.
-- +goose StatementBegin
DO $$
DECLARE t record;
BEGIN
    FOR t IN
        SELECT c.table_schema, c.table_name FROM information_schema.columns c
        JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
        WHERE c.column_name = 'org_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'organization_deletions'
    LOOP
        EXECUTE format('CREATE POLICY %I ON %I.%I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)',
                       t.table_name || '_purge', t.table_schema, t.table_name);
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY organizations_purge ON organizations FOR ALL TO pp_owner
    USING (id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY organization_deletions_purge ON organization_deletions FOR ALL TO pp_owner
    USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);

-- purge_organization deletes every row of one organization whose grace period
-- is over, retrying tables a foreign key still blocks, then the organization,
-- and records the purge. One transaction: it all goes or nothing does.
-- +goose StatementBegin
CREATE FUNCTION purge_organization(target uuid) RETURNS void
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
REVOKE ALL ON FUNCTION purge_organization(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION purge_organization(uuid) TO pp_worker;

-- +goose Down
DROP FUNCTION purge_organization(uuid);
-- +goose StatementBegin
DO $$
DECLARE p record;
BEGIN
    FOR p IN SELECT schemaname, tablename, policyname FROM pg_policies WHERE policyname LIKE '%\_purge' ESCAPE '\' AND schemaname IN ('public', 'ops')
    LOOP
        EXECUTE format('DROP POLICY %I ON %I.%I', p.policyname, p.schemaname, p.tablename);
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE organization_deletions;
REVOKE UPDATE (delete_after) ON organizations FROM pp_customer_api;
ALTER TABLE organizations DROP COLUMN delete_after;
