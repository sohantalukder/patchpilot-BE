# Runbook: backups and restore

ADR-0032. The job is `infra/docker/backup`; the nightly timer is installed by `infra/host/setup.sh`.

## Set up (once, before customer data goes in)

1. On your own machine, not the server: `docker run --rm --entrypoint age-keygen patchpilot/backup:unit > patchpilot-backup.key` (or `age-keygen` if age is installed). Store the file in the password manager and print a copy for the safe. The line `# public key: age1…` is the recipient.
2. Create a backup bucket in a different account or provider from the artifact storage, private, with object lock or versioning if the provider offers it. Create a key that can only write and list that bucket, and a read-only key on the verified bucket.
3. Fill the `BACKUP_*` values in the production env file (`infra/deploy/production.env.example` lists them) and add the backup bucket's host to the egress allowlist (`docs/ops/runbook.md`, "Adding an egress allowlist entry").
4. Run one backup by hand: `make backup DEPLOY_ENV=<env file>`. It prints `done` and exits 0.
5. Run a restore check (below) with the private key. Only then count backups as working.

## Every night

The host timer runs `make backup`. Each run writes `db/<UTC time>/globals.sql.age`, `patchpilot.dump.age` and `manifest.txt.age`, copies new artifacts to `objects/`, updates `db/LATEST` and deletes database backups older than `BACKUP_KEEP_DAYS`. A failed run exits non-zero and the timer's unit shows failed (`systemctl status patchpilot-backup`); the backup-age alert fires when `db/LATEST` is more than 26 hours old (slice 3).

## Restore check (monthly, and after any change to the job)

On a machine with Docker and the private key, never the production database:

```sh
docker network create pp-restore
docker run -d --name pp-restore-target --network pp-restore -e POSTGRES_PASSWORD=<any> postgres:18.7-alpine
docker run --rm --network pp-restore --env-file <file with the BACKUP_* and SOURCE_* values> \
  -e PGHOST=pp-restore-target -e PGPASSWORD=<same> -e AGE_IDENTITY=/run/age/key.txt \
  -v <path to patchpilot-backup.key>:/run/age/key.txt:ro --entrypoint restore-check.sh patchpilot/backup:unit
```

`BACKUP_STAMP=<UTC time>` picks an older backup. The check prints `ok` lines for the database (counts, RLS, roles, policies, migration version against the manifest) and the artifacts, and exits 0. Write the date and result in the drill log below. `make backup-drill` does the same on the dev stack with a throwaway key.

## Restoring production after a loss

1. Stop the unit (`make deploy-down`) and keep the broken volume until the restore is confirmed.
2. Start a fresh Postgres with the same image and superuser password, restore with the steps above into it (the restore check does the restore), then point the unit's `pgdata` at it or restore into the unit's own Postgres the same way.
3. Restore the artifacts: `rclone copy dst:<bucket>/objects src:<verified bucket>` with a write key on the verified bucket. Objects newer than the backup were never in it; customers re-upload those updates.
4. Start the unit with the same env file: the sealed store keys and webhook secrets only open with the same `STORE_CREDENTIAL_KEY` and `WEBHOOK_SECRET_KEY`.
5. Data written after the backup is gone: tell affected customers which window was lost.

## Drill log

| Date | Where | Backup | Result |
|---|---|---|---|
| 2026-12-26 | dev stack (`make backup-drill`) | 20261226T092217Z | ok: database matches manifest, 4,425 artifacts match; wrong key refused |
