-- P12: edit name and username in place (founder decision 2026-12-26,
-- ADR-0003 amendment 3d). Each customer session keeps the IdP refresh token
-- its sign-in brought, sealed (AES-256-GCM under IDP_TOKEN_KEY, bound to the
-- row ID), so the console can call the IdP's own-account API. The token lives
-- as long as its session: revoking the session deletes it.

-- +goose Up
CREATE TABLE auth.idp_refresh_tokens (
    id          uuid PRIMARY KEY,
    session_id  uuid NOT NULL UNIQUE REFERENCES auth.sessions (id) ON DELETE CASCADE,
    sealed      bytea NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, DELETE ON auth.idp_refresh_tokens TO pp_customer_api;
GRANT UPDATE (sealed, updated_at) ON auth.idp_refresh_tokens TO pp_customer_api;

-- A sign-in waiting for its email code holds the sealed token until then.
ALTER TABLE auth.pending_logins ADD COLUMN refresh_token_id uuid, ADD COLUMN refresh_token_sealed bytea;

-- +goose StatementBegin
CREATE FUNCTION auth.drop_idp_refresh_token() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM auth.idp_refresh_tokens WHERE session_id = NEW.id;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER sessions_revoked_drop_idp_refresh_token
    AFTER UPDATE OF revoked_at ON auth.sessions
    FOR EACH ROW WHEN (NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION auth.drop_idp_refresh_token();

-- +goose Down
DROP TRIGGER sessions_revoked_drop_idp_refresh_token ON auth.sessions;
DROP FUNCTION auth.drop_idp_refresh_token();
ALTER TABLE auth.pending_logins DROP COLUMN refresh_token_id, DROP COLUMN refresh_token_sealed;
DROP TABLE auth.idp_refresh_tokens;
