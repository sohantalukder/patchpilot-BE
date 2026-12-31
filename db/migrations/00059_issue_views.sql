-- Sentry-style issue page, U1 (docs/plans/sentry-ui-parity.md): who has seen
-- an issue. Opening an issue page records the member and the time; the page
-- lists them. A member's rows go when they leave the organization.

-- +goose Up
CREATE TABLE app_issue_views (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    issue_id    uuid NOT NULL,
    identity_id uuid NOT NULL,
    seen_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, issue_id, identity_id),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE,
    FOREIGN KEY (org_id, identity_id) REFERENCES memberships (org_id, identity_id) ON DELETE CASCADE
);
ALTER TABLE app_issue_views ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_issue_views FORCE ROW LEVEL SECURITY;
CREATE POLICY app_issue_views_tenant ON app_issue_views USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_issue_views_purge ON app_issue_views FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_issue_views_app_live ON app_issue_views AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_issue_views.org_id AND a.id = app_issue_views.app_id));
GRANT SELECT, INSERT, UPDATE (seen_at) ON app_issue_views TO pp_customer_api;

-- +goose Down
DROP TABLE app_issue_views;
