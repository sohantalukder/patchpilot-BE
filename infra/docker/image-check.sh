#!/usr/bin/env bash
# Hardened-runtime check for the production images (P1 slice 4b).
# Each service image must run as non-root with a read-only root filesystem,
# no Linux capabilities and no privilege escalation, and still serve its
# health endpoints against the local database. Requires `make dev migrate`.
# Usage: infra/docker/image-check.sh <tag>
set -euo pipefail

tag="${1:?usage: image-check.sh <tag>}"
network=patchpilot_default
local_db() { echo "postgres://$1:$1-local-dev-only@postgres:5432/patchpilot?sslmode=disable"; }
valkey="redis://:valkey-local-dev-only@valkey:6379/0"
hardened=(--read-only --cap-drop ALL --security-opt no-new-privileges)
started=()
cleanup() { [ ${#started[@]} -eq 0 ] || docker rm -f "${started[@]}" >/dev/null 2>&1 || true; }
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

# Counts shell binaries anywhere in the image filesystem (e.g. /bin/sh, /busybox/sh).
shell_count() {
  local cid n
  cid=$(docker create "$1")
  n=$(docker export "$cid" | tar -tf - | grep -cE '(^|/)(sh|ash|bash|dash|zsh|busybox)$' || true)
  docker rm "$cid" >/dev/null
  echo "$n"
}

for spec in customer-api:pp_customer_api:8080:18080 admin-api:pp_admin_api:8081:18081 delivery-api:pp_delivery_api:8082:18082 ingest-api:pp_ingest_api:8084:18084 worker:pp_worker:8083:18083; do
  IFS=: read -r bin role port host_port <<<"$spec"
  image="patchpilot/$bin:$tag"

  [ "$(docker image inspect --format '{{.Config.User}}' "$image")" = "65532:65532" ] || fail "$image does not run as 65532:65532"
  [ "$(shell_count "$image")" = "0" ] || fail "$image contains a shell"

  name="pp-image-check-$bin"
  extra=()
  # Sign-in settings are required at startup; discovery is lazy, so the IdP
  # need not be reachable from the container for health checks.
  case "$bin" in
    customer-api) extra=(-e OIDC_ISSUER_URL=http://127.0.0.1:58080/realms/patchpilot-customer -e OIDC_CLIENT_ID=patchpilot-customer-api
      -e OIDC_CLIENT_SECRET=patchpilot-customer-api-local-dev-only -e OIDC_REDIRECT_URL=http://127.0.0.1:3000/api/v1/auth/callback
      -e PUBLIC_ORIGIN=http://127.0.0.1:3000 -e "VALKEY_URL=$valkey" -e S3_ENDPOINT=http://storage.invalid
      -e S3_ACCESS_KEY_ID=pp-customer-api -e S3_SECRET_ACCESS_KEY=pp-customer-api-local-dev-only -e S3_STAGING_BUCKET=pp-staging) ;;
    delivery-api) extra=(-e "VALKEY_URL=$valkey" -e S3_ENDPOINT=http://storage.invalid -e S3_ACCESS_KEY_ID=pp-delivery-api
      -e S3_SECRET_ACCESS_KEY=pp-delivery-api-local-dev-only -e S3_VERIFIED_BUCKET=pp-verified) ;;
    ingest-api) extra=(-e "VALKEY_URL=$valkey" -e MONITOR_KEY=monitor-key-local-dev-only-000000000001) ;;
    worker) extra=(-e S3_ENDPOINT=http://storage.invalid -e S3_ACCESS_KEY_ID=pp-worker -e S3_SECRET_ACCESS_KEY=pp-worker-local-dev-only
      -e S3_STAGING_BUCKET=pp-staging -e S3_VERIFIED_BUCKET=pp-verified --tmpfs /tmp:size=160m,uid=65532,gid=65532,mode=0700) ;;
    admin-api) extra=(-e OIDC_ISSUER_URL=http://127.0.0.1:58080/realms/patchpilot-staff -e OIDC_CLIENT_ID=patchpilot-admin-api
      -e OIDC_CLIENT_SECRET=patchpilot-admin-api-local-dev-only -e OIDC_REDIRECT_URL=http://127.0.0.1:3001/api/v1/auth/callback
      -e PUBLIC_ORIGIN=http://127.0.0.1:3001 -e OIDC_REQUIRED_ACR=mfa -e "VALKEY_URL=$valkey") ;;
  esac
  docker run -d --name "$name" "${hardened[@]}" --network "$network" -p "127.0.0.1:$host_port:$port" \
    -e APP_ENV=development -e DATABASE_URL="$(local_db "$role")" ${extra[@]+"${extra[@]}"} "$image" >/dev/null
  started+=("$name")

  ok=""
  for _ in $(seq 50); do
    if curl -sf -o /dev/null "http://127.0.0.1:$host_port/readyz"; then ok=1; break; fi
    sleep 0.2
  done
  [ -n "$ok" ] || { docker logs "$name" >&2; fail "$image never became ready under the hardened runtime"; }
  echo "ok  $image: non-root, no shell, read-only, no capabilities, /healthz $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$host_port/healthz"), /readyz 200"
done

migrate="patchpilot/migrate:$tag"
docker run --rm "${hardened[@]}" --network "$network" -e APP_ENV=development \
  -e MIGRATION_DATABASE_URL="$(local_db pp_owner)" "$migrate" status >/dev/null || fail "$migrate status failed"
echo "ok  $migrate: runs 'status' under the hardened runtime"
