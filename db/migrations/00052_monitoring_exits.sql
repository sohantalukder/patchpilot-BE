-- P14 app monitoring, phase B1 (ADR-0036 §8, §19): Android exit records.
-- An ANR trace or a native tombstone travels in the attachment slots of its
-- error record, as kind anr or tombstone with no image size. The worker reads
-- the raw report while it groups the error and deletes the row; a report is
-- never stored past that. Symbol files gain R8 mappings, named by the app
-- build, and native line tables, named by the GNU build ID: bundle_sha256
-- becomes debug_id, whose form depends on the kind.

-- +goose Up
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames', 'anr', 'tombstone'));
ALTER TABLE app_attachments ALTER COLUMN width DROP NOT NULL, ALTER COLUMN height DROP NOT NULL;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_report_check
    CHECK ((kind IN ('anr', 'tombstone')) = (width IS NULL AND height IS NULL));

ALTER TABLE symbol_files RENAME COLUMN bundle_sha256 TO debug_id;
ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_bundle_sha256_check;
ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_kind_check;
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_kind_check CHECK (kind IN ('js_source_map', 'r8_mapping', 'native_lines'));
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_debug_id_check CHECK (CASE kind
    WHEN 'js_source_map' THEN debug_id ~ '^[0-9a-f]{64}$'
    WHEN 'r8_mapping' THEN debug_id ~ '^[0-9]{1,19}$'
    ELSE debug_id ~ '^[0-9a-f]{8,64}$' END);
DROP INDEX symbol_files_bundle;
DROP INDEX symbol_files_lookup;
CREATE UNIQUE INDEX symbol_files_debug_id ON symbol_files (org_id, app_id, kind, debug_id) WHERE status IN ('processing', 'ready');
CREATE INDEX symbol_files_lookup ON symbol_files (org_id, app_id, kind, debug_id, created_at DESC);

-- +goose Down
DELETE FROM symbol_files WHERE kind <> 'js_source_map';
DROP INDEX symbol_files_lookup;
DROP INDEX symbol_files_debug_id;
CREATE UNIQUE INDEX symbol_files_bundle ON symbol_files (org_id, app_id, debug_id) WHERE status IN ('processing', 'ready');
CREATE INDEX symbol_files_lookup ON symbol_files (org_id, app_id, debug_id, created_at DESC);
ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_debug_id_check;
ALTER TABLE symbol_files DROP CONSTRAINT symbol_files_kind_check;
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_kind_check CHECK (kind = 'js_source_map');
ALTER TABLE symbol_files ADD CONSTRAINT symbol_files_bundle_sha256_check CHECK (debug_id ~ '^[0-9a-f]{64}$');
ALTER TABLE symbol_files RENAME COLUMN debug_id TO bundle_sha256;

DELETE FROM app_attachments WHERE kind IN ('anr', 'tombstone');
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_report_check;
ALTER TABLE app_attachments ALTER COLUMN width SET NOT NULL, ALTER COLUMN height SET NOT NULL;
ALTER TABLE app_attachments DROP CONSTRAINT app_attachments_kind_check;
ALTER TABLE app_attachments ADD CONSTRAINT app_attachments_kind_check CHECK (kind IN ('screenshot', 'frames'));
