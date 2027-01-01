-- More context, S6 slice b: files an app attaches to an error, in the
-- existing attachment slots as kind 'file' with a name and a type (ADR-0051
-- §3), and Flutter obfuscation maps as symbol files by Dart build ID (§9).

-- +goose Up
ALTER TABLE app_attachments ADD COLUMN name text CHECK (char_length(name) BETWEEN 1 AND 128);
ALTER TABLE app_attachments ADD COLUMN content_type text CHECK (content_type IN ('text/plain', 'application/json', 'image/png', 'image/jpeg'));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames', 'anr', 'tombstone', 'file'));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_report_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_report_check
    CHECK ((kind IN ('anr', 'tombstone', 'file')) = (width IS NULL AND height IS NULL));
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_file_check CHECK ((kind = 'file') = (name IS NOT NULL AND content_type IS NOT NULL));
GRANT SELECT (name, content_type) ON app_attachments TO pp_worker, pp_customer_api;

ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_kind_check;
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_kind_check CHECK (kind IN ('js_source_map', 'r8_mapping', 'native_lines', 'dart_obfuscation'));

-- +goose Down
DELETE FROM symbol_files WHERE kind = 'dart_obfuscation';
ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_kind_check;
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_kind_check CHECK (kind IN ('js_source_map', 'r8_mapping', 'native_lines'));
DELETE FROM app_attachments WHERE kind = 'file';
REVOKE SELECT (name, content_type) ON app_attachments FROM pp_worker, pp_customer_api;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_file_check;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_report_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_report_check
    CHECK ((kind IN ('anr', 'tombstone')) = (width IS NULL AND height IS NULL));
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames', 'anr', 'tombstone'));
ALTER TABLE app_attachments DROP COLUMN content_type;
ALTER TABLE app_attachments DROP COLUMN name;
