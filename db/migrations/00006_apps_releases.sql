-- P3: apps, platforms, channels, runtimes and releases (ADR-0012).
-- Tenant tables (ADR-0004): org_id on every row, UNIQUE (org_id, id), forced RLS.
-- Children reference parents with composite keys that include org_id, so no
-- row can point into another organization, and a release can only use a
-- runtime of its own app and platform. Runtimes and releases are append-only.

-- +goose Up
CREATE TABLE apps (
    id         uuid NOT NULL DEFAULT uuidv7(),
    org_id     uuid NOT NULL REFERENCES organizations (id),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    slug       text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
    framework  text NOT NULL CHECK (framework = 'react_native_bare'),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, slug)
);

CREATE TABLE app_platforms (
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    platform   text NOT NULL CHECK (platform IN ('android', 'ios')),
    -- Android application ID or iOS bundle ID.
    store_id   text NOT NULL CHECK (char_length(store_id) <= 155 AND store_id ~ '^[A-Za-z][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)+$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, platform),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id)
);

CREATE TABLE channels (
    id         uuid NOT NULL DEFAULT uuidv7(),
    org_id     uuid NOT NULL,
    app_id     uuid NOT NULL,
    name       text NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,38}$'),
    protected  boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, name),
    FOREIGN KEY (org_id, app_id) REFERENCES apps (org_id, id),
    CHECK (name <> 'production' OR protected)
);

CREATE TABLE runtimes (
    id                uuid NOT NULL DEFAULT uuidv7(),
    org_id            uuid NOT NULL,
    app_id            uuid NOT NULL,
    platform          text NOT NULL,
    fingerprint       text NOT NULL CHECK (fingerprint ~ '^rn1-[0-9a-f]{64}$'),
    -- The validated canonical inputs the fingerprint was computed from.
    inputs            jsonb NOT NULL CHECK (jsonb_typeof(inputs) = 'object' AND octet_length(inputs::text) <= 65536),
    framework_version text NOT NULL CHECK (char_length(framework_version) BETWEEN 1 AND 64),
    engine_version    text NOT NULL CHECK (char_length(engine_version) BETWEEN 1 AND 64),
    build_variant     text NOT NULL CHECK (build_variant ~ '^[A-Za-z0-9_-]{1,64}$'),
    created_by_type   text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by        uuid NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, platform, id),
    UNIQUE (org_id, app_id, platform, fingerprint),
    FOREIGN KEY (org_id, app_id, platform) REFERENCES app_platforms (org_id, app_id, platform)
);

CREATE TABLE releases (
    id              uuid NOT NULL DEFAULT uuidv7(),
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    platform        text NOT NULL,
    runtime_id      uuid NOT NULL,
    version         text NOT NULL CHECK (version ~ '^[0-9A-Za-z][0-9A-Za-z.+-]{0,31}$'),
    build           text NOT NULL CHECK (build ~ '^[0-9A-Za-z][0-9A-Za-z.+-]{0,31}$'),
    created_by_type text NOT NULL CHECK (created_by_type IN ('identity', 'api_token')),
    created_by      uuid NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, app_id, platform, version, build),
    -- The runtime must belong to the same organization, app and platform.
    FOREIGN KEY (org_id, app_id, platform, runtime_id) REFERENCES runtimes (org_id, app_id, platform, id)
);
CREATE INDEX releases_app_time ON releases (org_id, app_id, created_at DESC);

ALTER TABLE apps ENABLE ROW LEVEL SECURITY;
ALTER TABLE apps FORCE ROW LEVEL SECURITY;
CREATE POLICY apps_tenant ON apps
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE app_platforms ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_platforms FORCE ROW LEVEL SECURITY;
CREATE POLICY app_platforms_tenant ON app_platforms
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE channels FORCE ROW LEVEL SECURITY;
CREATE POLICY channels_tenant ON channels
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE runtimes ENABLE ROW LEVEL SECURITY;
ALTER TABLE runtimes FORCE ROW LEVEL SECURITY;
CREATE POLICY runtimes_tenant ON runtimes
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
ALTER TABLE releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE releases FORCE ROW LEVEL SECURITY;
CREATE POLICY releases_tenant ON releases
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE (name) ON apps TO pp_customer_api;
GRANT SELECT, INSERT ON app_platforms, channels, runtimes, releases TO pp_customer_api;

-- P3 token scopes (ADR-0012).
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read', 'apps:read', 'releases:write']::text[]);

-- +goose Down
-- Rolling back removes P3 data, including tokens that hold P3 scopes.
-- The owner is subject to forced RLS too; lift it for this cleanup only
-- (the migration runs in one transaction).
ALTER TABLE api_tokens NO FORCE ROW LEVEL SECURITY;
DELETE FROM api_tokens WHERE NOT scopes <@ ARRAY['org:read']::text[];
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scopes_check;
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_scopes_check
    CHECK (cardinality(scopes) BETWEEN 1 AND 16 AND scopes <@ ARRAY['org:read']::text[]);
DROP TABLE releases;
DROP TABLE runtimes;
DROP TABLE channels;
DROP TABLE app_platforms;
DROP TABLE apps;
