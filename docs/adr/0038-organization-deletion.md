# ADR-0038: Deleting an organization

Status: Accepted 2026-12-30 (founder decisions on timing, billing and the record kept).
Date: 2026-12-30

## Context

Organizations could be created, read and renamed, but not deleted; `docs/launch/retention.md` listed their data as kept with no window. The founder asked for full create, read, update and delete. Deleting removes apps, signed updates, deployments, billing records and the audit log for every member, so it needs protection against mistakes and stolen sessions.

## Decision

1. **Who.** Only an owner, who types the organization's exact name. The request is audited (`organization.delete_requested`). No fresh sign-in is asked (founder, 2026-12-30): on servers that require two-factor for step-up it sent owners without an authenticator into a setup they couldn't finish, and the typed name plus 30 days to restore already guard against mistakes.
2. **Billing first.** A subscription that is active, trialing, past due or paused blocks the request (`failed_precondition`); the owner cancels in Billing. Nothing calls the payment provider automatically.
3. **30-day grace period.** The request sets `organizations.delete_after` to 30 days ahead. From then on the organization is locked: every member call and every API token for it answers not found, invitations to it can't be accepted, and it is hidden from members who aren't owners. Owners still see it in their list, marked with the purge date, and can restore it (`RestoreOrganization`, audited `organization.restored`). Installed apps keep the update they run; the delivery API keeps answering checks during the grace period, so a restore changes nothing for end users.
4. **Purge.** A daily worker job finds organizations past `delete_after`. It deletes their stored files by the keys the database lists (artifact uploads and verified bytes, ticket attachments; the worker has no bucket listing, ADR-0006), then calls `purge_organization(org)`. That function, owned by the migration role and executable only by `pp_worker`, re-checks the date, deletes every row with that `org_id` in the `public` and `ops` schemas (retrying in dependency order) and the organization row, in one transaction. Each tenant table gets a `<table>_purge` policy for the owner role keyed on a purge-only setting, so ordinary owner sessions are unaffected. An integration test fails if a table with `org_id` lacks that policy or keeps rows after a purge.
5. **What stays.** One row in `organization_deletions`: the organization ID and name, who asked and when, the purge date, and when it was purged or restored. Staff can read it; the customer's own audit log is deleted. Verified objects are deleted despite ADR-0006's "immutable" (which means never overwritten). Encrypted nightly backups keep the data until they rotate out (ADR-0032).

## Consequences

- A deleted organization can be recovered by an owner for 30 days and not after.
- New tenant tables need a purge policy; the coverage test enforces it.
- River jobs that name a purged organization fail as not found and are discarded.
- Accounts (`auth.identities`) are not organization data and are not deleted.
- A stolen owner session can schedule a deletion; it can't make it immediate, and any owner can restore within 30 days.

## Alternatives considered

- Immediate deletion: simplest, no undo. Rejected by the founder.
- Cancelling the subscription automatically: needs the provider call inside the delete flow and risks surprise; rejected.
- Deleting every trace: support and security could not answer later questions about the organization; rejected for a minimal record.
