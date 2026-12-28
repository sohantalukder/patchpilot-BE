-- Contact requests from people without an account (ADR-0033). Not tenant
-- data: no organization. customer-api inserts pending rows and confirms them
-- through contact_confirm(); admin-api reads confirmed rows while the staff
-- identity in app.staff_id holds the support role and writes only through the
-- audited SECURITY DEFINER functions below; the worker sends the emails and
-- runs retention.

-- +goose Up
CREATE TABLE contact_requests (
    id                 uuid PRIMARY KEY DEFAULT uuidv7(),
    email              text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254),
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    topic              text NOT NULL CHECK (topic IN ('sales', 'support', 'security', 'other')),
    message            text NOT NULL CHECK (char_length(message) BETWEEN 1 AND 5000),
    state              text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'open', 'answered', 'closed')),
    confirm_token_hash bytea UNIQUE CHECK (octet_length(confirm_token_hash) = 32),
    confirm_expires_at timestamptz,
    -- HMAC-SHA256 of the client address under CONTACT_IP_HASH_KEY; cleared after 30 days.
    ip_hash            bytea CHECK (octet_length(ip_hash) = 32),
    created_at         timestamptz NOT NULL DEFAULT now(),
    confirmed_at       timestamptz,
    closed_at          timestamptz,
    last_reply_at      timestamptz,
    read_at            timestamptz,
    CHECK ((state = 'pending') = (confirmed_at IS NULL)),
    CHECK ((state = 'closed') = (closed_at IS NOT NULL)),
    CHECK (state = 'pending' OR confirm_token_hash IS NULL)
);
CREATE INDEX contact_requests_created ON contact_requests (created_at DESC, id DESC);
CREATE INDEX contact_requests_closed ON contact_requests (closed_at) WHERE closed_at IS NOT NULL;

CREATE TABLE contact_replies (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    request_id uuid NOT NULL REFERENCES contact_requests (id) ON DELETE CASCADE,
    staff_id   uuid NOT NULL REFERENCES staff.identities (id),
    body       text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 10000),
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz
);
CREATE INDEX contact_replies_request ON contact_replies (request_id, created_at);

ALTER TABLE contact_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE contact_requests FORCE ROW LEVEL SECURITY;
ALTER TABLE contact_replies ENABLE ROW LEVEL SECURITY;
ALTER TABLE contact_replies FORCE ROW LEVEL SECURITY;

-- Migration role and tests.
CREATE POLICY contact_requests_owner ON contact_requests TO pp_owner USING (true) WITH CHECK (true);
CREATE POLICY contact_replies_owner ON contact_replies TO pp_owner USING (true) WITH CHECK (true);

-- customer-api: insert pending rows; no read back.
CREATE POLICY contact_requests_submit ON contact_requests FOR INSERT TO pp_customer_api
    WITH CHECK (state = 'pending' AND confirm_token_hash IS NULL AND confirmed_at IS NULL AND closed_at IS NULL
                AND last_reply_at IS NULL AND read_at IS NULL);
GRANT INSERT (id, email, name, topic, message, ip_hash) ON contact_requests TO pp_customer_api;

-- admin-api: confirmed requests, for support staff only; writes go through functions.
CREATE POLICY contact_requests_support ON contact_requests FOR SELECT TO pp_admin_api USING (state <> 'pending' AND staff_is_support());
CREATE POLICY contact_replies_support ON contact_replies FOR SELECT TO pp_admin_api USING (staff_is_support());
GRANT SELECT (id, email, name, topic, message, state, created_at, confirmed_at, closed_at, last_reply_at, read_at) ON contact_requests TO pp_admin_api;
GRANT SELECT (id, request_id, staff_id, body, created_at, sent_at) ON contact_replies TO pp_admin_api;

-- worker: confirmation and reply emails, and retention.
CREATE POLICY contact_requests_worker ON contact_requests TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY contact_replies_worker ON contact_replies TO pp_worker USING (true) WITH CHECK (true);
GRANT SELECT (id, email, name, state, created_at, closed_at, ip_hash), UPDATE (confirm_token_hash, confirm_expires_at, ip_hash), DELETE ON contact_requests TO pp_worker;
GRANT SELECT (id, request_id, body, sent_at), UPDATE (sent_at) ON contact_replies TO pp_worker;

-- Confirms a pending request once, before its link expires. True when it did.
-- +goose StatementBegin
CREATE FUNCTION contact_confirm(p_token_hash bytea) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    UPDATE contact_requests SET state = 'open', confirmed_at = now(), confirm_token_hash = NULL, confirm_expires_at = NULL
    WHERE confirm_token_hash = p_token_hash AND state = 'pending' AND confirm_expires_at > now();
    RETURN FOUND;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION contact_confirm(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION contact_confirm(bytea) TO pp_customer_api;

-- +goose StatementBegin
CREATE FUNCTION staff_contact_audit(p_staff uuid, p_action text, p_request uuid, p_request_id text)
    RETURNS void LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp AS $$
    INSERT INTO staff.audit_events (actor_id, action, outcome, target_type, target_id, request_id)
    VALUES (p_staff, p_action, 'success', 'contact_request', p_request, p_request_id);
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION staff_contact_audit(uuid, text, uuid, text) FROM PUBLIC;

-- Marks a confirmed request read (first view only) and audits the view.
-- +goose StatementBegin
CREATE FUNCTION staff_contact_read(p_request uuid, p_staff uuid, p_request_id text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    PERFORM staff_require_support(p_staff);
    UPDATE contact_requests SET read_at = coalesce(read_at, now()) WHERE id = p_request AND state <> 'pending';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no contact request with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    PERFORM staff_contact_audit(p_staff, 'contact.view', p_request, p_request_id);
END;
$$;
-- +goose StatementEnd

-- Stores a reply, queues its email (River job contact_reply_email) and marks the request answered.
-- +goose StatementBegin
CREATE FUNCTION staff_contact_reply(p_request uuid, p_staff uuid, p_body text, p_request_id text)
    RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    st text;
    reply uuid;
BEGIN
    PERFORM staff_require_support(p_staff);
    SELECT state INTO st FROM contact_requests WHERE id = p_request FOR UPDATE;
    IF NOT FOUND OR st = 'pending' THEN
        RAISE EXCEPTION 'no contact request with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    IF st = 'closed' THEN
        RAISE EXCEPTION 'the contact request is closed' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    INSERT INTO contact_replies (request_id, staff_id, body) VALUES (p_request, p_staff, p_body) RETURNING id INTO reply;
    UPDATE contact_requests SET state = 'answered', last_reply_at = now(), read_at = coalesce(read_at, now()) WHERE id = p_request;
    INSERT INTO river.river_job (kind, args, max_attempts) VALUES ('contact_reply_email', jsonb_build_object('reply_id', reply), 5);
    PERFORM staff_contact_audit(p_staff, 'contact.reply', p_request, p_request_id);
    RETURN reply;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_contact_close(p_request uuid, p_staff uuid, p_request_id text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    st text;
BEGIN
    PERFORM staff_require_support(p_staff);
    SELECT state INTO st FROM contact_requests WHERE id = p_request FOR UPDATE;
    IF NOT FOUND OR st = 'pending' THEN
        RAISE EXCEPTION 'no contact request with this ID' USING ERRCODE = 'no_data_found';
    END IF;
    IF st <> 'closed' THEN
        UPDATE contact_requests SET state = 'closed', closed_at = now() WHERE id = p_request;
    END IF;
    PERFORM staff_contact_audit(p_staff, 'contact.close', p_request, p_request_id);
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION staff_contact_read(uuid, uuid, text), staff_contact_reply(uuid, uuid, text, text), staff_contact_close(uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION staff_contact_read(uuid, uuid, text), staff_contact_reply(uuid, uuid, text, text), staff_contact_close(uuid, uuid, text) TO pp_admin_api;

-- +goose Down
DROP FUNCTION staff_contact_close(uuid, uuid, text);
DROP FUNCTION staff_contact_reply(uuid, uuid, text, text);
DROP FUNCTION staff_contact_read(uuid, uuid, text);
DROP FUNCTION staff_contact_audit(uuid, text, uuid, text);
DROP FUNCTION contact_confirm(bytea);
DROP TABLE contact_replies;
DROP TABLE contact_requests;
