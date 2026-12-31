-- Sentry parity S1 slice 6 (docs/plans/sentry-parity.md): merging issues.
-- merge_issues moves every grouping hash, kept event, hourly count, daily
-- installation and activity entry of the source issues to the target, adds
-- their counts and dates to it, records the merge, and deletes the sources.
-- Their numbers are kept in app_issue_merges so old links find the target.
-- It runs as the owner, but only inside the caller's tenant (the forced row
-- security of every table it touches), and customer-api checks issues.manage
-- before calling it.

-- +goose Up
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check CHECK (kind IN ('comment', 'state', 'priority', 'assignee', 'merge'));

CREATE TABLE app_issue_merges (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    number     integer NOT NULL,
    issue_id   uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, number),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE
);
ALTER TABLE app_issue_merges ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_issue_merges FORCE ROW LEVEL SECURITY;
CREATE POLICY app_issue_merges_tenant ON app_issue_merges USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_issue_merges_purge ON app_issue_merges FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_issue_merges_app_live ON app_issue_merges AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_issue_merges.org_id AND a.id = app_issue_merges.app_id));
GRANT SELECT ON app_issue_merges TO pp_customer_api;

-- +goose StatementBegin
CREATE FUNCTION merge_issues(p_org uuid, p_app uuid, p_target integer, p_sources integer[], p_actor uuid) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    target  uuid;
    sources uuid[];
BEGIN
    IF p_org IS DISTINCT FROM NULLIF(current_setting('app.org_id', true), '')::uuid THEN
        RAISE EXCEPTION 'merge_issues outside the caller''s organization';
    END IF;
    SELECT id INTO target FROM app_issues WHERE org_id = p_org AND app_id = p_app AND number = p_target AND NOT overflow FOR UPDATE;
    SELECT array_agg(id) INTO sources FROM app_issues
    WHERE org_id = p_org AND app_id = p_app AND number = ANY (p_sources) AND number <> p_target AND NOT overflow;
    IF target IS NULL OR sources IS NULL THEN
        RETURN 0;
    END IF;
    PERFORM 1 FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources) FOR UPDATE;

    UPDATE app_issue_hashes SET issue_id = target WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources);
    UPDATE app_error_events SET issue_id = target WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources);
    INSERT INTO app_issue_hours (org_id, app_id, issue_id, hour, events, verified, kept)
    SELECT p_org, p_app, target, hour, sum(events), sum(verified), sum(kept) FROM app_issue_hours
    WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources) GROUP BY hour
    ON CONFLICT (org_id, app_id, issue_id, hour) DO UPDATE SET events = app_issue_hours.events + excluded.events,
        verified = app_issue_hours.verified + excluded.verified, kept = app_issue_hours.kept + excluded.kept;
    INSERT INTO app_issue_installations (org_id, app_id, day, issue_id, installation_hash, verified)
    SELECT DISTINCT ON (day, installation_hash) p_org, p_app, day, target, installation_hash, verified FROM app_issue_installations
    WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources) ORDER BY day, installation_hash, verified DESC
    ON CONFLICT DO NOTHING;
    UPDATE app_issue_activity SET issue_id = target WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources);
    UPDATE app_issue_merges SET issue_id = target WHERE org_id = p_org AND app_id = p_app AND issue_id = ANY (sources);

    UPDATE app_issues t SET
        events = t.events + s.events, verified_events = t.verified_events + s.verified_events,
        first_seen = least(t.first_seen, s.first_seen), last_seen = greatest(t.last_seen, s.last_seen),
        first_app_version = CASE WHEN s.first_seen < t.first_seen THEN s.first_app_version ELSE t.first_app_version END,
        last_app_version = CASE WHEN s.last_seen > t.last_seen THEN s.last_app_version ELSE t.last_app_version END,
        platforms = ARRAY(SELECT DISTINCT unnest(t.platforms || s.platforms) ORDER BY 1),
        unsymbolicated = t.unsymbolicated AND s.unsymbolicated, updated_at = now()
    FROM (SELECT sum(events) AS events, sum(verified_events) AS verified_events, min(first_seen) AS first_seen, max(last_seen) AS last_seen,
                 (array_agg(first_app_version ORDER BY first_seen))[1] AS first_app_version,
                 (array_agg(last_app_version ORDER BY last_seen DESC))[1] AS last_app_version,
                 ARRAY(SELECT DISTINCT unnest(platforms) FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources)) AS platforms,
                 bool_and(unsymbolicated) AS unsymbolicated
          FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources)) s
    WHERE t.org_id = p_org AND t.app_id = p_app AND t.id = target;

    INSERT INTO app_issue_merges (org_id, app_id, number, issue_id)
    SELECT p_org, p_app, number, target FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources);
    INSERT INTO app_issue_activity (org_id, app_id, issue_id, kind, actor_id, value)
    SELECT p_org, p_app, target, 'merge', p_actor, string_agg('#' || number, ', ' ORDER BY number)
    FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources);
    DELETE FROM app_issues WHERE org_id = p_org AND app_id = p_app AND id = ANY (sources);
    RETURN cardinality(sources);
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION merge_issues(uuid, uuid, integer, integer[], uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION merge_issues(uuid, uuid, integer, integer[], uuid) TO pp_customer_api;

-- +goose Down
DROP FUNCTION merge_issues(uuid, uuid, integer, integer[], uuid);
DROP TABLE app_issue_merges;
DELETE FROM app_issue_activity WHERE kind = 'merge';
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check CHECK (kind IN ('comment', 'state', 'priority', 'assignee'));
