# P2.3 design and security note: organizations, roles and staff roles

Scope:
- **Customer side:** organizations, memberships with roles, invitations, the organization audit log, and one central authorization gate.
- **Staff side:** staff roles and the offline bootstrap of the first staff admin.

API tokens, sign-in audit events, rate limits and step-up are P2.4. This note applies ADR-0003, ADR-0004 and ADR-0010.

## Authorization model

- **Customer roles** (`internal/domain/authz`): owner, admin, developer, release_manager, approver, qa, viewer, billing.
  - Permissions are an explicit table, and anything not listed is denied.
  - Today every role can read its organization and members. Only owner and admin can rename the organization, manage members and invitations, manage API tokens and read the audit log.
  - Release permissions arrive with releases in P3 and later.
- **Assigning roles:** only owners can give or take the owner role, and admins can assign every other role. An organization always keeps one owner.
- **The gate:** every organization operation goes through `tenancy.Service.withMember`. In one transaction it:
  1. sets `app.identity_id` from the authenticated session;
  2. loads the caller's membership in the requested organization. If there is none, the answer is `NOT_FOUND`, identical to a nonexistent ID;
  3. sets `app.org_id`;
  4. checks the permission. A refusal answers `PERMISSION_DENIED` and writes a `denied` audit event in its own transaction, because the refused one rolls back.
- **Nested IDs:** member and invitation IDs are always looked up with `org_id = <the checked org>`. An ID from another tenant, passed under your own organization, is not found.

## RLS and the two new settings

The customer role can see more rows only through transaction-local settings, and the server sets them from verified values:

| Setting | Set from | Makes visible |
|---|---|---|
| `app.org_id` | the organization, after membership is verified | that organization's rows (existing policies) |
| `app.identity_id` | the session's identity | that identity's own memberships, and the organizations they belong to (read only) |
| `app.invite_hash` | SHA-256 of a presented invitation token | that one invitation (read only) |

With only an identity context, a transaction sees no other tenant's memberships, no invitations and no audit events, as integration tests show. The schema owner is subject to the same forced RLS.

## Invitations

- **Token:** 256 random bits, returned once. Only its SHA-256 is stored.
- **Lifetime:** valid for 7 days and single use. Revocable by owners and admins. An invitation can't grant the owner role, and the inviter must be allowed to assign the role.
- **Acceptance** requires the signed-in identity's verified email to equal the invited address, so a forwarded or leaked link doesn't let someone else join. An identity that is already a member is refused.

## Final owner and concurrency

Membership changes lock the organization row (`SELECT ... FOR UPDATE`), so two owners demoting each other at once can't both succeed. A test runs that race five times and always finds exactly one owner left.

## Staff roles

- **Roles:** support, billing, operations, security, staff_admin.
- **Who changes roles:** only a staff_admin can grant or revoke, and never for themselves. Self-changes are blocked in code and by a table check. Since only a staff_admin can revoke the role, a staff_admin always remains.
- **Concurrency:** role changes take an advisory transaction lock.
- **Audit:** every change and every refusal goes to `staff.audit_events`, which admin-api can only append to.
- **First staff_admin:** created offline by `docs/ops/staff-bootstrap.sql` (runbook `docs/ops/staff-bootstrap.md`). It refuses if one exists and writes its audit event in the same transaction.

**No impersonation** (plan gate):
- admin-api has no RPC that reads customer data or acts as a customer, and customer RPC paths return 404 there;
- `pp_admin_api` can't read customer tenant or auth tables.

Support access to customer data (support grants with customer consent) is later work and will need its own design.

## Audit events

`audit_events` gains `actor_type`, `actor_id`, `target_type` and `target_id`. Only IDs are stored: no emails, names or tokens. Customer audit events are append only for the customer role (no UPDATE or DELETE grant), and so are staff audit events for the admin role.

## Tests

`tests/integration/org_*_test.go`, `staff_roles_test.go`, `privileges_test.go`:
- create and join;
- every OrganizationService method with the other tenant's IDs, directly and nested;
- the RLS identity context;
- role limits, with refusals audited;
- the final owner, including the concurrent demotion race;
- invitation rules (wrong email, reuse, revoked, expired, unknown, already a member, malformed email);
- staff role rules and the bootstrap script;
- staff can't reach customer data;
- table privileges.

Mutation checks are listed in `docs/PROGRESS.md`.
