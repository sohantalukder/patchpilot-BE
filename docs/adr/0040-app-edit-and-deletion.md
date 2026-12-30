# ADR-0040: Editing and deleting an app

Status: Accepted 2026-12-30 (founder: a 30-day restore window; edit the name and store IDs, and add a platform).
Date: 2026-12-30

## Context

An app could be registered and have its framework and country setting changed, but not renamed, given a corrected application ID or bundle ID, or deleted. Deleting an app removes its updates, deployments, data revisions, store releases and insights, so a slip or a stolen session must not make that immediate. Organization deletion (ADR-0038) already solved the same problem one level up.

## Decision

1. **Edit.** `UpdateApp` (owners and admins, audited `app.update`) sets the name and adds platforms or changes their store IDs. Platforms not listed stay. The slug never changes, because the CLI's `patchpilot.json` and console links use it. Platforms are never removed: their runtimes, releases and deployments would be left pointing at nothing.
2. **Who deletes.** Only an owner, typing the app's exact name (`DeleteApp`, audited `app.delete_requested`). No fresh sign-in, as for organizations.
3. **30-day grace period.** The request sets `apps.delete_after` 30 days ahead. The lock lives in the database, so every current and future query honours it. A restrictive policy hides the app row from `pp_customer_api`, and every table with `app_id` gets a restrictive `<table>_app_live` policy that shows a row only while its app is visible. Every member call and API token then sees the app as gone (not found, or empty lists), and writes to it fail. A transaction sees deleted apps only after it sets `app.deleted_apps = 'visible'`. Three calls do that: `DeleteApp`, `RestoreApp` (owners, audited `app.restored`) and an owner's `ListApps`, which shows the purge date (`App.delete_time`). The delivery API is unaffected, so installed apps keep checking and reporting, and a restore changes nothing for end users.
4. **Purge.** A daily worker job finds apps past `delete_after` (worker policy `apps_purge_due`). It deletes their staged uploads, and their verified objects unless another app in the organization has the same bytes (verified objects are stored per organization by hash, ADR-0006). Then it calls `purge_app(org, app)`. That function is owned by the migration role and executable only by `pp_worker`. It re-checks the date, deletes staff holds on the app's deployments and every row with that `app_id` in `public` and `ops` (retrying in dependency order), then deletes the app, all in one transaction.
5. **What stays.** `usage_ledger` rows (billing history), so deleting an app never lowers a month's activation count, and the organization's audit events about the app. The ledger's foreign key to `updates` is dropped for that. Its rows are written only from events of published deployments, so the key added no check. Nightly backups keep the rest until they rotate out (ADR-0032).

## Consequences

- A deleted app can be restored by an owner for 30 days and not after.
- A new table with `app_id` needs a `<table>_app_live` policy. An integration test fails without one. `purge_app` finds such tables by itself.
- Plan limits count only live apps, since the count runs as the customer API.
- Customer-API queries on app tables carry an extra semi-join to `apps`.
- The shared-bytes check and the purge are separate transactions. An identical file uploaded to another app in between loses its verified object and fails verification on download. The upload can be repeated.
- Store actions already queued for the app may still run during the grace period. Nothing new can be queued.

## Alternatives considered

- Immediate deletion: smaller, but a mistake can't be undone. Rejected by the founder.
- Checking `delete_after` in every service method: dozens of call sites, and easy to miss in new ones. The database policy covers them all.
- Changing the slug on edit: breaks every checked-in `patchpilot.json` and bookmarked link. Rejected.
