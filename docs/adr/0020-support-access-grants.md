# ADR-0020: Support access grants (P9.1)

Status: Proposed 2026-12-25, for the P9 gate review. Built in P9.1 (migration 00014). Implements ADR-0003 §7 and threat T04.
Date: 2026-12-25

## Context

ADR-0003 rules out impersonation: staff never act as a customer. Support still needs to look at an organization's setup when a customer asks for help. Today admin-api's database role (`pp_admin_api`) has no access to any tenant table, so staff can see nothing of a customer, which is safe but unhelpful. ADR-0003 §7 asks for a support grant with customer consent, purpose, scope, expiry, approval, audit and immediate revoke.

## Decision

1. **A grant is a request from one staff member, consented to by the customer.** `support_grants` holds one row per request: organization, the requesting staff identity, a purpose (10 to 500 characters, shown to the customer), the scope, and its state: `requested`, `active`, `declined` or `revoked`; an active grant past its expiry reads as `expired`, computed, never stored. The staff member's display name is copied onto the row because customer-api cannot read the staff schema. Only staff with the `support` role request; a staff member has at most one open (`requested` or `active`) grant per organization.
2. **Only owners consent.** An owner approves with a duration of 1 to 72 hours, or declines. Approval needs a sign-in within the last 10 minutes, like other owner-level security changes. Owners and admins see every grant for the organization; any owner or admin can revoke an active grant at once. Expiry is a timestamp; nothing has to run for a grant to end.
3. **Scope is read-only, and fixed for now: `read`.** While active, the grant lets that one staff member read the organization's name, its apps, channels, deployments with their state, updates by number, and the last 100 audit events. Never member emails, API token values or hashes, signing material, invoices, or telemetry beyond the daily counts the app pages already show. There is no write scope; staff containment (P9.2) is a separate, audited staff power that never depends on a grant.
4. **The database enforces it, not only admin-api.** `pp_admin_api` gets column-level `SELECT` on the listed tables (never every column, so `SELECT *` is still refused), behind a permissive and a restrictive row-level policy per table that admit a row only when `support_grant_allows(org_id)` is true: an `active` grant for that organization, not expired, held by the staff identity admin-api sets in `app.staff_id` for the transaction. A bug in admin-api that forgets the check, or reads the wrong organization, gets no rows. `app.staff_id` comes from the verified staff session, never from the request.
5. **Every step is audited on both sides.** Request, approve, decline, revoke and each support view are written to `staff.audit_events` (actor: the staff member) and to the organization's `audit_events` (actor: the owner, or `system` with the staff member named for views), so the customer sees who looked and when.
6. **Contracts.** Staff: `admin.v1.Support` (`RequestAccess`, `ListMyGrants`, `GetSupportView`). Customer: `customer.v1.Support` (`ListGrants`, `ApproveGrant`, `DeclineGrant`, `RevokeGrant`). The customer console shows pending requests to owners, active grants with time left and a Revoke button to owners and admins.

## Consequences

- Staff can help without impersonation, and customers can see and end access at any time.
- Expiry by timestamp means a revoked or expired grant stops working on the next query, with no job to run.
- Adding a scope later (for example deployment history exports) needs a new ADR and new column grants.
- Owners who are away cannot consent; support then works from what the customer shares.

## Tests (P9 gate)

Integration: request without the support role is refused and audited; a second open request is refused; a developer, admin or billing member cannot approve; approval needs a fresh sign-in; approve with 0 or 73 hours is refused; before approval and after revoke or expiry `GetSupportView` returns nothing and the database returns no rows even when admin-api sets `app.org_id` or another organization ID; another staff member gets nothing from someone else's grant; the view never contains emails, token data or signing material; every step leaves both audit rows. Playwright (P9.9): a customer revokes and the staff page loses access.

## Amendment 2026-12-29: grants do not cover app monitoring (ADR-0036)

A support grant never opens app monitoring data: logs, errors, attachments or symbol files from a customer's app. Staff see ingest volume as counts only.
