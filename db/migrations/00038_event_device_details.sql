-- P12 insights slice 6 (founder approval 2026-12-26, ADR-0017 amendment):
-- event batches may say which OS version (major.minor) and SDK version the
-- device runs. Both are optional, so older SDKs keep working. Device model,
-- IP address and free text stay out: together they can single out a person.

-- +goose Up
ALTER TABLE device_events
    ADD COLUMN os_version text CHECK (os_version ~ '^[0-9]{1,3}(\.[0-9]{1,3})?$'),
    ADD COLUMN sdk_version text CHECK (sdk_version ~ '^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-[0-9A-Za-z.]{1,20})?$');

CREATE OR REPLACE VIEW update_device_status WITH (security_invoker = true) AS
SELECT org_id, app_id, update_id, installation_id, platform, runtime_id, channel, tries, first_seen, last_seen,
    CASE
        WHEN rolled_back IS NOT NULL THEN 'rollback.' || coalesce(rollback_error, 'unhealthy')
        WHEN healthy THEN NULL
        WHEN started IS NOT NULL THEN CASE WHEN started < now() - interval '1 day' THEN 'stuck.unconfirmed' END
        WHEN downloaded IS NOT NULL THEN CASE WHEN downloaded < now() - interval '7 days' THEN 'stuck.not_started' END
        WHEN failed IS NOT NULL THEN 'download.' || coalesce(download_error, 'network')
    END AS problem,
    os_version, sdk_version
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
        max(occurred_at)::timestamptz AS last_seen,
        (array_agg(os_version ORDER BY occurred_at DESC) FILTER (WHERE os_version IS NOT NULL))[1]::text AS os_version,
        (array_agg(sdk_version ORDER BY occurred_at DESC) FILTER (WHERE sdk_version IS NOT NULL))[1]::text AS sdk_version
    FROM device_events
    WHERE update_id IS NOT NULL
    GROUP BY org_id, app_id, update_id, installation_id
) per_installation;

-- +goose Down
DROP VIEW update_device_status;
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
GRANT SELECT ON update_device_status TO pp_customer_api;
ALTER TABLE device_events DROP COLUMN sdk_version, DROP COLUMN os_version;
