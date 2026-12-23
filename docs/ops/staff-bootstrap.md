# Runbook: first staff admin

admin-api has no way to create the first `staff_admin`. A staff member can't grant a role to themselves, and only a `staff_admin` can grant roles. The first one is therefore created offline (ADR-0003 item 6):

1. The future admin signs in to the staff app once (password and second factor), so their staff identity exists.
2. Two people, the operator and a witness, run `docs/ops/staff-bootstrap.sql` as the schema owner (`pp_owner`) over the private admin network. They pass the admin's staff email and a request ID that names the change ticket.
3. The script refuses if a `staff_admin` already exists. It grants the role and writes a `staff_role.bootstrap` audit event in the same transaction, then checks that exactly one `staff_admin` exists.
4. Record the ticket, both names and the output in the change log.

Every later grant or revoke goes through `patchpilot.admin.v1.StaffService` and is audited there. `tests/integration/staff_roles_test.go` runs this script's SQL against the test database.
