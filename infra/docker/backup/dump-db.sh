#!/bin/sh
# dump-db.sh DEST: the database as of the exported snapshot in PP_SNAPSHOT, encrypted, to DEST.
set -eu
set -o pipefail
pg_dump -Fc -d patchpilot --snapshot="${PP_SNAPSHOT:?}" | age -r "$BACKUP_AGE_RECIPIENT" | rclone rcat "$1"
