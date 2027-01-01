-- Sentry-style issue page, U2 (ADR-0042): the packages an app build was made
-- with, uploaded by CI with the CLI (symbols:write), never by devices. One row
-- per app, platform, version and build; a new upload replaces the list.

-- +goose Up
CREATE TABLE app_build_packages (
    org_id      uuid NOT NULL,
    app_id      uuid NOT NULL,
    platform    text NOT NULL CHECK (platform IN ('android', 'ios')),
    app_version text NOT NULL CHECK (length(app_version) BETWEEN 1 AND 64),
    app_build   text NOT NULL CHECK (length(app_build) BETWEEN 1 AND 64),
    packages    jsonb NOT NULL CHECK (jsonb_typeof(packages) = 'array' AND jsonb_array_length(packages) BETWEEN 1 AND 2000),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, platform, app_version, app_build),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);
ALTER TABLE app_build_packages ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_build_packages FORCE ROW LEVEL SECURITY;
CREATE POLICY app_build_packages_tenant ON app_build_packages USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY app_build_packages_purge ON app_build_packages FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
CREATE POLICY app_build_packages_app_live ON app_build_packages AS RESTRICTIVE FOR ALL TO pp_customer_api
    USING (EXISTS (SELECT 1 FROM public.apps a WHERE a.org_id = app_build_packages.org_id AND a.id = app_build_packages.app_id));
GRANT SELECT, INSERT, UPDATE (packages, updated_at) ON app_build_packages TO pp_customer_api;

-- +goose Down
DROP TABLE app_build_packages;
