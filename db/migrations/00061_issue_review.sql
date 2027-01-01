-- Sentry-style Issues list, U3 (ADR-0043): an issue's review mark. An open
-- issue that is new, regressed or escalating is "for review" until a member
-- marks it reviewed; a regression after the mark puts it back.

-- +goose Up
ALTER TABLE app_issues ADD COLUMN reviewed_at timestamptz;
GRANT UPDATE (reviewed_at) ON app_issues TO pp_customer_api;
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check CHECK (kind IN ('comment', 'state', 'priority', 'assignee', 'merge', 'reviewed'));

-- +goose Down
DELETE FROM app_issue_activity WHERE kind = 'reviewed';
ALTER TABLE app_issue_activity DROP CONSTRAINT app_issue_activity_kind_check;
ALTER TABLE app_issue_activity ADD CONSTRAINT app_issue_activity_kind_check CHECK (kind IN ('comment', 'state', 'priority', 'assignee', 'merge'));
REVOKE UPDATE (reviewed_at) ON app_issues FROM pp_customer_api;
ALTER TABLE app_issues DROP COLUMN reviewed_at;
