-- Sentry parity S1 slice 2 (docs/plans/sentry-parity.md): an issue's
-- assignee, comments and activity. The assignee is a member of the
-- organization and is cleared when that membership ends. Activity rows record
-- who changed state, priority or assignee and every comment; first seen and
-- regressions come from the issue's own dates. Activity keeps the actor's ID
-- after they leave, shown without a name.

-- +goose Up
ALTER TABLE app_issues ADD COLUMN assignee_id uuid;
ALTER TABLE app_issues ADD CONSTRAINT app_issues_assignee_fkey
    FOREIGN KEY (org_id, assignee_id) REFERENCES memberships (org_id, identity_id) ON DELETE SET NULL (assignee_id);
CREATE INDEX app_issues_assignee ON app_issues (org_id, app_id, assignee_id) WHERE assignee_id IS NOT NULL;
GRANT UPDATE (assignee_id) ON app_issues TO pp_customer_api;

CREATE TABLE app_issue_activity (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    issue_id   uuid NOT NULL,
    id         uuid NOT NULL DEFAULT uuidv7(),
    kind       text NOT NULL CHECK (kind IN ('comment', 'state', 'priority', 'assignee')),
    actor_id   uuid NOT NULL,
    value      text CHECK (char_length(value) <= 64),
    body       text CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id, issue_id) REFERENCES app_issues (org_id, app_id, id) ON DELETE CASCADE,
    CHECK ((kind = 'comment') = (body IS NOT NULL))
);
CREATE INDEX app_issue_activity_issue ON app_issue_activity (org_id, app_id, issue_id, created_at);
ALTER TABLE app_issue_activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_issue_activity FORCE ROW LEVEL SECURITY;
CREATE POLICY app_issue_activity_tenant ON app_issue_activity USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_issue_activity_purge ON app_issue_activity FOR ALL TO pp_owner
    USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_issue_activity_app_live ON app_issue_activity AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_issue_activity.org_id AND a.id = app_issue_activity.app_id));
GRANT SELECT, INSERT, DELETE ON app_issue_activity TO pp_customer_api;

-- +goose Down
DROP TABLE app_issue_activity;
REVOKE UPDATE (assignee_id) ON app_issues FROM pp_customer_api;
ALTER TABLE app_issues DROP COLUMN assignee_id;
