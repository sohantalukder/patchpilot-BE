# P9.11 security note: support tickets

Scope: ADR-0023, migration 00019, `customer.v1.Tickets`, `admin.v1.Tickets`, the attachment check in the worker, the `notify` package, the customer Support pages and the staff Tickets pages.

## Threats and controls

- **A ticket becomes a way into the organization.** admin-api's new access covers the three ticket tables only, as listed columns (no customer identity ID, no file hash), behind a policy that calls `staff_is_support()`. Apps, deployments, members and the audit log still need an ADR-0020 grant; the integration test checks that a support staff member with no grant reads 0 apps while reading tickets.
- **Staff without the support role read tickets.** The API refuses and audits it, and the database answers 0 rows even when admin-api asks directly with that staff identity in `app.staff_id`.
- **admin-api writes to tenant tables.** It holds no `INSERT` or `UPDATE` on any ticket table. Replies, status, assignment and download checks go through `SECURITY DEFINER` functions owned by the migration role, executable only by `pp_admin_api`; each re-checks the support role from `staff.role_assignments`, and the organization audit row is written in the same statement. Assigning to staff without the support role is refused.
- **Members see each other's tickets.** Developers and other non-admin roles see only tickets they opened; another member's ticket number answers NotFound, like an unknown number. Another organization's numbers are NotFound too, and RLS on `app.org_id` backs this up.
- **Customers impersonate support in a thread.** customer-api's insert policy on `ticket_messages` requires `author_type = 'customer'`; only the staff function writes staff messages.
- **Malicious or mislabelled files.** Seven types only, by extension and declared type. At most 10 MiB, exact length enforced by the presigned PUT and checked again by the worker, plus the declared SHA-256 and the file's own bytes (magic bytes for PNG, JPEG, WebP, PDF, ZIP; JSON must parse; text must be UTF-8 without NUL). The worker stores the bytes it hashed, not the staged object. Five non-rejected files per message, counted under an advisory lock. Files attach only to the caller's own message.
- **Files served in the console's origin.** Downloads are presigned GETs on the storage host with `Content-Disposition: attachment` and the declared type, valid for 5 minutes, for `ready` files only. Nothing is proxied through the dashboards.
- **Storage credentials reach beyond tickets.** customer-api and admin-api can read only `pp-verified/tickets/*` (SeaweedFS prefix actions); the integration test checks that both get AccessDenied outside that prefix and cannot write under it. admin-api's credential is its own.
- **Silent staff access.** Every staff action and refusal is in `staff.audit_events`. Staff replies, status changes and downloads are in the organization's audit log (actor `system`); customer ticket actions and the worker's verdicts are there too.
- **Customer content in logs.** Logged emails name recipients by role and ID and carry the ticket number and subject, never message text or addresses.

## Evidence (2026-12-25)

- Migration 00019 up, down, up (`make integration`).
- `make integration` (whole suite, 107 tests): new `TestSupportTickets` covers member vs owner and admin visibility, cross-organization NotFound, the operations role refused (API and database), type, size and count limits, a Windows executable named `.png` rejected by magic bytes, download links for the ticket's organization and support staff only and not for rejected files, the storage prefix limits, staff reply, status, assign, a grant requested from the ticket and approved, both audit logs, logged emails in `ops.app_logs`, and admin-api, delivery-api and worker refused on whole ticket rows and on direct writes.
- `make lint`, `make test` (new unit tests for the attachment rules and content check, and the log mailer), `make proto-lint`.

## Limits

- No real email: nobody is notified until a provider is chosen.
- The local SeaweedFS reads `s3.json` only at start; after pulling this change, restart it (`docker restart patchpilot-seaweedfs-1`). The single-unit deployment (`infra/deploy`) does not yet pass `S3_VERIFIED_BUCKET` to customer-api or a storage credential to admin-api, so downloads there answer `failed_precondition` until it does. Production needs R2 tokens scoped the same way.
- Magic bytes prove the type, not that the file is harmless: a PDF or ZIP can still carry malicious content. Staff should open downloads in a sandboxed viewer; malware scanning is not in this slice.
- Copied organization and author names go stale after a rename.
- Staff cannot attach files.
