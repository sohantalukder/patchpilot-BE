-- P9.11: support tickets (ADR-0023). A ticket is the customer sharing its
-- content with PatchPilot support. customer-api works under the tenant
-- policies; admin-api reads the listed columns only while the staff identity
-- in app.staff_id holds the support role, and writes only through the
-- SECURITY DEFINER functions below. A ticket opens no other tenant table.

-- +goose Up
CREATE TABLE tickets (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id          uuid NOT NULL REFERENCES organizations (id),
    number          integer NOT NULL CHECK (number >= 1),
    -- Copied: admin-api cannot read organizations or customer identities.
    org_name        text NOT NULL CHECK (char_length(org_name) BETWEEN 1 AND 100),
    subject         text NOT NULL CHECK (char_length(subject) BETWEEN 3 AND 200),
    status          text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'waiting_on_customer', 'waiting_on_support', 'resolved')),
    created_by      uuid NOT NULL REFERENCES auth.identities (id),
    created_by_name text NOT NULL CHECK (char_length(created_by_name) BETWEEN 1 AND 200),
    assigned_to     uuid REFERENCES staff.identities (id),
    assigned_name   text CHECK (char_length(assigned_name) BETWEEN 1 AND 200),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    resolved_at     timestamptz,
    UNIQUE (org_id, id),
    UNIQUE (org_id, number),
    CHECK ((assigned_to IS NULL) = (assigned_name IS NULL)),
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);
CREATE INDEX tickets_updated ON tickets (updated_at DESC);

CREATE TABLE ticket_messages (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id      uuid NOT NULL,
    ticket_id   uuid NOT NULL,
    author_type text NOT NULL CHECK (author_type IN ('customer', 'staff')),
    -- An auth identity for customers, a staff identity for staff.
    author_id   uuid NOT NULL,
    author_name text NOT NULL CHECK (char_length(author_name) BETWEEN 1 AND 200),
    body        text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 10000),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, id),
    FOREIGN KEY (org_id, ticket_id) REFERENCES tickets (org_id, id)
);
CREATE INDEX ticket_messages_ticket ON ticket_messages (ticket_id, created_at);

CREATE TABLE ticket_attachments (
    id                uuid PRIMARY KEY DEFAULT uuidv7(),
    org_id            uuid NOT NULL,
    ticket_id         uuid NOT NULL,
    message_id        uuid NOT NULL,
    file_name         text NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 200),
    size_bytes        bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
    content_type      text NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg', 'image/webp', 'application/pdf', 'text/plain', 'application/json', 'application/zip')),
    sha256            text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    state             text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'ready', 'rejected')),
    reject_reason     text CHECK (char_length(reject_reason) BETWEEN 1 AND 200),
    upload_expires_at timestamptz NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    verified_at       timestamptz,
    FOREIGN KEY (org_id, ticket_id) REFERENCES tickets (org_id, id),
    FOREIGN KEY (org_id, message_id) REFERENCES ticket_messages (org_id, id),
    CHECK ((state = 'ready') = (verified_at IS NOT NULL)),
    CHECK ((state = 'rejected') = (reject_reason IS NOT NULL))
);
CREATE INDEX ticket_attachments_ticket ON ticket_attachments (ticket_id, created_at);

-- When each member last opened a ticket, for the unread count of staff replies.
CREATE TABLE ticket_reads (
    org_id      uuid NOT NULL,
    ticket_id   uuid NOT NULL,
    identity_id uuid NOT NULL REFERENCES auth.identities (id),
    read_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ticket_id, identity_id),
    FOREIGN KEY (org_id, ticket_id) REFERENCES tickets (org_id, id)
);

-- True when the transaction's staff identity (app.staff_id) holds the support role.
CREATE FUNCTION staff_is_support() RETURNS boolean
    LANGUAGE sql STABLE SET search_path = public AS $$
    SELECT EXISTS (
        SELECT 1 FROM staff.role_assignments
        WHERE identity_id = NULLIF(current_setting('app.staff_id', true), '')::uuid AND role = 'support')
$$;
REVOKE ALL ON FUNCTION staff_is_support() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION staff_is_support() TO pp_admin_api;

ALTER TABLE tickets ENABLE ROW LEVEL SECURITY;
ALTER TABLE tickets FORCE ROW LEVEL SECURITY;
ALTER TABLE ticket_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_messages FORCE ROW LEVEL SECURITY;
ALTER TABLE ticket_attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_attachments FORCE ROW LEVEL SECURITY;
ALTER TABLE ticket_reads ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_reads FORCE ROW LEVEL SECURITY;

-- customer-api: the caller's organization only; it writes customer messages only.
CREATE POLICY tickets_tenant ON tickets TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY ticket_messages_tenant ON ticket_messages TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid AND author_type = 'customer');
CREATE POLICY ticket_attachments_tenant ON ticket_attachments TO pp_customer_api, pp_worker
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY ticket_reads_tenant ON ticket_reads TO pp_customer_api
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid
           AND identity_id = NULLIF(current_setting('app.identity_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid
           AND identity_id = NULLIF(current_setting('app.identity_id', true), '')::uuid);
GRANT SELECT, INSERT (org_id, number, org_name, subject, status, created_by, created_by_name), UPDATE (status, updated_at, resolved_at) ON tickets TO pp_customer_api;
GRANT SELECT, INSERT (org_id, ticket_id, author_type, author_id, author_name, body) ON ticket_messages TO pp_customer_api;
GRANT SELECT, INSERT (org_id, ticket_id, message_id, file_name, size_bytes, content_type, sha256, upload_expires_at) ON ticket_attachments TO pp_customer_api;
GRANT SELECT, INSERT, UPDATE (read_at) ON ticket_reads TO pp_customer_api;

-- worker: decides attachments, nothing else.
GRANT SELECT, UPDATE (state, reject_reason, verified_at) ON ticket_attachments TO pp_worker;

-- admin-api: support staff read the listed columns (never the customer's
-- identity ID or the file hash); everything else goes through the functions.
CREATE POLICY tickets_support ON tickets FOR SELECT TO pp_admin_api USING (staff_is_support());
CREATE POLICY ticket_messages_support ON ticket_messages FOR SELECT TO pp_admin_api USING (staff_is_support());
CREATE POLICY ticket_attachments_support ON ticket_attachments FOR SELECT TO pp_admin_api USING (staff_is_support());
GRANT SELECT (id, org_id, number, org_name, subject, status, created_by_name, assigned_to, assigned_name, created_at, updated_at, resolved_at) ON tickets TO pp_admin_api;
GRANT SELECT (id, org_id, ticket_id, author_type, author_name, body, created_at) ON ticket_messages TO pp_admin_api;
GRANT SELECT (id, org_id, ticket_id, message_id, file_name, size_bytes, content_type, state, reject_reason, created_at) ON ticket_attachments TO pp_admin_api;

-- The functions run as the table owner, which forced RLS also covers.
CREATE POLICY tickets_owner ON tickets TO pp_owner USING (true) WITH CHECK (true);
CREATE POLICY ticket_messages_owner ON ticket_messages TO pp_owner USING (true) WITH CHECK (true);
CREATE POLICY ticket_attachments_owner ON ticket_attachments TO pp_owner USING (true) WITH CHECK (true);

-- A support grant can be asked for from a ticket of the same organization.
ALTER TABLE support_grants ADD COLUMN ticket_id uuid;
ALTER TABLE support_grants ADD CONSTRAINT support_grants_ticket FOREIGN KEY (org_id, ticket_id) REFERENCES tickets (org_id, id);
GRANT INSERT (ticket_id) ON support_grants TO pp_admin_api;

-- +goose StatementBegin
CREATE FUNCTION staff_require_support(p_staff uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    name text;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM staff.role_assignments WHERE identity_id = p_staff AND role = 'support') THEN
        RAISE EXCEPTION 'the support role is required' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT left(coalesce(nullif(display_name, ''), nullif(email, ''), 'PatchPilot support'), 200) INTO name FROM staff.identities WHERE id = p_staff;
    RETURN name;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_ticket_event(p_org uuid, p_action text, p_target_type text, p_target uuid, p_request_id text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    PERFORM set_config('app.org_id', p_org::text, true);
    INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
    VALUES (p_org, p_action, 'success', p_request_id, 'system', p_target_type, p_target);
    PERFORM set_config('app.org_id', '', true);
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_ticket_reply(p_ticket uuid, p_staff uuid, p_body text, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    name text := staff_require_support(p_staff);
    org uuid;
    msg uuid;
BEGIN
    UPDATE tickets SET status = 'waiting_on_customer', updated_at = now(), resolved_at = NULL
    WHERE id = p_ticket RETURNING org_id INTO org;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no ticket with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    INSERT INTO ticket_messages (org_id, ticket_id, author_type, author_id, author_name, body)
    VALUES (org, p_ticket, 'staff', p_staff, name, p_body) RETURNING id INTO msg;
    PERFORM staff_ticket_event(org, 'ticket.staff_reply', 'ticket', p_ticket, p_request_id);
    RETURN msg;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_ticket_set_status(p_ticket uuid, p_staff uuid, p_status text, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    org uuid;
BEGIN
    PERFORM staff_require_support(p_staff);
    UPDATE tickets SET status = p_status, updated_at = now(), resolved_at = CASE WHEN p_status = 'resolved' THEN now() END
    WHERE id = p_ticket RETURNING org_id INTO org;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no ticket with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    PERFORM staff_ticket_event(org, 'ticket.status', 'ticket', p_ticket, p_request_id);
    RETURN org;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Assignment is internal to support: no organization audit event.
CREATE FUNCTION staff_ticket_assign(p_ticket uuid, p_staff uuid, p_assignee uuid)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    assignee_name text;
    org uuid;
BEGIN
    PERFORM staff_require_support(p_staff);
    IF p_assignee IS NOT NULL THEN
        IF NOT EXISTS (SELECT 1 FROM staff.role_assignments WHERE identity_id = p_assignee AND role = 'support') THEN
            RAISE EXCEPTION 'the assignee must have the support role' USING ERRCODE = 'invalid_parameter_value';
        END IF;
        assignee_name := staff_require_support(p_assignee);
    END IF;
    UPDATE tickets SET assigned_to = p_assignee, assigned_name = assignee_name, updated_at = now()
    WHERE id = p_ticket RETURNING org_id INTO org;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no ticket with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    RETURN org;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Checks a ready attachment of the ticket before a download link and
-- records the download in the organization; returns the organization.
CREATE FUNCTION staff_ticket_attachment(p_ticket uuid, p_attachment uuid, p_staff uuid, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    org uuid;
BEGIN
    PERFORM staff_require_support(p_staff);
    SELECT a.org_id INTO org FROM ticket_attachments a WHERE a.id = p_attachment AND a.ticket_id = p_ticket AND a.state = 'ready';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no ready attachment with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    PERFORM staff_ticket_event(org, 'ticket.attachment_download', 'ticket_attachment', p_attachment, p_request_id);
    RETURN org;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION staff_require_support(uuid), staff_ticket_event(uuid, text, text, uuid, text),
    staff_ticket_reply(uuid, uuid, text, text), staff_ticket_set_status(uuid, uuid, text, text),
    staff_ticket_assign(uuid, uuid, uuid), staff_ticket_attachment(uuid, uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION staff_ticket_reply(uuid, uuid, text, text), staff_ticket_set_status(uuid, uuid, text, text),
    staff_ticket_assign(uuid, uuid, uuid), staff_ticket_attachment(uuid, uuid, uuid, text) TO pp_admin_api;

-- +goose Down
DROP FUNCTION staff_ticket_attachment(uuid, uuid, uuid, text);
DROP FUNCTION staff_ticket_assign(uuid, uuid, uuid);
DROP FUNCTION staff_ticket_set_status(uuid, uuid, text, text);
DROP FUNCTION staff_ticket_reply(uuid, uuid, text, text);
DROP FUNCTION staff_ticket_event(uuid, text, text, uuid, text);
DROP FUNCTION staff_require_support(uuid);
REVOKE INSERT (ticket_id) ON support_grants FROM pp_admin_api;
ALTER TABLE support_grants DROP COLUMN ticket_id;
DROP TABLE ticket_reads;
DROP TABLE ticket_attachments;
DROP TABLE ticket_messages;
DROP TABLE tickets;
DROP FUNCTION staff_is_support();
