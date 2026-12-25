-- P9.9: a support request is written to the organization's audit log as
-- ADR-0020 says ("every step is audited on both sides"). admin-api may not
-- insert there without an active grant, so a trigger on the grant row does
-- it; it only fires on a real request, so the row can't be forged. The
-- request ID comes from app.request_id, which admin-api sets with app.staff_id.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION support_grant_requested() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prior text := current_setting('app.org_id', true);
BEGIN
    PERFORM set_config('app.org_id', NEW.org_id::text, true);
    INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
    VALUES (NEW.org_id, 'support.request', 'success', coalesce(nullif(current_setting('app.request_id', true), ''), 'internal'),
            'system', 'staff_identity', NEW.staff_id);
    PERFORM set_config('app.org_id', coalesce(prior, ''), true);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION support_grant_requested() FROM PUBLIC;
CREATE TRIGGER support_grant_requested AFTER INSERT ON support_grants FOR EACH ROW EXECUTE FUNCTION support_grant_requested();

-- +goose Down
DROP TRIGGER support_grant_requested ON support_grants;
DROP FUNCTION support_grant_requested();
