# P9.2 security note: staff incident holds

Scope: ADR-0021, migration 00015, `admin.v1.Incidents`, the customer deployment's `hold`, the staff Incidents page.

## Threats and controls

- **Staff publish or roll back on a customer's behalf.** A hold only pauses: no step is signed and devices keep what they have. Withdraw stays a customer-signed step and still works during a hold.
- **admin-api writes tenant data.** admin-api has no `UPDATE` on `deployments`; it calls `staff_hold_deployment` and `staff_release_hold`, `SECURITY DEFINER` functions with a fixed `search_path`, executable only by `pp_admin_api`, that check state, move it, record the hold and write the organization's audit event together.
- **Abuse by one role.** Security or operations hold; only security releases; billing, support and staff admins can't hold. Refusals are audited.
- **Customer undoes containment.** Resume is refused while a hold is open, with the reason and who placed it.
- **Silent action.** Hold and release are in `staff.audit_events` and the organization's `audit_events`; the customer sees the open hold on the deployment.

## Evidence (2026-12-25)

- `make integration` (whole suite): new `TestIncidentHoldsPauseUntilSecurityReleases` (role checks, reason length, delivery stops for new installations, customer resume refused, withdraw allowed, release by security only, release leaves the deployment paused, audits on both sides, `UPDATE deployments` refused for admin-api).

## Limits

- Installations that already have the update keep it until the customer withdraws.
- Staff need the organization and deployment IDs.
