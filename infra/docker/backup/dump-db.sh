#!/bin/sh
# dump-db.sh DEST: the database as of the exported snapshot in PP_SNAPSHOT, encrypted, to DEST.
# App monitoring rows (end users' logs, errors, sessions and issues, the record
# IDs kept for deduplication, deletion requests and screenshot uploads) are never backed up (ADR-0036 §20): their tables and
# partitions are dumped without data. counts.sql leaves the same tables out.
set -eu
set -o pipefail
pg_dump -Fc -d patchpilot --snapshot="${PP_SNAPSHOT:?}" \
	--exclude-table-data='public.app_log_records*' --exclude-table-data='public.app_sessions*' \
	--exclude-table-data='public.app_error_inbox' --exclude-table-data='public.monitor_record_ids*' \
	--exclude-table-data='public.app_error_events*' --exclude-table-data='public.app_issue*' --exclude-table-data='public.monitor_deletions' \
	--exclude-table-data='public.app_attachments' | age -r "$BACKUP_AGE_RECIPIENT" | rclone rcat "$1"
