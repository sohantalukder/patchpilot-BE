-- Sentry parity S1 slice 7 (docs/plans/sentry-parity.md): bookmarks and
-- saved searches. Both belong to one member: a bookmark marks an issue for
-- them, a saved search keeps a named Issues filter for one app (at most 20
-- each, enforced by customer-api). Leaving the organization deletes them.

-- +goose Up
CREATE TABLE app_issue_bookmarks (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    issue_id    uuid NOT NULL,
    identity_id uuid NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, issue_id, identity_id),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE,
    FOREIGN KEY (org_id, identity_id) REFERENCES memberships (org_id, identity_id) ON DELETE CASCADE
);
CREATE INDEX app_issue_bookmarks_member ON app_issue_bookmarks (org_id, app_id, identity_id);

CREATE TABLE app_saved_searches (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    id          uuid NOT NULL DEFAULT uuidv7(),
    identity_id uuid NOT NULL,
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    filter      jsonb NOT NULL CHECK (jsonb_typeof(filter) = 'object' AND octet_length(filter::text) <= 2048),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    FOREIGN KEY (org_id, identity_id) REFERENCES memberships (org_id, identity_id) ON DELETE CASCADE
);
CREATE INDEX app_saved_searches_member ON app_saved_searches (org_id, app_id, identity_id, created_at);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['app_issue_bookmarks', 'app_saved_searches'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
                       ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting(''app.purge_org_id'', true), '''')::uuid)', t || '_purge', t);
        EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO pp_customer_api USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = %I.org_id AND a.id = %I.app_id))',
                       t || '_app_live', t, t, t);
        EXECUTE format('GRANT SELECT, INSERT, DELETE ON %I TO pp_customer_api', t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE app_saved_searches;
DROP TABLE app_issue_bookmarks;
