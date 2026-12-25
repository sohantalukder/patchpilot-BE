-- P9.2: staff incident holds (ADR-0021). A hold pauses one active deployment
-- and keeps customers from resuming it until security staff release it.
-- admin-api changes deployments only through the two functions below.

-- +goose Up
CREATE TABLE deployment_holds (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id        uuid NOT NULL REFERENCES organizations (id),
    deployment_id uuid NOT NULL,
    staff_id      uuid NOT NULL REFERENCES staff.identities (id),
    staff_name    text NOT NULL CHECK (char_length(staff_name) BETWEEN 1 AND 100),
    reason        text NOT NULL CHECK (char_length(reason) BETWEEN 10 AND 500),
    held_at       timestamptz NOT NULL DEFAULT now(),
    released_by   uuid REFERENCES staff.identities (id),
    released_at   timestamptz,
    release_note  text CHECK (char_length(release_note) BETWEEN 1 AND 500),
    FOREIGN KEY (org_id, deployment_id) REFERENCES deployments (org_id, id),
    CHECK ((released_at IS NULL) = (released_by IS NULL) AND (released_at IS NULL) = (release_note IS NULL))
);
CREATE UNIQUE INDEX deployment_holds_open ON deployment_holds (deployment_id) WHERE released_at IS NULL;
CREATE INDEX deployment_holds_time ON deployment_holds (held_at DESC);

ALTER TABLE deployment_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE deployment_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY deployment_holds_tenant ON deployment_holds TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
-- Staff list holds across organizations; they hold IDs, names and reasons only.
CREATE POLICY deployment_holds_staff ON deployment_holds FOR SELECT TO pp_admin_api USING (true);
-- The functions run as the table owner, which forced RLS also covers.
CREATE POLICY deployment_holds_owner ON deployment_holds TO pp_owner USING (true) WITH CHECK (true);
GRANT SELECT ON deployment_holds TO pp_customer_api, pp_admin_api;

-- +goose StatementBegin
CREATE FUNCTION staff_hold_deployment(p_org uuid, p_deployment uuid, p_staff uuid, p_staff_name text, p_reason text, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    hold uuid;
BEGIN
    PERFORM set_config('app.org_id', p_org::text, true);
    UPDATE deployments SET state = 'paused' WHERE org_id = p_org AND id = p_deployment AND state = 'active';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no active deployment with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    INSERT INTO deployment_holds (org_id, deployment_id, staff_id, staff_name, reason)
    VALUES (p_org, p_deployment, p_staff, p_staff_name, p_reason) RETURNING id INTO hold;
    INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
    VALUES (p_org, 'deployment.hold', 'success', p_request_id, 'system', 'deployment', p_deployment);
    PERFORM set_config('app.org_id', '', true);
    RETURN hold;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_release_hold(p_hold uuid, p_staff uuid, p_note text, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    org uuid;
    dep uuid;
BEGIN
    UPDATE deployment_holds SET released_by = p_staff, released_at = now(), release_note = p_note
    WHERE id = p_hold AND released_at IS NULL
    RETURNING org_id, deployment_id INTO org, dep;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no open hold with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    PERFORM set_config('app.org_id', org::text, true);
    INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
    VALUES (org, 'deployment.release', 'success', p_request_id, 'system', 'deployment', dep);
    PERFORM set_config('app.org_id', '', true);
    RETURN org;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION staff_hold_deployment(uuid, uuid, uuid, text, text, text), staff_release_hold(uuid, uuid, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION staff_hold_deployment(uuid, uuid, uuid, text, text, text), staff_release_hold(uuid, uuid, text, text) TO pp_admin_api;

-- +goose Down
DROP FUNCTION staff_release_hold(uuid, uuid, text, text);
DROP FUNCTION staff_hold_deployment(uuid, uuid, uuid, text, text, text);
DROP TABLE deployment_holds;
