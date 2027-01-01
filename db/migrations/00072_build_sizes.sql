-- Build size analysis, S9 (ADR-0055): one summary per app, platform,
-- version and build, uploaded by CI; a new upload replaces it.

-- +goose Up
CREATE TABLE app_build_sizes (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    platform    text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version text NOT NULL CHECK (length(app_version) BETWEEN 1 AND 64),
    app_build   text NOT NULL CHECK (length(app_build) BETWEEN 1 AND 64),
    format      text NOT NULL CHECK (format IN ('apk', 'aab', 'ipa')),
    download    bigint NOT NULL CHECK (download >= 0),
    install     bigint NOT NULL CHECK (install >= 0),
    categories  jsonb NOT NULL CHECK (jsonb_typeof(categories) = 'array' AND jsonb_array_length(categories) <= 20),
    files       jsonb NOT NULL CHECK (jsonb_typeof(files) = 'array' AND jsonb_array_length(files) <= 50),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, platform, app_version, app_build),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
CREATE INDEX app_build_sizes_recent ON app_build_sizes (org_id, app_id, updated_at DESC);
ALTER TABLE app_build_sizes ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_build_sizes FORCE ROW LEVEL SECURITY;
CREATE POLICY app_build_sizes_tenant ON app_build_sizes USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_build_sizes_purge ON app_build_sizes FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_build_sizes_app_live ON app_build_sizes AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_build_sizes.org_id AND a.id = app_build_sizes.app_id));
GRANT SELECT, INSERT, UPDATE (format, download, install, categories, files, updated_at) ON app_build_sizes TO pp_customer_api;

-- +goose Down
DROP TABLE app_build_sizes;
