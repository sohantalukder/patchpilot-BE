#!/bin/sh
# Local backup drill (make backup-drill): backs up the dev stack's database and
# verified bucket to its pp-backups bucket with a throwaway age key, restores
# into a scratch Postgres, and checks the restore. Exit 0 only if it all matches.
set -eu
image=patchpilot/backup:dev
net=patchpilot_default
scratch=pp-restore-drill
keys="$HOME/.cache/patchpilot-drill"
pg="postgres:18.7-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5"

docker build -q -t "$image" "$(dirname "$0")" >/dev/null
mkdir -p "$keys"
docker run --rm --entrypoint age-keygen "$image" > "$keys/key.txt" 2>/dev/null
chmod 644 "$keys/key.txt" # read by the container's own user; deleted at the end
recipient=$(grep -o 'age1[a-z0-9]*' "$keys/key.txt" | head -1)
cleanup() { docker rm -f "$scratch" >/dev/null 2>&1 || true; rm -f "$keys/key.txt"; }
trap cleanup EXIT

s3="-e BACKUP_S3_ENDPOINT=http://seaweedfs:8333 -e BACKUP_S3_BUCKET=pp-backups -e BACKUP_S3_ACCESS_KEY_ID=pp-backup -e BACKUP_S3_SECRET_ACCESS_KEY=pp-backup-local-dev-only
 -e SOURCE_S3_ENDPOINT=http://seaweedfs:8333 -e SOURCE_S3_BUCKET=pp-verified -e SOURCE_S3_ACCESS_KEY_ID=pp-backup -e SOURCE_S3_SECRET_ACCESS_KEY=pp-backup-local-dev-only"
hardened="--read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true"

echo "# backup"
# shellcheck disable=SC2086
docker run --rm --network "$net" $hardened $s3 -e PGHOST=postgres -e PGPASSWORD=postgres-local-dev-only \
	-e BACKUP_AGE_RECIPIENT="$recipient" "$image"

echo "# restore into a scratch Postgres"
docker rm -f "$scratch" >/dev/null 2>&1 || true
docker run -d --name "$scratch" --network "$net" -e POSTGRES_PASSWORD=drill-local-only "$pg" >/dev/null
until docker exec "$scratch" pg_isready -U postgres -h 127.0.0.1 >/dev/null 2>&1; do sleep 1; done
# shellcheck disable=SC2086
docker run --rm --network "$net" $hardened $s3 -e PGHOST="$scratch" -e PGPASSWORD=drill-local-only \
	-e AGE_IDENTITY=/run/age/key.txt -v "$keys/key.txt:/run/age/key.txt:ro" --entrypoint restore-check.sh "$image"
