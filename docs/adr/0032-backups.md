# ADR-0032: Encrypted nightly backups to an S3-compatible bucket

Status: Accepted (founder decision, 2026-12-26, P12)

## Context

Everything PatchPilot keeps (customers, audit, billing records, sealed store keys, ops logs) is in one Postgres volume on one host, and verified artifacts are in one bucket. Until now there was no backup. The founder chose encrypted dumps to any S3-compatible bucket over continuous WAL archiving, which would give a better recovery point but more moving parts on one host. The real bucket is chosen later.

## Decision

1. **A `backup` job in the deploy stack** (`infra/deploy/compose.yaml`, profile `backup`; image `infra/docker/backup`: Alpine with pg_dump 18, age and rclone, pinned). The host runs it nightly with a systemd timer (`make backup`).
2. **Database**: `pg_dumpall --globals-only` (roles with their password hashes) and `pg_dump -Fc` of `patchpilot`. The dump and a manifest (row count per table, forced RLS per table, service role attributes, policy count, migration version) come from one read-only transaction (`pg_export_snapshot` and `pg_dump --snapshot`), so they describe the same moment.
3. **Encryption**: every database file is encrypted with age to one X25519 recipient. Only the public key is on the host. The private key stays offline with the founder, so someone who takes the host can't read past backups.
4. **Artifacts**: the verified bucket is copied incrementally to `objects/` in the backup bucket, never overwriting (`--immutable`, objects are content-addressed), then hash-checked against one listing taken before the copy. Staging is not backed up (unverified uploads are retried by the CLI). Objects are not age-encrypted; they rely on the backup bucket being private and encrypted at rest by the provider. Most are delivered to any device anyway; ticket attachments (`tickets/`) are the confidential part.
5. **Retention**: database backups older than `BACKUP_KEEP_DAYS` (30) are deleted; artifacts are kept. A `db/LATEST` object names the newest backup, which the monitoring in P12 slice 3 alerts on.
6. **Restore check**: `restore-check.sh` restores a backup into an empty Postgres and compares it with the manifest, then checks every backed-up object still matches its source. `make backup-drill` runs the whole cycle on the dev stack with a throwaway key.

## Consequences

- Recovery point: up to 24 hours of data can be lost. Recovery time: the size of the dump plus a restore, minutes at current volume.
- The backup bucket must be in a different account or provider from the primary storage, with a key that can only write and list it. Object lock or versioning on that bucket (if the provider has it) protects against a host that deletes backups; without it, a compromised host holding the backup key can delete them.
- Losing the age private key makes every database backup unreadable. It is kept in two places (password manager and a printed copy in a safe), and the drill uses it.
- The dump includes sealed store keys and webhook secrets as ciphertext; restoring them needs the same `STORE_CREDENTIAL_KEY` and `WEBHOOK_SECRET_KEY`, which are not in the backup.
