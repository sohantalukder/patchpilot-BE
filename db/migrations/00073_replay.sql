-- Session replay, S10 (ADR-0056): a replay sample rate per app, and replay
-- segments in the attachment slots as kind 'replay', naming their session.

-- +goose Up
ALTER TABLE app_monitoring_settings ADD COLUMN replay_sample_rate real NOT NULL DEFAULT 0 CHECK (replay_sample_rate BETWEEN 0 AND 1);
GRANT UPDATE (replay_sample_rate) ON app_monitoring_settings TO pp_customer_api;

ALTER TABLE app_attachments ADD COLUMN session_id uuid, ADD COLUMN segment integer CHECK (segment BETWEEN 0 AND 59), ADD COLUMN segment_at timestamptz,
    -- frame_times are each frame's milliseconds before segment_at, as the record named them.
    ADD COLUMN frame_times jsonb CHECK (jsonb_typeof(frame_times) = 'array');
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames', 'anr', 'tombstone', 'file', 'replay'));
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_replay_check
    CHECK ((kind = 'replay') = (session_id IS NOT NULL AND segment IS NOT NULL AND segment_at IS NOT NULL AND frame_times IS NOT NULL));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_frames_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_frames_check CHECK ((kind IN ('frames', 'replay')) = (frame_sizes IS NOT NULL));
CREATE INDEX app_attachments_replay ON app_attachments (org_id, app_id, session_id, segment) WHERE kind = 'replay';
GRANT SELECT (session_id, segment, segment_at, frame_times) ON app_attachments TO pp_worker, pp_customer_api;
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check
    CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'replay', 'unknown', 'dropped'));

-- +goose Down
DELETE FROM monitor_ingest_daily WHERE kind = 'replay';
ALTER TABLE monitor_ingest_daily DROP CONSTRAINT monitor_ingest_daily_kind_check;
ALTER TABLE monitor_ingest_daily ADD CONSTRAINT monitor_ingest_daily_kind_check CHECK (kind IN ('log', 'error', 'session', 'span', 'metric', 'unknown', 'dropped'));
DELETE FROM app_attachments WHERE kind = 'replay';
REVOKE SELECT (session_id, segment, segment_at, frame_times) ON app_attachments FROM pp_worker, pp_customer_api;
DROP INDEX app_attachments_replay;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_frames_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_frames_check CHECK ((kind = 'frames') = (frame_sizes IS NOT NULL));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_replay_check;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames', 'anr', 'tombstone', 'file'));
ALTER TABLE app_attachments DROP COLUMN frame_times, DROP COLUMN segment_at, DROP COLUMN segment, DROP COLUMN session_id;
REVOKE UPDATE (replay_sample_rate) ON app_monitoring_settings FROM pp_customer_api;
ALTER TABLE app_monitoring_settings DROP COLUMN replay_sample_rate;
