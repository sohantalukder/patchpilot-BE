# On-call: contacts, severity, checklists and drills

For whoever is on call for the `patchpilot-unit` stack. The steps for each kind of incident are in `docs/ops/runbook.md`; this page says who to call, how fast, and what to check routinely. Host setup: `docs/ops/host-setup.md`. Alerts: `docs/ops/monitoring.md`. `u` below is the compose shorthand defined at the top of the runbook.

There is no production host yet, and nobody has been on call. The contacts below are open until the founder fills them in.

## Owner and contacts

| Role | Name | How to reach | Backup |
|---|---|---|---|
| Service owner (decides on customer notices and go/no-go) | TBD (founder) | TBD | TBD |
| Primary on-call | TBD (founder) | TBD | TBD |
| Secondary on-call | TBD (founder) | TBD | TBD |
| Security contact (vulnerability reports, `security.txt`) | TBD (founder) | TBD | TBD |
| Staff admins who can place and release holds | TBD (founder) | TBD | TBD |
| Holder of the offline backup age key | TBD (founder) | TBD | TBD |
| Legal or privacy counsel (data exposure) | TBD (founder) | TBD | TBD |

| Provider | Used for | Support contact | Account owner |
|---|---|---|---|
| Host provider | the VM | TBD | TBD |
| Domain registrar and DNS | public hostnames | TBD | TBD |
| Cloudflare R2 | artifact buckets | TBD | TBD |
| Backup bucket provider | off-site backups | TBD | TBD |
| Identity provider | customer and staff sign-in | TBD | TBD |
| Paddle | billing | TBD | TBD |
| Resend | sign-in codes and alert emails | TBD | TBD |

Keep this page free of phone numbers and personal emails if the repo is ever shared; a pointer to the password manager entry is enough.

## Severity

The response times are goals for a small team, not a service level anyone has agreed to. There is no 24-hour cover while one person is on call.

| Level | Examples | First response | Updates to affected customers |
|---|---|---|---|
| SEV1 | customer data exposed or changed by someone who shouldn't; a staff route reachable from the internet; update delivery down for everyone; a signed update that devices should not trust is being served | 30 minutes | every hour until contained |
| SEV2 | sign-in, uploads or billing down; a bad update rolling out at one customer; two nightly backups in a row failed; the egress proxy down | 2 hours | when the cause is known, and when fixed |
| SEV3 | one customer's problem with a workaround; one failed backup; a certificate expiring within 14 days; a disk over 80% | next working day | on request |

Raise the level when in doubt. Lowering it later costs less.

## Incident steps

1. Start the incident notes as the runbook says (`docs/ops/runbook.md`, "Incidents"): time, who, what you saw, what you did. Name the severity.
2. Contain before you diagnose.
   - A bad or suspicious update: place a staff incident hold (ADR-0021; runbook, "A bad or suspicious update is rolling out: hold the deployment"). The hold stops new installations at once. Only the customer's signed withdraw takes the update back from devices that have it, so ask them for one when the update itself is the problem.
   - A leaked token or a compromised account: the runbook sections for API tokens, staff accounts and customer accounts.
   - A dependency down: the runbook's Health section and "The egress proxy is down".
3. Roll back our own release if it caused the problem: check out the previous release tag in both repos and run `make deploy-up DEPLOY_ENV=<env file>` (runbook, "Start and stop"). If that release added a migration, first check that the previous binaries work with the newer schema. Don't run migrations down in production without a backup taken just before (`make backup`).
4. Restore from backup only for lost or corrupted data (`docs/ops/backup.md`, "Restoring production after a loss").
5. Tell the people affected. The service owner decides what customers are told and when. There is no status page yet; email the organization owners. A possible data exposure goes to the service owner and counsel at once: they decide on notices, and the deadlines depend on the law that applies.
6. Close the incident when the cause is fixed or contained and holds are released or handed to the customer.
7. Write a post-incident review within five working days: timeline from the notes and the audit logs, cause, what contained it, what was slow, and follow-up items with an owner each. No blame. Keep reviews with the incident notes.

## Checklists

### Daily

- Look at open alerts (`docs/ops/monitoring.md`).
- Last night's backup: `systemctl status patchpilot-backup` shows the last run succeeded.
- `u ps`: every service up, Postgres and Valkey healthy (runbook, "Health").
- Staff console: open holds under Incidents, new entries under Crashes.
- `df -h /`: under 80%.

### Weekly

- `sudo bash infra/host/setup.sh --check` on the host: every line `ok`.
- Staff console, Audit: staff actions you don't recognise.
- `u logs --since 168h egress | grep TCP_DENIED`: refusals you can't explain may be a new dependency, or something trying to get out.
- `/var/log/unattended-upgrades/` and `last reboot`: updates installed and reboots went through.
- `apt list --upgradable 2>/dev/null | grep -i docker`: Docker updates waiting (upgraded by hand, `docs/ops/host-setup.md`).
- `docker system df`: image and build cache growth.

### Handing over

Pass on open incidents, open holds, failed backups, and anything changed on the host that week.

## Drill schedule

Record each run in the drill log below with the date, where it ran and the result. A drill on the dev stack proves the procedure, not production.

| Drill | How | Every | Last run |
|---|---|---|---|
| Backup restore check | `docs/ops/backup.md`, "Restore check" | month | 2026-12-26, dev stack only (`docs/ops/backup.md`, drill log) |
| Hold and release containment | place a hold on a test deployment, confirm a new installation gets nothing and the customer can't resume, release it (ADR-0021); the code path is also checked by the tests in `docs/ops/drills.md`, "Containment drill" | quarter | tests 2026-12-28; people not yet |
| Release rollback | deploy the previous release tag on a non-production unit and check it serves | quarter | not yet |
| Sealing key rotation (`WEBHOOK_SECRET_KEY`, `STORE_CREDENTIAL_KEY`, `IDP_TOKEN_KEY`) | `docs/ops/key-rotation.md`, "Sealing keys", on a non-production unit; wait for the worker's `reseal ... resealed=0` | six months | `TestSealingKeyRotation` 2026-12-28; on a unit not yet |
| Signing key rotation and recovery | `docs/ops/key-rotation.md` with a test app | six months | not yet |
| Outage: Postgres, Valkey, object storage, egress proxy down; worker killed mid-job | `make drills` on a non-production unit (`docs/ops/drills.md`) | quarter | 2026-12-28, local unit only |
| Host rebuild | provision a fresh VM with `infra/host/setup.sh` and restore the latest backup onto it | year | not yet |
| Contact check | call or message everyone in the contact tables | quarter | not yet |
| Load run | `make load`, then compare with `docs/ops/load.md` | before pilots, then after big changes | 2026-12-28, laptop VM only |

### Drill log

| Date | Drill | Where | Result | Follow-up |
|---|---|---|---|---|
| 2026-12-28 | Outage drills, containment tests, sealing-key rotation test, load run | local unit and dev stack | ok (`docs/ops/drills.md`, `docs/ops/load.md`) | re-run on the first real host |
