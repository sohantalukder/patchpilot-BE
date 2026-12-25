-- P8: plans, subscriptions, the usage ledger and Paddle webhook records (ADR-0019).
-- Plans are immutable once published. The ledger's primary key is the metered
-- unit: one healthy activation per (org, app, installation, update), ever.

-- +goose Up
CREATE TABLE plans (
    id                  uuid PRIMARY KEY DEFAULT uuidv7(),
    code                text NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,31}$'),
    version             integer NOT NULL CHECK (version >= 1),
    name                text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    price_cents         integer NOT NULL CHECK (price_cents BETWEEN 0 AND 10000000),
    max_apps            integer NOT NULL CHECK (max_apps BETWEEN 1 AND 100000),
    monthly_activations integer NOT NULL CHECK (monthly_activations BETWEEN 0 AND 1000000000),
    seats               integer NOT NULL CHECK (seats BETWEEN 1 AND 100000),
    retention_days      integer NOT NULL CHECK (retention_days BETWEEN 1 AND 3650),
    provider_price_id   text UNIQUE CHECK (provider_price_id ~ '^pri_[a-z0-9]{26}$'),
    status              text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    proposed_by         uuid REFERENCES staff.identities (id),
    approved_by         uuid REFERENCES staff.identities (id),
    created_at          timestamptz NOT NULL DEFAULT now(),
    published_at        timestamptz,
    UNIQUE (code, version),
    CHECK ((status = 'published') = (published_at IS NOT NULL)),
    CHECK (approved_by IS NULL OR approved_by IS DISTINCT FROM proposed_by),
    CHECK (price_cents > 0 OR provider_price_id IS NULL)
);

-- +goose StatementBegin
CREATE FUNCTION plans_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.id, NEW.code, NEW.version, NEW.name, NEW.price_cents, NEW.max_apps, NEW.monthly_activations, NEW.seats,
        NEW.retention_days, NEW.proposed_by, NEW.created_at)
       IS DISTINCT FROM
       (OLD.id, OLD.code, OLD.version, OLD.name, OLD.price_cents, OLD.max_apps, OLD.monthly_activations, OLD.seats,
        OLD.retention_days, OLD.proposed_by, OLD.created_at) THEN
        RAISE EXCEPTION 'plan terms are immutable; propose a new version' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.provider_price_id IS NOT NULL AND NEW.provider_price_id IS DISTINCT FROM OLD.provider_price_id THEN
        RAISE EXCEPTION 'a plan''s price ID is set once' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.status = 'published' AND (NEW.status, NEW.approved_by, NEW.published_at) IS DISTINCT FROM (OLD.status, OLD.approved_by, OLD.published_at) THEN
        RAISE EXCEPTION 'a published plan stays published' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER plans_guard BEFORE UPDATE ON plans FOR EACH ROW EXECUTE FUNCTION plans_guard();

-- Version 1: the plan's §10 tiers, pricing hypotheses (founder, 2026-12-25), with Free at 3 seats (founder, same day).
INSERT INTO plans (code, version, name, price_cents, max_apps, monthly_activations, seats, retention_days, status, published_at) VALUES
    ('free',     1, 'Free',     0,    2,  500,    3,  7,   'published', now()),
    ('starter',  1, 'Starter',  900,  5,  25000,  3,  30,  'published', now()),
    ('pro',      1, 'Pro',      2900, 20, 100000, 10, 90,  'published', now()),
    ('business', 1, 'Business', 9900, 50, 500000, 25, 365, 'published', now());

-- One subscription per organization, as Paddle last reported it.
CREATE TABLE subscriptions (
    org_id                   uuid PRIMARY KEY REFERENCES organizations (id),
    plan_id                  uuid NOT NULL REFERENCES plans (id),
    status                   text NOT NULL CHECK (status IN ('active', 'trialing', 'past_due', 'paused', 'canceled')),
    provider_subscription_id text NOT NULL UNIQUE CHECK (provider_subscription_id ~ '^sub_[a-z0-9]{26}$'),
    provider_customer_id     text NOT NULL CHECK (provider_customer_id ~ '^ctm_[a-z0-9]{26}$'),
    period_start             timestamptz,
    period_end               timestamptz,
    past_due_since           timestamptz,
    cancel_at                timestamptz,
    provider_updated_at      timestamptz NOT NULL,
    updated_at               timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'past_due') = (past_due_since IS NOT NULL))
);

CREATE TABLE usage_ledger (
    org_id          uuid NOT NULL,
    app_id          uuid NOT NULL,
    installation_id text NOT NULL CHECK (installation_id ~ '^[A-Za-z0-9_-]{8,128}$'),
    update_id       uuid NOT NULL,
    month           date NOT NULL CHECK (extract(day FROM month) = 1),
    recorded_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, app_id, installation_id, update_id),
    FOREIGN KEY (org_id, app_id, update_id) REFERENCES updates (org_id, app_id, id)
);
CREATE INDEX usage_ledger_month ON usage_ledger (org_id, month, recorded_at);

-- Verified webhook deliveries, once per Paddle event ID.
CREATE TABLE billing_events (
    event_id     text PRIMARY KEY CHECK (event_id ~ '^(evt|ntfsimevt)_[a-z0-9]{26}$'),
    event_type   text NOT NULL CHECK (event_type ~ '^[a-z_]{1,32}\.[a-z_]{1,32}$'),
    occurred_at  timestamptz NOT NULL,
    payload      jsonb NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now(),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processed', 'ignored', 'failed')),
    error        text CHECK (char_length(error) <= 200),
    attempts     integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    processed_at timestamptz
);
CREATE INDEX billing_events_pending ON billing_events (received_at) WHERE status = 'pending';

-- Paddle transactions: what the billing page lists as invoices.
CREATE TABLE billing_transactions (
    provider_transaction_id  text PRIMARY KEY CHECK (provider_transaction_id ~ '^txn_[a-z0-9]{26}$'),
    org_id                   uuid NOT NULL REFERENCES organizations (id),
    provider_subscription_id text CHECK (provider_subscription_id ~ '^sub_[a-z0-9]{26}$'),
    status                   text NOT NULL CHECK (status IN ('draft', 'ready', 'billed', 'paid', 'completed', 'canceled', 'past_due')),
    currency                 text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    total_minor              bigint NOT NULL,
    invoice_number           text CHECK (char_length(invoice_number) <= 64),
    billed_at                timestamptz,
    provider_updated_at      timestamptz NOT NULL
);
CREATE INDEX billing_transactions_org ON billing_transactions (org_id, billed_at DESC);

-- Refunds, credits and chargebacks, for staff finance.
CREATE TABLE billing_adjustments (
    provider_adjustment_id  text PRIMARY KEY CHECK (provider_adjustment_id ~ '^adj_[a-z0-9]{26}$'),
    org_id                  uuid NOT NULL REFERENCES organizations (id),
    provider_transaction_id text NOT NULL CHECK (provider_transaction_id ~ '^txn_[a-z0-9]{26}$'),
    action                  text NOT NULL CHECK (action ~ '^[a-z_]{1,32}$'),
    status                  text NOT NULL CHECK (status ~ '^[a-z_]{1,32}$'),
    currency                text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    total_minor             bigint NOT NULL,
    provider_updated_at     timestamptz NOT NULL
);
CREATE INDEX billing_adjustments_time ON billing_adjustments (provider_updated_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['subscriptions', 'usage_ledger', 'billing_transactions', 'billing_adjustments'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)'
                       ' WITH CHECK (org_id = NULLIF(current_setting(''app.org_id'', true), '''')::uuid)', t || '_tenant', t);
    END LOOP;
END;
$$;
-- +goose StatementEnd
ALTER TABLE plans ENABLE ROW LEVEL SECURITY;
ALTER TABLE plans FORCE ROW LEVEL SECURITY;
ALTER TABLE billing_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_events FORCE ROW LEVEL SECURITY;

CREATE POLICY plans_read ON plans FOR SELECT TO pp_customer_api, pp_admin_api, pp_worker USING (true);
CREATE POLICY plans_propose ON plans FOR INSERT TO pp_admin_api WITH CHECK (status = 'draft' AND approved_by IS NULL);
CREATE POLICY plans_staff_update ON plans FOR UPDATE TO pp_admin_api USING (true) WITH CHECK (true);

CREATE POLICY billing_events_ingest ON billing_events FOR INSERT TO pp_customer_api
    WITH CHECK (status = 'pending' AND attempts = 0 AND error IS NULL AND processed_at IS NULL);
CREATE POLICY billing_events_worker ON billing_events TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY billing_events_staff_read ON billing_events FOR SELECT TO pp_admin_api USING (true);
CREATE POLICY billing_events_staff_retry ON billing_events FOR UPDATE TO pp_admin_api USING (status = 'failed') WITH CHECK (status = 'pending');

CREATE POLICY subscriptions_worker ON subscriptions TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY subscriptions_staff ON subscriptions FOR SELECT TO pp_admin_api USING (true);
CREATE POLICY billing_transactions_worker ON billing_transactions TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY billing_adjustments_worker ON billing_adjustments TO pp_worker USING (true) WITH CHECK (true);
CREATE POLICY billing_adjustments_staff ON billing_adjustments FOR SELECT TO pp_admin_api USING (true);

GRANT SELECT ON plans TO pp_customer_api, pp_worker;
GRANT INSERT (event_id, event_type, occurred_at, payload) ON billing_events TO pp_customer_api;
GRANT SELECT ON subscriptions, usage_ledger, billing_transactions TO pp_customer_api;

GRANT SELECT, INSERT, UPDATE ON subscriptions, billing_transactions, billing_adjustments TO pp_worker;
GRANT SELECT, UPDATE (status, error, attempts, processed_at) ON billing_events TO pp_worker;
GRANT INSERT ON usage_ledger TO pp_worker;
GRANT SELECT (action) ON deployment_steps TO pp_worker;

GRANT SELECT, INSERT (code, version, name, price_cents, max_apps, monthly_activations, seats, retention_days, provider_price_id, proposed_by) ON plans TO pp_admin_api;
GRANT UPDATE (status, approved_by, published_at, provider_price_id) ON plans TO pp_admin_api;
GRANT SELECT (event_id, event_type, occurred_at, received_at, status, error, attempts, processed_at), UPDATE (status) ON billing_events TO pp_admin_api;
GRANT SELECT ON subscriptions, billing_adjustments TO pp_admin_api;

-- +goose Down
REVOKE SELECT (action) ON deployment_steps FROM pp_worker;
DROP TABLE billing_adjustments;
DROP TABLE billing_transactions;
DROP TABLE billing_events;
DROP TABLE usage_ledger;
DROP TABLE subscriptions;
DROP TABLE plans;
DROP FUNCTION plans_guard();
