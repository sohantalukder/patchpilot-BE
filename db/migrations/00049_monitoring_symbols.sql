-- P14 app monitoring, phase A3 (ADR-0036 §18, §19): readable JavaScript.
-- A source map is uploaded per bundle, by the bundle's SHA-256, with the new
-- token scope symbols:write; the first map for a bundle wins. The worker
-- parses it into a compact lookup kept in the monitoring bucket. An error
-- whose map is missing for a code version first seen in the last day waits
-- up to 10 minutes in the inbox (held_until) before it is grouped.

-- +goose Up
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write',
        'updates:write', 'deployments:write', 'data:read', 'data:write', 'store:read', 'store:write', 'symbols:write']::text[]);

CREATE TABLE symbol_files (
    org_id        uuid NOT NULL,
    app_id        uuid NOT NULL,
    id            uuid NOT NULL,
    bundle_sha256 text NOT NULL CHECK (bundle_sha256 ~ '^[0-9a-f]{64}$'),
    kind          text NOT NULL CHECK (kind = 'js_source_map'),
    platform      text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version   text CHECK (char_length(app_version) <= 64),
    map_sha256    text NOT NULL CHECK (map_sha256 ~ '^[0-9a-f]{64}$'),
    size_bytes    bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 67108864),
    status        text NOT NULL DEFAULT 'awaiting_upload' CHECK (status IN ('awaiting_upload', 'processing', 'ready', 'rejected')),
    reject_reason text CHECK (char_length(reject_reason) <= 200),
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    ready_at      timestamptz,
    PRIMARY KEY (org_id, app_id, id),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
-- One live map per bundle: an upload that is ready or under way holds the bundle.
CREATE UNIQUE INDEX symbol_files_bundle ON symbol_files (org_id, app_id, bundle_sha256) WHERE status IN ('processing', 'ready');
CREATE INDEX symbol_files_lookup ON symbol_files (org_id, app_id, bundle_sha256, created_at DESC);

ALTER TABLE symbol_files ENABLE ROW LEVEL SECURITY;
ALTER TABLE symbol_files FORCE ROW LEVEL SECURITY;
CREATE POLICY symbol_files_tenant ON symbol_files USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY symbol_files_purge ON symbol_files FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY symbol_files_app_live ON symbol_files AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = symbol_files.org_id AND a.id = symbol_files.app_id));

GRANT SELECT, INSERT, UPDATE (status, reject_reason) ON symbol_files TO pp_customer_api;
GRANT SELECT, UPDATE (status, reject_reason, ready_at) ON symbol_files TO pp_worker;

ALTER TABLE app_error_inbox ADD COLUMN held_until timestamptz;
GRANT UPDATE (held_until) ON app_error_inbox TO pp_worker;

-- +goose Down
REVOKE UPDATE (held_until) ON app_error_inbox FROM pp_worker;
ALTER TABLE app_error_inbox DROP COLUMN held_until;
DROP TABLE symbol_files;
DELETE FROM api_tokens WHERE 'symbols:write' = ANY (scopes);
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write', 'artifacts:write', 'roots:write',
        'updates:write', 'deployments:write', 'data:read', 'data:write', 'store:read', 'store:write']::text[]);
