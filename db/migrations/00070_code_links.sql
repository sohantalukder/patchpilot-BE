-- Code links, S7 (ADR-0052): code mappings, ownership rules and tracker
-- targets per app; the commits of a release, uploaded by CI; tracker links
-- on issues; and assignment by ownership rules, recorded without an actor.

-- +goose Up
ALTER TABLE app_monitoring_settings
    ADD COLUMN code_mappings text NOT NULL DEFAULT '' CHECK (octet_length(code_mappings) <= 4096),
    ADD COLUMN ownership_rules text NOT NULL DEFAULT '' CHECK (octet_length(ownership_rules) <= 4096),
    -- ownership_owners is the rules as saved, each email resolved to its member: [{kind, glob, identity}].
    ADD COLUMN ownership_owners jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(ownership_owners) = 'array' AND jsonb_array_length(ownership_owners) <= 50),
    ADD COLUMN auto_assign boolean NOT NULL DEFAULT false,
    ADD COLUMN trackers text NOT NULL DEFAULT '' CHECK (octet_length(trackers) <= 1024);
GRANT UPDATE (code_mappings, ownership_rules, ownership_owners, auto_assign, trackers) ON app_monitoring_settings TO pp_customer_api;
GRANT SELECT (ownership_owners, auto_assign) ON app_monitoring_settings TO pp_worker;

CREATE TABLE app_release_commits (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    platform    text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version text NOT NULL CHECK (length(app_version) BETWEEN 1 AND 64),
    app_build   text NOT NULL CHECK (length(app_build) BETWEEN 1 AND 64),
    commits     jsonb NOT NULL CHECK (jsonb_typeof(commits) = 'array' AND jsonb_array_length(commits) BETWEEN 1 AND 500),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, platform, app_version, app_build),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
ALTER TABLE app_release_commits ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_release_commits FORCE ROW LEVEL SECURITY;
CREATE POLICY app_release_commits_tenant ON app_release_commits USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_release_commits_purge ON app_release_commits FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_release_commits_app_live ON app_release_commits AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_release_commits.org_id AND a.id = app_release_commits.app_id));
GRANT SELECT, INSERT, UPDATE (commits, updated_at) ON app_release_commits TO pp_customer_api;

CREATE TABLE app_issue_links (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    issue_id   uuid NOT NULL,
    id         uuid NOT NULL DEFAULT uuidv7(),
    url        text NOT NULL CHECK (url ~ '^https://[^\s]+$' AND char_length(url) <= 2048),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    UNIQUE (org_id, app_id, issue_id, url),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE
);
ALTER TABLE app_issue_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_issue_links FORCE ROW LEVEL SECURITY;
CREATE POLICY app_issue_links_tenant ON app_issue_links USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_issue_links_purge ON app_issue_links FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_issue_links_app_live ON app_issue_links AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_issue_links.org_id AND a.id = app_issue_links.app_id));
GRANT SELECT, INSERT, DELETE ON app_issue_links TO pp_customer_api;

ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check
    CHECK (kind IN ('comment', 'state', 'priority', 'assignee', 'merge', 'reviewed', 'link'));
ALTER TABLE app_issue_activity ALTER COLUMN actor_id DROP NOT NULL;
-- Only an assignment by ownership rules has no actor.
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_actor_check CHECK (actor_id IS NOT NULL OR kind = 'assignee');

-- +goose StatementBegin
-- issue_auto_assign assigns a new issue to the member ownership rules named,
-- when that identity is still a member, and records it without an actor.
CREATE FUNCTION issue_auto_assign(p_org uuid, p_app uuid, p_issue uuid, p_identity uuid)
    RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    UPDATE app_issues SET assignee_id = p_identity, updated_at = now()
    WHERE org_id = p_org AND app_id = p_app AND id = p_issue AND assignee_id IS NULL
      AND EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = p_org AND m.identity_id = p_identity);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    INSERT INTO app_issue_activity (org_id, app_id, issue_id, kind, actor_id, value)
    VALUES (p_org, p_app, p_issue, 'assignee', NULL, p_identity::text);
    RETURN true;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION issue_auto_assign(uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION issue_auto_assign(uuid, uuid, uuid, uuid) TO pp_worker;

-- +goose Down
DROP FUNCTION issue_auto_assign(uuid, uuid, uuid, uuid);
DELETE FROM app_issue_activity WHERE actor_id IS NULL OR kind = 'link';
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_actor_check;
ALTER TABLE app_issue_activity ALTER COLUMN actor_id SET NOT NULL;
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check
    CHECK (kind IN ('comment', 'state', 'priority', 'assignee', 'merge', 'reviewed'));
DROP TABLE app_issue_links;
DROP TABLE app_release_commits;
REVOKE SELECT (ownership_owners, auto_assign) ON app_monitoring_settings FROM pp_worker;
REVOKE UPDATE (code_mappings, ownership_rules, ownership_owners, auto_assign, trackers) ON app_monitoring_settings FROM pp_customer_api;
ALTER TABLE app_monitoring_settings DROP COLUMN trackers, DROP COLUMN auto_assign, DROP COLUMN ownership_owners,
    DROP COLUMN ownership_rules, DROP COLUMN code_mappings;
