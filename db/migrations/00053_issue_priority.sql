-- Sentry parity S1 slice 1 (docs/plans/sentry-parity.md): issue priority and
-- sub-states. An issue opens at high priority, low for the test error and the
-- overflow issue; a member with issues.manage may change it.
-- The sub-state is worked out when read, from the issue and its hourly counts,
-- by issue_substatus, so the list, its filter and the issue page agree.

-- +goose Up
ALTER TABLE app_issues ADD COLUMN priority text NOT NULL DEFAULT 'high' CHECK (priority IN ('high', 'medium', 'low'));
UPDATE app_issues SET priority = 'low' WHERE overflow OR type = 'PatchPilotTestError';
GRANT UPDATE (priority, updated_at) ON app_issues TO pp_customer_api;

-- issue_substatus is escalating when the current and previous UTC hour hold
-- at least 10 events and three times the 7-day two-hour average before them,
-- else regressed for 7 days after a regression, else new for 7 days after
-- first seen, else ongoing. Read under the caller's row security.
-- +goose StatementBegin
CREATE FUNCTION issue_substatus(org uuid, app uuid, issue uuid, first_seen timestamptz, regressed_at timestamptz) RETURNS text
LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT CASE
        WHEN c.recent >= 10 AND c.recent >= 3 * c.prior / 84.0 THEN 'escalating'
        WHEN regressed_at > now() - interval '7 days' THEN 'regressed'
        WHEN first_seen > now() - interval '7 days' THEN 'new'
        ELSE 'ongoing' END
    FROM (SELECT coalesce(sum(h.events) FILTER (WHERE h.hour >= date_trunc('hour', now()) - interval '1 hour'), 0) AS recent,
                 coalesce(sum(h.events) FILTER (WHERE h.hour < date_trunc('hour', now()) - interval '1 hour'), 0) AS prior
          FROM app_issue_hours h
          WHERE h.org_id = org AND h.app_id = app AND h.issue_id = issue
            AND h.hour >= date_trunc('hour', now()) - interval '1 hour' - interval '7 days') c
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION issue_substatus(uuid, uuid, uuid, timestamptz, timestamptz) TO pp_customer_api;

-- +goose Down
DROP FUNCTION issue_substatus(uuid, uuid, uuid, timestamptz, timestamptz);
REVOKE UPDATE (priority) ON app_issues FROM pp_customer_api;
ALTER TABLE app_issues DROP COLUMN priority;
