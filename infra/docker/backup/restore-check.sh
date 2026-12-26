#!/bin/sh
# Restore check (ADR-0032): restores one backup (default LATEST) into the empty
# Postgres that PG* points at, then compares row counts, forced RLS, service
# role attributes, policies and the migration version with the backup's
# manifest, and the backed-up artifacts with the source bucket. Needs the age
# identity file (the offline private key) at AGE_IDENTITY.
set -eu
set -o pipefail
. /usr/local/bin/lib.sh
: "${BACKUP_S3_BUCKET:?}" "${SOURCE_S3_BUCKET:?}" "${PGHOST:?}" "${PGPASSWORD:?}" "${AGE_IDENTITY:?}"
export PGUSER="${PGUSER:-postgres}"
remotes
stamp="${BACKUP_STAMP:-$(rclone cat "dst:$BACKUP_S3_BUCKET/db/LATEST")}"
dir="dst:$BACKUP_S3_BUCKET/db/$stamp"
dec() { age -d -i "$AGE_IDENTITY"; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "restore $stamp: roles"
# The target's own superuser already exists; every other role is created.
rclone cat "$dir/globals.sql.age" | dec | grep -vE '^(CREATE|ALTER) ROLE postgres( |;)' > "$work/globals.sql"
psql -Xq -v ON_ERROR_STOP=1 -d postgres -f "$work/globals.sql"
echo "restore $stamp: database"
rclone cat "$dir/patchpilot.dump.age" | dec > "$work/patchpilot.dump"
pg_restore --create --exit-on-error -d postgres "$work/patchpilot.dump"
rclone cat "$dir/manifest.txt.age" | dec > "$work/manifest.txt"

{ counts; security; } > "$work/restored.txt"
fail=0
if diff -u "$work/manifest.txt" "$work/restored.txt" > "$work/diff.txt"; then
	echo "ok   database: counts, RLS, roles, policies and migration version match the manifest"
else
	echo "FAIL database differs from the manifest:"
	cat "$work/diff.txt"
	fail=1
fi
grep -q '^migration ' "$work/restored.txt" || { echo "FAIL no migration version"; fail=1; }
if grep '^rls ' "$work/restored.txt" | grep -q ' false'; then
	echo "note tables without forced RLS (as in the source; they belong to one service's own schema):"
	grep '^rls ' "$work/restored.txt" | grep ' false'
fi
# Every backed-up object must still match its source; objects newer than the
# backup are not expected to be there.
if rclone check --one-way "dst:$BACKUP_S3_BUCKET/objects" "src:$SOURCE_S3_BUCKET"; then
	echo "ok   artifacts: every backed-up object matches its source"
else
	echo "FAIL artifacts differ"; fail=1
fi
exit $fail
