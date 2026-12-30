#!/bin/sh
# Load runs (P12 slice 4, P14 A1, docs/ops/load.md). Copies the dev database to
# a scratch one, starts the delivery-api, customer-api and ingest-api unit images
# against it with the unit's limits (1 CPU, 256 MiB, read-only, no capabilities),
# runs k6 from a container, then removes the containers and the scratch database.
# LOAD_RUNS picks the runs (default "delivery customer monitor").
# Needs make dev (Postgres, Valkey, SeaweedFS) and the unit images (make
# deploy-up or docker compose build).
# Results: bin/load/delivery.json, bin/load/customer.json, bin/load/monitor.json.
set -eu
cd "$(dirname "$0")/../.."
NET=patchpilot_default
K6=grafana/k6:2.4.0@sha256:d41bb79cd8de5a7ad619b53570e3712633e8bff0937010a5c6c57a4747e7a276
DB=patchpilot_load
SUBNET=$(docker network inspect "$NET" -f '{{range .IPAM.Config}}{{.Subnet}}{{end}}')
PSQL="docker compose -f infra/docker/compose.yaml exec -T postgres psql -U postgres -v ON_ERROR_STOP=1 -At"
mkdir -p bin/load

cleanup() {
	docker rm -f pp-load-delivery pp-load-customer pp-load-ingest >/dev/null 2>&1 || true
	$PSQL -c "DROP DATABASE IF EXISTS $DB WITH (FORCE)" >/dev/null || true
}
trap cleanup EXIT

cleanup
$PSQL -c "CREATE DATABASE $DB OWNER pp_owner" -c "REVOKE ALL ON DATABASE $DB FROM PUBLIC" \
	-c "GRANT CONNECT ON DATABASE $DB TO pp_customer_api, pp_delivery_api, pp_ingest_api" >/dev/null
# A dump, not CREATE DATABASE ... TEMPLATE, so the dev servers may stay connected.
docker compose -f infra/docker/compose.yaml exec -T postgres sh -c "pg_dump -U postgres patchpilot | psql -q -U postgres -v ON_ERROR_STOP=1 -d $DB" >/dev/null
want() { case " ${LOAD_RUNS:-delivery customer monitor} " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }

# Up to 50 live code deployment steps, as check and event targets.
$PSQL -d $DB -c "SELECT coalesce(json_agg(t), '[]') FROM (SELECT DISTINCT s.org_id AS org, s.app_id AS app, s.platform, s.runtime_id AS runtime, c.name AS channel
	FROM deployment_steps s JOIN deployments d ON d.id = s.deployment_id JOIN channels c ON c.id = s.channel_id
	WHERE d.state = 'active' AND s.published_at IS NOT NULL AND s.schema_id IS NULL AND s.expires_at > now() LIMIT 50) t" >bin/load/targets.json
echo "targets: $(grep -o '"org"' bin/load/targets.json | wc -l | tr -d ' ')"

# A one-day apps:read API token on the organization with the most apps, in the scratch copy only.
TOKEN="ppat_$(openssl rand 32 | openssl base64 -A | tr '+/' '-_' | tr -d '=')"
HASH=$(printf %s "$TOKEN" | openssl dgst -sha256 -hex | sed 's/.* //')
$PSQL -d $DB -c "INSERT INTO api_tokens (org_id, name, prefix, token_hash, scopes, created_by, expires_at)
	SELECT m.org_id, 'load test', substr('$TOKEN', 1, 13), decode('$HASH', 'hex'), ARRAY['apps:read'], m.identity_id, now() + interval '1 day'
	FROM memberships m WHERE m.role = 'owner' AND m.org_id = (SELECT org_id FROM apps GROUP BY org_id ORDER BY count(*) DESC LIMIT 1) LIMIT 1" >/dev/null

role() { echo "postgres://$1:$1-local-dev-only@postgres:5432/$DB?sslmode=disable"; }
hardened="--network $NET --read-only --cap-drop ALL --security-opt no-new-privileges:true --cpus 1 --memory 256m"
common="-e APP_ENV=development -e LOG_LEVEL=warn -e DEBUG_CAPTURE=off -e TRUSTED_PROXIES=$SUBNET -e VALKEY_URL=redis://:valkey-local-dev-only@valkey:6379/0
	-e S3_ENDPOINT=http://seaweedfs:8333 -e S3_STAGING_BUCKET=pp-staging -e S3_VERIFIED_BUCKET=pp-verified"
# shellcheck disable=SC2086
docker run -d --name pp-load-delivery $hardened $common -e DATABASE_URL="$(role pp_delivery_api)" \
	-e S3_ACCESS_KEY_ID=pp-delivery-api -e S3_SECRET_ACCESS_KEY=pp-delivery-api-local-dev-only patchpilot/delivery-api:unit >/dev/null
# shellcheck disable=SC2086
docker run -d --name pp-load-customer $hardened $common -e DATABASE_URL="$(role pp_customer_api)" \
	-e S3_ACCESS_KEY_ID=pp-customer-api -e S3_SECRET_ACCESS_KEY=pp-customer-api-local-dev-only \
	-e OIDC_ISSUER_URL=http://keycloak:8080/realms/patchpilot-customer -e OIDC_CLIENT_ID=patchpilot-customer-api \
	-e OIDC_CLIENT_SECRET=patchpilot-customer-api-local-dev-only -e OIDC_REDIRECT_URL=http://127.0.0.1:3000/api/v1/auth/callback \
	-e PUBLIC_ORIGIN=http://127.0.0.1:3000 patchpilot/customer-api:unit >/dev/null

ready() {
	for _ in $(seq 1 30); do
		docker run --rm --network $NET curlimages/curl:8.17.0 -sf -o /dev/null "http://$1/readyz" 2>/dev/null && return 0
		sleep 1
	done
	echo "$1 never became ready"; docker logs "${1%%:*}" | tail -5; exit 1
}
ready pp-load-delivery:8082
ready pp-load-customer:8080

if want delivery; then
before=$($PSQL -d $DB -c "SELECT count(*) FROM device_events")
docker run --rm --network $NET -v "$PWD/tests/load:/scripts:ro" -v "$PWD/bin/load:/load:ro" -v "$PWD/bin/load:/out" -u "$(id -u)" \
	-e DELIVERY_URL=http://pp-load-delivery:8082 -e RATES="${DELIVERY_RATES:-100,200,400}" $K6 run --quiet /scripts/delivery.js || true
echo "device events stored: $(($($PSQL -d $DB -c "SELECT count(*) FROM device_events") - before))"
docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' pp-load-delivery
fi
if want customer; then
docker run --rm --network $NET -v "$PWD/tests/load:/scripts:ro" -v "$PWD/bin/load:/out" -u "$(id -u)" \
	-e CUSTOMER_URL=http://pp-load-customer:8080 -e API_TOKEN="$TOKEN" -e RATES="${CUSTOMER_RATES:-50,100,200}" $K6 run --quiet /scripts/customer.js || true
docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' pp-load-customer
fi

# Monitor ingest flood beside update checks (ADR-0036 §12). In the scratch copy
# only: monitoring on for every live app, and a Business plan for their
# organizations so the daily cap (2,000,000 per app) doesn't refuse the flood.
if want monitor; then
$PSQL -d $DB -c "SELECT coalesce(json_agg(t), '[]') FROM (SELECT a.org_id AS org, a.id AS app, p.platform
	FROM apps a JOIN app_platforms p ON p.org_id = a.org_id AND p.app_id = a.id
	WHERE a.delete_after IS NULL AND p.platform IN ('android', 'ios')) t" >bin/load/monitor-targets.json
$PSQL -d $DB -c "INSERT INTO app_monitoring_settings (org_id, app_id, monitoring)
	SELECT org_id, id, 'on' FROM apps WHERE delete_after IS NULL ON CONFLICT (org_id, app_id) DO UPDATE SET monitoring = 'on'" \
	-c "INSERT INTO subscriptions (org_id, plan_id, status, provider_subscription_id, provider_customer_id, provider_updated_at)
	SELECT o.org_id, (SELECT id FROM plans WHERE code = 'business' ORDER BY version DESC LIMIT 1), 'active',
		'sub_' || substr(md5('load' || o.org_id), 1, 26), 'ctm_' || substr(md5('load' || o.org_id), 1, 26), now()
	FROM (SELECT DISTINCT org_id FROM apps WHERE delete_after IS NULL) o
	ON CONFLICT (org_id) DO UPDATE SET plan_id = excluded.plan_id, status = 'active', past_due_since = NULL" >/dev/null
echo "monitor apps: $(grep -o '"app"' bin/load/monitor-targets.json | wc -l | tr -d ' ')"
# shellcheck disable=SC2086
docker run -d --name pp-load-ingest $hardened -e APP_ENV=development -e LOG_LEVEL=warn -e DEBUG_CAPTURE=off -e TRUSTED_PROXIES=$SUBNET \
	-e VALKEY_URL=redis://:valkey-local-dev-only@valkey:6379/0 -e DATABASE_URL="$(role pp_ingest_api)" \
	-e MONITOR_KEY=monitor-key-local-dev-only-000000000001 patchpilot/ingest-api:unit >/dev/null
ready pp-load-ingest:8084
docker run --rm --network $NET -v "$PWD/tests/load:/scripts:ro" -v "$PWD/bin/load:/load:ro" -v "$PWD/bin/load:/out" -u "$(id -u)" \
	-e DELIVERY_URL=http://pp-load-delivery:8082 -e INGEST_URL=http://pp-load-ingest:8084 -e CHECK_RATE="${CHECK_RATE:-400}" \
	-e FLOOD_RATES="${FLOOD_RATES:-50,200,800}" $K6 run --quiet /scripts/monitor.js || true
echo "monitor rows stored: logs $($PSQL -d $DB -c "SELECT count(*) FROM app_log_records"), errors $($PSQL -d $DB -c "SELECT count(*) FROM app_error_inbox"), sessions $($PSQL -d $DB -c "SELECT count(*) FROM app_sessions")"
echo "bytes per stored log, with indexes: $($PSQL -d $DB -c "SELECT sum(pg_total_relation_size(oid)) / greatest((SELECT count(*) FROM app_log_records), 1)
	FROM pg_class WHERE relkind = 'r' AND relname ~ '^app_log_records_r[0-9]+_[0-9]{8}$'")"
docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' pp-load-delivery pp-load-ingest
echo "restarts: ingest $(docker inspect -f '{{.RestartCount}} oom={{.State.OOMKilled}}' pp-load-ingest)"
fi
echo "restarts: delivery $(docker inspect -f '{{.RestartCount}} oom={{.State.OOMKilled}}' pp-load-delivery), customer $(docker inspect -f '{{.RestartCount}} oom={{.State.OOMKilled}}' pp-load-customer)"
