-- P12 insights slice 2, failed devices (founder approval 2026-12-26,
-- ADR-0017 amendment). Each installation's state for each update, worked out
-- from its raw events (kept 90 days). The view runs with the caller's
-- rights (security_invoker), so tenant RLS on device_events still applies.
-- problem is NULL for an installation that is fine or still on its way, else:
--   download.<error>      its downloads keep failing and none succeeded
--   rollback.<error>      it set the update aside (unhealthy, files_changed)
--   stuck.not_started     downloaded more than 7 days ago, never started
--   stuck.unconfirmed     first started more than a day ago, neither confirmed nor rolled back

-- +goose Up
CREATE VIEW update_device_status WITH (security_invoker = true) AS
SELECT org_id, app_id, update_id, installation_id, platform, runtime_id, channel, tries, first_seen, last_seen,
    CASE
        WHEN rolled_back IS NOT NULL THEN 'rollback.' || coalesce(rollback_error, 'unhealthy')
        WHEN healthy THEN NULL
        WHEN started IS NOT NULL THEN CASE WHEN started < now() - interval '1 day' THEN 'stuck.unconfirmed' END
        WHEN downloaded IS NOT NULL THEN CASE WHEN downloaded < now() - interval '7 days' THEN 'stuck.not_started' END
        WHEN failed IS NOT NULL THEN 'download.' || coalesce(download_error, 'network')
    END AS problem
FROM (
    SELECT org_id, app_id, update_id, installation_id,
        (array_agg(platform ORDER BY occurred_at DESC))[1]::text AS platform,
        (array_agg(runtime_id ORDER BY occurred_at DESC))[1]::uuid AS runtime_id,
        (array_agg(channel ORDER BY occurred_at DESC))[1]::text AS channel,
        max(occurred_at) FILTER (WHERE type = 'update_downloaded') AS downloaded,
        max(occurred_at) FILTER (WHERE type = 'update_download_failed') AS failed,
        min(occurred_at) FILTER (WHERE type = 'update_started') AS started,
        bool_or(type = 'update_healthy') AS healthy,
        max(occurred_at) FILTER (WHERE type = 'update_rolled_back') AS rolled_back,
        (array_agg(error ORDER BY occurred_at DESC) FILTER (WHERE type = 'update_download_failed'))[1] AS download_error,
        (array_agg(error ORDER BY occurred_at DESC) FILTER (WHERE type = 'update_rolled_back'))[1] AS rollback_error,
        count(*) FILTER (WHERE type = 'update_download_failed')::int AS tries,
        min(occurred_at)::timestamptz AS first_seen,
        max(occurred_at)::timestamptz AS last_seen
    FROM device_events
    WHERE update_id IS NOT NULL
    GROUP BY org_id, app_id, update_id, installation_id
) per_installation;

-- The device views read whole events, still only in the caller's tenant.
REVOKE SELECT (org_id, app_id, installation_id, occurred_at) ON device_events FROM pp_customer_api;
GRANT SELECT ON device_events TO pp_customer_api;
GRANT SELECT ON update_device_status TO pp_customer_api;

-- +goose Down
DROP VIEW update_device_status;
REVOKE SELECT ON device_events FROM pp_customer_api;
GRANT SELECT (org_id, app_id, installation_id, occurred_at) ON device_events TO pp_customer_api;
