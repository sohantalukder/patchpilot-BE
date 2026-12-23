# ADR-0004: PostgreSQL tenancy, row-level security and database roles

Status: Accepted 2026-12-23 (P0 gate approved by founder)
Date: 2026-12-23

## Context

Cross-tenant access (BOLA) is the most likely serious bug in a multi-tenant API. Application checks are the primary control; the database should still refuse a cross-tenant read if an application check is missed.

## Decision

1. PostgreSQL 18.x. PostgreSQL 19 shipped on 2026-11-19, but managed providers usually lag a major release by months. 18 has native `uuidv7()` and is supported until November 2030. Revisit 19 before P12.
2. Every tenant-owned table has `org_id uuid NOT NULL`, a primary key of `id uuid DEFAULT uuidv7()`, a `UNIQUE (org_id, id)` constraint, and composite foreign keys such as `FOREIGN KEY (org_id, release_id) REFERENCES releases (org_id, id)`. A child row can then never point at another tenant's parent. IDs are opaque and never treated as authorization.
3. Roles:

   | Role | Purpose | Attributes |
   |---|---|---|
   | `pp_owner` | Owns schema; used only by `cmd/migrate` | NOLOGIN outside migration runs |
   | `pp_customer_api` | customer-api runtime | LOGIN NOSUPERUSER NOBYPASSRLS, not owner, DML on customer tables only |
   | `pp_admin_api` | admin-api runtime | same attributes; grants on `staff` schema plus narrow read views of customer data |
   | `pp_delivery_api` | delivery-api runtime | SELECT on published-deployment and signed-metadata tables, INSERT on event tables; nothing else |
   | `pp_worker` | worker runtime | DML on tables its jobs need |

4. RLS is enabled and forced (`ENABLE` plus `FORCE ROW LEVEL SECURITY`) on every tenant table. Policies compare `org_id` with `current_setting('app.org_id', true)::uuid`. The service layer verifies membership first, then sets the value with `SELECT set_config('app.org_id', $1, true)` inside the transaction, so it resets at commit or rollback and cannot leak through the pool. An unset value matches no rows.
5. Workers set tenant context per job from the job's stored `org_id`, after checking that the target row belongs to that org.
6. Staff and global tables live in a `staff` schema with no grants to customer, delivery or worker roles.
7. Money is integer minor units plus ISO currency; counters and bytes are `bigint`; times are `timestamptz` in UTC.
8. Migrations are Goose SQL files with up and down sections, applied in CI to a scratch database (up, down, up) from P1. Destructive changes use expand-contract; down migrations never drop customer data in production.

## Consequences

- Every repository function runs inside a transaction that sets tenant context. sqlc queries still include `org_id = $n`; RLS is defense in depth, not the only check.
- P1 must test RLS as the real runtime role, not as a superuser (superusers and table owners bypass RLS unless forced).

## Alternatives considered

- Schema or database per tenant: stronger isolation, much higher migration and ops cost at small scale. Rejected for now.
