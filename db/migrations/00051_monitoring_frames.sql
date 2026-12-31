-- P14 app monitoring, phase A5 (ADR-0036 §9, §20): the masked frames of the
-- 30 seconds before an error, as one bundle of JPEGs per error in the same
-- slots as screenshots. frame_sizes holds the [width, height] of each frame
-- the record named, oldest first, which the worker checks the bundle against.

-- +goose Up
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames'));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_raw_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_raw_check CHECK (octet_length(raw) BETWEEN 1 AND 2097152);
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_size_bytes_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_size_bytes_check CHECK (size_bytes BETWEEN 0 AND 4194304);
ALTER TABLE app_attachments ADD COLUMN frame_sizes jsonb
    CHECK (jsonb_typeof(frame_sizes) = 'array' AND jsonb_array_length(frame_sizes) BETWEEN 1 AND 30);
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_frames_check CHECK ((kind = 'frames') = (frame_sizes IS NOT NULL));
GRANT SELECT (kind) ON app_attachments TO pp_ingest_api;
GRANT UPDATE (capture_video) ON app_monitoring_settings TO pp_customer_api;

-- +goose Down
REVOKE UPDATE (capture_video) ON app_monitoring_settings FROM pp_customer_api;
UPDATE app_monitoring_settings SET capture_video = false;
REVOKE SELECT (kind) ON app_attachments FROM pp_ingest_api;
DELETE FROM app_attachments WHERE kind = 'frames';
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_frames_check;
ALTER TABLE app_attachments DROP COLUMN frame_sizes;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_size_bytes_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_size_bytes_check CHECK (size_bytes BETWEEN 0 AND 1048576);
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_raw_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_raw_check CHECK (octet_length(raw) BETWEEN 1 AND 1048576);
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind = 'screenshot');
