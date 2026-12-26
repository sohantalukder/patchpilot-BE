-- App framework (ADR-0030). Code updates, releases and runtimes are React
-- Native only; Flutter, native (Kotlin/Swift) and Kotlin Multiplatform apps use
-- Data. Existing apps were all bare React Native and become react_native.

-- +goose Up
-- The owner is subject to forced RLS too; lift it for the backfill only
-- (the migration runs in one transaction).
ALTER TABLE apps NO FORCE ROW LEVEL SECURITY;
ALTER TABLE apps DROP CONSTRAINT apps_framework_check;
UPDATE apps SET framework = 'react_native' WHERE framework = 'react_native_bare';
ALTER TABLE apps FORCE ROW LEVEL SECURITY;
ALTER TABLE apps
    ALTER COLUMN framework SET DEFAULT 'react_native',
    ADD CONSTRAINT apps_framework_check CHECK (framework IN ('react_native', 'flutter', 'native', 'kotlin_multiplatform'));
GRANT UPDATE (framework) ON apps TO pp_customer_api;

-- +goose Down
-- Before this migration every app was bare React Native, so rolling back
-- records every app that way again.
REVOKE UPDATE (framework) ON apps FROM pp_customer_api;
ALTER TABLE apps NO FORCE ROW LEVEL SECURITY;
ALTER TABLE apps DROP CONSTRAINT apps_framework_check, ALTER COLUMN framework DROP DEFAULT;
UPDATE apps SET framework = 'react_native_bare';
ALTER TABLE apps FORCE ROW LEVEL SECURITY;
ALTER TABLE apps ADD CONSTRAINT apps_framework_check CHECK (framework = 'react_native_bare');
