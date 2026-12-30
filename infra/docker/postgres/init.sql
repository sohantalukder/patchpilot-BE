-- LOCAL DEVELOPMENT ONLY. Runs once when the compose Postgres volume is created.
-- Every password contains "local-dev-only"; internal/platform/config refuses
-- such URLs outside development and test. Production roles are provisioned
-- by infrastructure code with secrets from the secret store.

CREATE ROLE pp_owner LOGIN PASSWORD 'pp_owner-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;

CREATE ROLE pp_customer_api LOGIN PASSWORD 'pp_customer_api-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOINHERIT;
CREATE ROLE pp_admin_api LOGIN PASSWORD 'pp_admin_api-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOINHERIT;
CREATE ROLE pp_delivery_api LOGIN PASSWORD 'pp_delivery_api-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOINHERIT;
CREATE ROLE pp_worker LOGIN PASSWORD 'pp_worker-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOINHERIT;
CREATE ROLE pp_ingest_api LOGIN PASSWORD 'pp_ingest_api-local-dev-only'
    NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS NOINHERIT;

CREATE DATABASE patchpilot OWNER pp_owner;
REVOKE ALL ON DATABASE patchpilot FROM PUBLIC;
GRANT CONNECT ON DATABASE patchpilot TO pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker, pp_ingest_api;
