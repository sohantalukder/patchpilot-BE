-- Update numbers and per-channel approval (founder, 2026-12-25).
-- Updates get a number per app and platform so people never need IDs.
-- Owners may turn a channel's two-person approval off (audited, fresh sign-in).

-- +goose Up
ALTER TABLE updates ADD COLUMN number integer CHECK (number >= 1);

-- Backfill in creation order. The owner is subject to forced RLS and the
-- signed-update guard; lift both for this statement only.
ALTER TABLE updates NO FORCE ROW LEVEL SECURITY;
ALTER TABLE updates DISABLE TRIGGER updates_guard;
UPDATE updates u SET number = n.rn
FROM (SELECT id, row_number() OVER (PARTITION BY org_id, app_id, platform ORDER BY created_at, id) AS rn FROM updates) n
WHERE n.id = u.id;
ALTER TABLE updates ENABLE TRIGGER updates_guard;
ALTER TABLE updates FORCE ROW LEVEL SECURITY;

ALTER TABLE updates ALTER COLUMN number SET NOT NULL;
ALTER TABLE updates ADD CONSTRAINT updates_number_unique UNIQUE (org_id, app_id, platform, number);

-- Production no longer has to be protected (ADR-0012 said it must); owners decide per channel.
ALTER TABLE channels DROP CONSTRAINT channels_check;
GRANT UPDATE (protected) ON channels TO pp_customer_api;

-- +goose Down
-- Restores two-person approval on every production channel before the rule comes back.
ALTER TABLE channels NO FORCE ROW LEVEL SECURITY;
UPDATE channels SET protected = true WHERE name = 'production' AND NOT protected;
ALTER TABLE channels FORCE ROW LEVEL SECURITY;
ALTER TABLE channels ADD CONSTRAINT channels_check CHECK (name <> 'production' OR protected);
REVOKE UPDATE (protected) ON channels FROM pp_customer_api;
ALTER TABLE updates DROP CONSTRAINT updates_number_unique;
ALTER TABLE updates DROP COLUMN number;
