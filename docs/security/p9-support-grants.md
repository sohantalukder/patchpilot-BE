# P9.1 security note: support access grants

Scope: ADR-0020, migration 00014, `admin.v1.Support`, `customer.v1.Support`, the staff Support access page and the customer Settings section.

## Threats and controls

- **Staff read a customer without consent (T04).** admin-api's database role had no tenant access before P9.1 and now holds only listed columns, behind row-level policies that need an active, unexpired grant held by the staff identity in `app.staff_id`. Each table has a restrictive policy too, so the tenant policies (which trust `app.org_id`) cannot admit admin-api alone. The organization policies, which read `memberships`, are scoped to customer-api and the owner role.
- **One staff member rides on another's grant.** The grant names one staff identity; `support_grant_allows` compares it with `app.staff_id`, which admin-api sets from the verified staff session, never from the request.
- **Grant outlives intent.** Owners choose 1 to 72 hours; a check constraint caps it at 72 hours after the decision; expiry needs no job; owners and admins revoke at once; losing the support role stops access immediately.
- **Consent by the wrong person.** Only owners approve or decline, after a sign-in within 10 minutes; developers, admins and billing members cannot.
- **Over-sharing.** The view has no member emails, token data, signing material, invoices, audit actors or update payloads; `SELECT *` on any of these tables is still refused for admin-api.
- **Silent access.** Requests, decisions, revokes and each view are audited in `staff.audit_events` and in the organization's `audit_events`; a view without a grant is audited as denied.

## Evidence (2026-12-25)

- `make integration` (whole suite): new `TestSupportGrantsNeedConsentAndEnd`; `TestOtherRolesHaveNoTenantTableAccess` and `TestStaffCannotReachCustomerData` now read whole rows (`SELECT *`) and still get permission denied.
- Direct database checks as `pp_admin_api`: `app.org_id` alone returns 0 rows; another staff identity 0 rows; expired grant 0 rows; `actor_id` and `payload` refused under a grant.

## Limits

- Local TOTP is not phishing resistant (ADR-0003 §5); production needs WebAuthn for staff.
- Owners who are away cannot consent.
