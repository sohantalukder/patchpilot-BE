-- Sentry parity S1 slice 3 (docs/plans/sentry-parity.md): resolve in the next
-- release and ignore until a condition. An issue resolved in the next release
-- keeps the newest app version it was seen in and regresses only on a newer
-- one, compared number by number ("2.10" is newer than "2.9"). An ignored
-- issue comes back when its time runs out, after a number of further events,
-- or when it escalates. The worker applies both as each error arrives.

-- +goose Up
ALTER TABLE app_issues
    ADD COLUMN resolved_version text CHECK (char_length(resolved_version) <= 64),
    ADD COLUMN ignore_until timestamptz,
    ADD COLUMN ignore_events_left integer CHECK (ignore_events_left > 0),
    ADD COLUMN ignore_until_escalating boolean NOT NULL DEFAULT false;
GRANT UPDATE (resolved_version, ignore_until, ignore_events_left, ignore_until_escalating) ON app_issues TO pp_customer_api;

-- app_version_key orders app versions by their numbers in turn; text between them is ignored.
-- +goose StatementBegin
CREATE FUNCTION app_version_key(v text) RETURNS numeric[] LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog AS $$
    SELECT coalesce(array_agg(m[1]::numeric ORDER BY n), '{}') FROM regexp_matches(coalesce(v, ''), '[0-9]{1,30}', 'g') WITH ORDINALITY AS t(m, n)
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION app_version_key(text) TO pp_worker, pp_customer_api;
GRANT EXECUTE ON FUNCTION issue_substatus(uuid, uuid, uuid, timestamptz, timestamptz) TO pp_worker;

-- +goose Down
REVOKE EXECUTE ON FUNCTION issue_substatus(uuid, uuid, uuid, timestamptz, timestamptz) FROM pp_worker;
DROP FUNCTION app_version_key(text);
REVOKE UPDATE (resolved_version, ignore_until, ignore_events_left, ignore_until_escalating) ON app_issues FROM pp_customer_api;
ALTER TABLE app_issues DROP COLUMN resolved_version, DROP COLUMN ignore_until, DROP COLUMN ignore_events_left, DROP COLUMN ignore_until_escalating;
