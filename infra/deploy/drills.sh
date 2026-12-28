#!/bin/sh
# Outage drills for a running local unit (P12 slice 4, docs/ops/drills.md):
# Postgres, Valkey, the egress proxy and the object store down, the worker
# killed mid-job, and the ops log retention job. Each drill breaks one thing,
# checks what devices and the APIs see and which alert fires, restores it and
# times the recovery. Run from the repository root after make deploy-up and
# make local-ca: sh infra/deploy/drills.sh [postgres valkey egress storage worker],
# all of them by default. Exit 1 on any failure. All of them take about 15 minutes.
set -u
P=patchpilot-unit
U="docker compose -f infra/deploy/compose.yaml --env-file ${DEPLOY_ENV:-infra/deploy/local.env}"
CURL=curlimages/curl:8.17.0@sha256:935d9100e9ba842cdb060de42472c7ca90cfe9a7c96e4dacb55e79e560b3ff40
R="--resolve updates.localhost:8443:127.0.0.1 --resolve api.localhost:8443:127.0.0.1 --resolve prometheus.localhost:8444:127.0.0.1"
OPS="-u ops:ops-local-dev-only"
fails=0

report() {
	if [ "$1" = "$2" ]; then echo "ok   $3 ($2)"; else echo "FAIL $3 (want $1, got $2)"; fails=$((fails + 1)); fi
}

now() { date +%s; }

# A device's update check for a random installation; the unit's database
# answers it (no update for an unknown app), so it needs Postgres.
check() {
	body=$(printf '{"protocol":1,"organizationId":"%s","appId":"%s","platform":"android","runtimeId":"%s","channel":"production","installationId":"drill-%s","generation":0,"rootVersion":0}' \
		0190a000-0000-7000-8000-000000000001 0190a000-0000-7000-8000-000000000002 0190a000-0000-7000-8000-000000000003 "$(now)$$")
	curl -sk -o /dev/null -w '%{http_code}' --max-time 8 $R -H 'Content-Type: application/json' -d "$body" https://updates.localhost:8443/v1/check
}

# A rate-limited customer API route that needs no session.
client_error() {
	curl -sk -o /dev/null -w '%{http_code}' --max-time 8 $R -H 'Content-Type: application/json' -H 'Origin: https://app.localhost:8443' \
		-d '{"app":"customer","source":"browser","message":"outage drill","url":"/"}' https://api.localhost:8443/v1/client-errors
}

prom() {
	curl -sk $R $OPS --max-time 8 https://prometheus.localhost:8444/api/v1/query --data-urlencode "query=$1" |
		sed -n 's/.*"value":\[[^,]*,"\([^"]*\)"\].*/\1/p'
}

# alert <name>: firing, pending or inactive, as Prometheus sees it.
alert() {
	for state in firing pending; do
		q="ALERTS{alertname=\"$1\",alertstate=\"$state\"}"
		v=$(prom "$q")
		if [ -n "$v" ]; then
			echo $state
			return
		fi
	done
	echo inactive
}

# until_ok <timeout s> <want> <label> <command...>: waits until the command
# prints want, then reports how long it took.
until_ok() {
	limit=$1 want=$2 label=$3; shift 3
	start=$(now)
	got=$("$@")
	while [ "$got" != "$want" ] && [ $(($(now) - start)) -lt "$limit" ]; do
		sleep 3
		got=$("$@")
	done
	report "$want" "$got" "$label, after $(($(now) - start)) s"
}

sql() { $U exec -T postgres psql -U postgres -d patchpilot -v ON_ERROR_STOP=1 -qAtc "$1"; }

ready_all() { prom 'min(probe_success{job="ready"})'; }

# The local unit always has these: Caddy's local certificates live 12 hours,
# and it has no backup bucket.
quiet() {
	n=$(prom 'count(ALERTS{alertname!~"Watchdog|CertificateExpiresSoon|BackupMissing"})')
	echo "${n:-0}"
}

baseline() {
echo "# baseline"
report 200 "$(check)" "device check"
until_ok 90 1 "every API ready" ready_all
until_ok 600 0 "no alert pending or firing" quiet
}

postgres() {
echo "# Postgres down"
$U stop postgres >/dev/null 2>&1
until_ok 30 503 "device check answers 503 (keep the current bundle)" check
until_ok 240 firing "ServiceNotReady alert" alert ServiceNotReady
t=$(now)
$U start postgres >/dev/null 2>&1
until_ok 90 200 "device check recovers without restarting the APIs" check
echo "     Postgres back to checks served: $(($(now) - t)) s"
until_ok 120 1 "every API ready again" ready_all
until_ok 180 inactive "ServiceNotReady resolves" alert ServiceNotReady
}

valkey() {
echo "# Valkey down"
before=$(prom 'sum(patchpilot_ratelimit_fallback_total)')
$U stop valkey >/dev/null 2>&1
report 200 "$(check)" "device check still answered (per-process limits)"
report 503 "$(client_error)" "customer API refuses rate-limited calls (fails closed)"
fell() { v=$(prom 'sum(patchpilot_ratelimit_fallback_total)'); [ "${v:-0}" -gt "${before:-0}" ] && echo yes || echo no; }
until_ok 60 yes "fallback counted in metrics" fell
until_ok 120 firing "RateLimiterFallback alert" alert RateLimiterFallback
$U start valkey >/dev/null 2>&1
until_ok 60 202 "customer API rate limits work again" client_error
report 200 "$(check)" "device check"
until_ok 600 inactive "RateLimiterFallback resolves" alert RateLimiterFallback
}

egress() {
echo "# egress proxy down"
$U stop egress >/dev/null 2>&1
got=$(docker run --rm --network "container:$P-customer-api-1" "$CURL" -s -o /dev/null -w '%{http_code}/%{http_connect}' --max-time 8 -x http://egress:3128 https://api.paddle.com 2>/dev/null)
report 000/000 "${got:-000/000}" "customer-api: outbound calls fail fast"
report 200 "$(check)" "device check unaffected"
until_ok 60 1 "every API stays ready" ready_all
$U start egress >/dev/null 2>&1
got=$(docker run --rm --network "container:$P-customer-api-1" "$CURL" -s -o /dev/null -w '%{http_code}/%{http_connect}' --max-time 8 -x http://egress:3128 https://api.paddle.com 2>/dev/null)
report 200/200 "$got" "customer-api: outbound calls work again"
}

storage() {
echo "# object store unreachable"
# The local unit's S3_ENDPOINT never resolves, so this state is permanent here.
report 200 "$(check)" "device check does not need the object store"
report 1 "$(ready_all)" "readiness does not depend on the object store"
}

worker() {
echo "# worker killed mid-job, and retention"
# A job left running by a worker that died, two hours ago, and log rows on both
# sides of the retention limits (14 days for logs, 90 for crashes).
sql "INSERT INTO river.river_job (state, attempt, max_attempts, attempted_at, scheduled_at, args, kind, queue, attempted_by)
	VALUES ('running', 1, 5, now() - interval '2 hours', now() - interval '2 hours', '{}', 'ops_retention', 'default', '{drill-dead-worker}') RETURNING id" >bin/drill-job-id
sql "INSERT INTO ops.request_logs (occurred_at, service, request_id, method, path, status, duration_ms) VALUES
	(now() - interval '15 days', 'drill', 'drill-old', 'GET', '/drill', 200, 1), (now() - interval '13 days', 'drill', 'drill-new', 'GET', '/drill', 200, 1);
	INSERT INTO ops.app_logs (occurred_at, service, level, message) VALUES (now() - interval '15 days', 'drill', 'INFO', 'drill-old'), (now() - interval '1 day', 'drill', 'INFO', 'drill-new');
	INSERT INTO ops.crashes (occurred_at, source, service, message, fingerprint) VALUES
	(now() - interval '91 days', 'worker', 'drill', 'drill-old', '00000000000d0111'), (now() - interval '89 days', 'worker', 'drill', 'drill-new', '00000000000d0111')" >/dev/null
restarts=$(docker inspect -f '{{.RestartCount}}' $P-worker-1)
docker run --rm --pid=host alpine:3 kill -9 "$(docker inspect -f '{{.State.Pid}}' $P-worker-1)"
worker_back() { [ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' $P-worker-1)" = "true $((restarts + 1))" ] && echo yes || echo no; }
until_ok 30 yes "Docker restarts the killed worker" worker_back
stuck() { sql "SELECT state FROM river.river_job WHERE id = $(cat bin/drill-job-id)"; }
until_ok 150 completed "the dead worker's job is rescued and finished" stuck
kept() { sql "SELECT (SELECT count(*) FROM ops.request_logs WHERE service = 'drill') || '/' || (SELECT count(*) FROM ops.app_logs WHERE service = 'drill') || '/' || (SELECT count(*) FROM ops.crashes WHERE service = 'drill')"; }
until_ok 60 1/1/1 "retention deleted only the expired logs and crashes" kept
sql "DELETE FROM ops.request_logs WHERE service = 'drill'; DELETE FROM ops.app_logs WHERE service = 'drill'; DELETE FROM ops.crashes WHERE service = 'drill'" >/dev/null
rm -f bin/drill-job-id
}

baseline
for d in "${@:-postgres valkey egress storage worker}"; do
	for one in $d; do
		case $one in
		postgres | valkey | egress | storage | worker) $one ;;
		*) echo "unknown drill: $one"; exit 2 ;;
		esac
	done
done

echo "$fails failed"
[ "$fails" -eq 0 ]
