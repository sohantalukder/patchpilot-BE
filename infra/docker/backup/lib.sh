#!/bin/sh
# Shared by backup.sh and restore-check.sh: rclone remotes from the environment
# (nothing is written to disk) and the table counts both sides compare.

# dst: the backup bucket. src: the verified artifact bucket.
remotes() {
	export RCLONE_CONFIG_DST_TYPE=s3 RCLONE_CONFIG_DST_PROVIDER=Other \
		RCLONE_CONFIG_DST_ENDPOINT="${BACKUP_S3_ENDPOINT:?}" RCLONE_CONFIG_DST_REGION="${BACKUP_S3_REGION:-auto}" \
		RCLONE_CONFIG_DST_ACCESS_KEY_ID="${BACKUP_S3_ACCESS_KEY_ID:?}" RCLONE_CONFIG_DST_SECRET_ACCESS_KEY="${BACKUP_S3_SECRET_ACCESS_KEY:?}" \
		RCLONE_CONFIG_DST_FORCE_PATH_STYLE=true RCLONE_CONFIG_DST_NO_CHECK_BUCKET=true
	export RCLONE_CONFIG_SRC_TYPE=s3 RCLONE_CONFIG_SRC_PROVIDER=Other \
		RCLONE_CONFIG_SRC_ENDPOINT="${SOURCE_S3_ENDPOINT:?}" RCLONE_CONFIG_SRC_REGION="${SOURCE_S3_REGION:-auto}" \
		RCLONE_CONFIG_SRC_ACCESS_KEY_ID="${SOURCE_S3_ACCESS_KEY_ID:?}" RCLONE_CONFIG_SRC_SECRET_ACCESS_KEY="${SOURCE_S3_SECRET_ACCESS_KEY:?}" \
		RCLONE_CONFIG_SRC_FORCE_PATH_STYLE=true
}

# counts and security print the facts a backup's manifest records and a
# restore must reproduce (SQL in /usr/local/share/patchpilot-backup).
counts() { psql -XAtq -v ON_ERROR_STOP=1 -d "${1:-patchpilot}" -f /usr/local/share/patchpilot-backup/counts.sql; }
security() { psql -XAtq -v ON_ERROR_STOP=1 -d "${1:-patchpilot}" -f /usr/local/share/patchpilot-backup/security.sql; }
