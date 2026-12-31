-- customer-api: an app's monitoring setup (ADR-0036, P14 A1).

-- MonitoringSetup is the app's settings row and the first UTC day a record
-- was accepted, which only happens once a device has consent.
-- name: MonitoringSetup :one
SELECT s.monitoring, s.sdk_seen_at, s.test_error_at, s.updated_at,
       (SELECT min(d.day) FROM monitor_ingest_daily d
        WHERE d.org_id = s.org_id AND d.app_id = s.app_id AND d.kind IN ('log', 'error', 'session') AND d.outcome = 'accepted')::date AS first_record_day
FROM app_monitoring_settings s WHERE s.org_id = sqlc.arg(org_id) AND s.app_id = sqlc.arg(app_id);

-- name: SetMonitoring :exec
INSERT INTO app_monitoring_settings (org_id, app_id, monitoring) VALUES (sqlc.arg(org_id), sqlc.arg(app_id), sqlc.arg(monitoring))
ON CONFLICT (org_id, app_id) DO UPDATE SET monitoring = excluded.monitoring, updated_at = now();
