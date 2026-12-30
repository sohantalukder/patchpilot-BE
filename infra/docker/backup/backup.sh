#!/bin/sh
# Nightly backup (ADR-0032): roles and the database, encrypted to an age
# recipient whose private key is kept offline, plus the verified artifact
# bucket, to an S3-compatible backup bucket. Exits non-zero on any failure.
set -eu
set -o pipefail
. /usr/local/bin/lib.sh
: "${BACKUP_AGE_RECIPIENT:?}" "${BACKUP_S3_BUCKET:?}" "${SOURCE_S3_BUCKET:?}" "${PGHOST:?}" "${PGPASSWORD:?}"
export PGUSER="${PGUSER:-postgres}"
keep="${BACKUP_KEEP_DAYS:-30}"
remotes
stamp=$(date -u +%Y%m%dT%H%M%SZ)
dir="dst:$BACKUP_S3_BUCKET/db/$stamp"
enc() { age -r "$BACKUP_AGE_RECIPIENT"; }

echo "backup $stamp: roles"
pg_dumpall --globals-only | enc | rclone rcat "$dir/globals.sql.age"
echo "backup $stamp: database"
# One read-only transaction exports its snapshot to pg_dump and counts rows in
# that same snapshot, so the manifest matches the dump exactly.
q=/usr/local/share/patchpilot-backup
psql -XAtq -v ON_ERROR_STOP=1 -d patchpilot <<SQL | enc | rclone rcat "$dir/manifest.txt.age"
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT pg_export_snapshot() AS snap \gset
\setenv PP_SNAPSHOT :snap
\! dump-db.sh '$dir/patchpilot.dump.age'
\if :SHELL_ERROR
SELECT 'pg_dump failed'::int;
\endif
\i $q/counts.sql
\i $q/security.sql
COMMIT;
SQL

echo "backup $stamp: artifacts"
# Verified objects are content-addressed and never change: copy what's new,
# refuse to overwrite anything (--immutable), then compare hashes. Objects
# keep arriving during a backup, so copy and check one listing taken first.
list=$(mktemp)
rclone lsf -R --files-only "src:$SOURCE_S3_BUCKET" > "$list"
rclone copy --immutable --transfers 8 --files-from-raw "$list" "src:$SOURCE_S3_BUCKET" "dst:$BACKUP_S3_BUCKET/objects"
rclone check --one-way --files-from-raw "$list" "src:$SOURCE_S3_BUCKET" "dst:$BACKUP_S3_BUCKET/objects"
echo "backup $stamp: $(wc -l < "$list") artifacts present in the backup"

echo "$stamp" | rclone rcat "dst:$BACKUP_S3_BUCKET/db/LATEST"
# The worker reports this as patchpilot_backup_last_success_timestamp_seconds.
# On stdin, not -c: psql expands :'stamp' only in statements it reads.
echo "INSERT INTO ops.backup_runs (backup) VALUES (:'stamp');" | psql -Xq -v ON_ERROR_STOP=1 -d patchpilot -v stamp="$stamp"
echo "backup $stamp: removing database backups older than $keep days"
rclone delete --min-age "${keep}d" --exclude LATEST "dst:$BACKUP_S3_BUCKET/db"
rclone rmdirs --leave-root "dst:$BACKUP_S3_BUCKET/db"
echo "backup $stamp: done"
