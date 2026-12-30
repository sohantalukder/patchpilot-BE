#!/bin/sh
# Live checks for a running local unit (make deploy-up, then make local-ca): staff
# ingress (ADR-0011), outbound egress (ADR-0024) and monitoring. Expects the ports
# and the ops password in local.env. Exit 1 on any failure.
set -u
P=patchpilot-unit
CURL=curlimages/curl:8.17.0@sha256:935d9100e9ba842cdb060de42472c7ca90cfe9a7c96e4dacb55e79e560b3ff40
fails=0

# expect <want> <label> <curl args...>: want is an HTTP status, or 000 for "no answer".
expect() {
	want=$1 label=$2; shift 2
	got=$(curl -sk -o /dev/null -w '%{http_code}' --max-time 8 "$@" 2>/dev/null)
	report "$want" "${got:-000}" "$label"
}

# from <service> <want> <label> <curl args...>: from inside the service's network namespace.
# want is <HTTP status>/<proxy CONNECT status>: 000/403 means the proxy refused the tunnel,
# 000/000 means no connection at all.
from() {
	svc=$1 want=$2 label=$3; shift 3
	got=$(docker run --rm --network "container:$P-$svc-1" "$CURL" -s -o /dev/null -w '%{http_code}/%{http_connect}' --max-time 8 "$@" 2>/dev/null)
	report "$want" "$got" "$svc: $label"
}

report() {
	if [ "$1" = "$2" ]; then echo "ok   $3 ($2)"; else echo "FAIL $3 (want $1, got $2)"; fails=$((fails + 1)); fi
}

R="--resolve admin.localhost:8443:127.0.0.1 --resolve admin.localhost:8444:127.0.0.1 --resolve api.localhost:8443:127.0.0.1 --resolve app.localhost:8443:127.0.0.1 --resolve updates.localhost:8443:127.0.0.1 --resolve ingest.localhost:8443:127.0.0.1 --resolve prometheus.localhost:8443:127.0.0.1 --resolve prometheus.localhost:8444:127.0.0.1 --resolve alerts.localhost:8444:127.0.0.1"
RPC="-X POST -H Content-Type:application/json -H Connect-Protocol-Version:1 -d {}"

echo "# staff ingress"
expect 000 "admin. on the public HTTPS port is dropped" $R https://admin.localhost:8443/
expect 000 "admin. on the public HTTP port is dropped, no redirect" -H Host:admin.localhost http://127.0.0.1:8880/
expect 200 "admin. on the staff port serves the staff app" $R https://admin.localhost:8444/
expect 401 "staff GetMe on the staff port needs a session" $R $RPC -H Origin:https://admin.localhost:8444 https://admin.localhost:8444/api/admin.v1.Session/GetMe
expect 404 "admin RPC on api." $R $RPC https://api.localhost:8443/admin.v1.Session/GetMe
expect 404 "admin RPC through app." $R $RPC https://app.localhost:8443/api/admin.v1.Session/GetMe
expect 404 "admin RPC on updates." $R $RPC https://updates.localhost:8443/admin.v1.Session/GetMe
expect 404 "admin RPC on ingest." $R $RPC https://ingest.localhost:8443/admin.v1.Session/GetMe
expect 404 "health probe on the staff port" $R https://admin.localhost:8444/healthz
for s in admin-api admin-web customer-api delivery-api ingest-api worker egress postgres valkey public-web customer-web prometheus alertmanager blackbox node-exporter; do
	report "" "$(docker port $P-$s-1 2>/dev/null)" "$s publishes no port"
done
case "$(docker port $P-edge-1 8444)" in 127.0.0.1:*) report x x "staff port bound to loopback" ;; *) report loopback other "staff port bound to loopback" ;; esac

echo "# edge"
expect 000 "plain HTTP to api. is dropped, no redirect" -H Host:api.localhost http://127.0.0.1:8880/v1/organizations
expect 000 "plain HTTP to updates. is dropped, no redirect" -H Host:updates.localhost http://127.0.0.1:8880/v1/check
expect 000 "plain HTTP to ingest. is dropped, no redirect" -H Host:ingest.localhost http://127.0.0.1:8880/v1/monitor/config
expect 404 "health probe on ingest." $R https://ingest.localhost:8443/readyz
expect 404 "customer API paths on ingest." $R https://ingest.localhost:8443/v1/organizations
# An app ID nobody has: paused, no token (ADR-0036), answered through the edge.
paused=$(curl -sk --max-time 8 $R -H Content-Type:application/json -d '{"protocol":1,"organizationId":"00000000-0000-7000-8000-000000000001","appId":"00000000-0000-7000-8000-000000000002","platform":"android","installationId":"deploy-check-0000","sdk":{"name":"android","version":"0.0.0"},"appVersion":"1.0.0","appBuild":"1","osVersion":"15"}' https://ingest.localhost:8443/v1/monitor/config | grep -o '"monitoring":"[a-z]*"')
report '"monitoring":"paused"' "$paused" "ingest. answers a config call for an unknown app with paused"
expect 308 "plain HTTP to app. redirects to HTTPS" -H Host:app.localhost http://127.0.0.1:8880/
expect 405 "TRACE on app." $R -X TRACE https://app.localhost:8443/
expect 405 "TRACE on api." $R -X TRACE https://api.localhost:8443/v1/organizations
expect 000 "TLS 1.1 refused" $R --tls-max 1.1 https://api.localhost:8443/openapi.yaml
smuggle=$(printf 'POST /v1/client-errors HTTP/1.1\r\nHost: api.localhost\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n0\r\n\r\n' |
	openssl s_client -quiet -connect 127.0.0.1:8443 -servername api.localhost -alpn http/1.1 2>/dev/null | head -1 | cut -d' ' -f2)
report 400 "${smuggle:-000}" "request with both Transfer-Encoding and Content-Length"
hsts=$(curl -sk -D - -o /dev/null --max-time 8 $R https://api.localhost:8443/openapi.yaml | tr -d '\r' | grep -i '^strict-transport-security:' | cut -d' ' -f2-)
report "max-age=63072000; includeSubDomains" "$hsts" "api. sends HSTS"
listing=$(curl -sk --max-time 8 $R https://app.localhost:8443/_next/static/ | grep -ci 'index of')
report 0 "$listing" "no directory listing under /_next/static/"

echo "# monitoring"
OPS="-u ops:ops-local-dev-only"
expect 000 "prometheus. on the public HTTPS port is dropped" $R $OPS https://prometheus.localhost:8443/
expect 401 "prometheus. on the staff port needs the ops password" $R https://prometheus.localhost:8444/-/ready
expect 401 "alerts. on the staff port needs the ops password" $R https://alerts.localhost:8444/-/ready
expect 200 "prometheus. with the ops password" $R $OPS https://prometheus.localhost:8444/-/ready
expect 200 "alerts. with the ops password" $R $OPS https://alerts.localhost:8444/-/ready
expect 404 "no /metrics on api." $R https://api.localhost:8443/metrics
expect 404 "no /metrics on updates." $R https://updates.localhost:8443/metrics
expect 404 "no /metrics on ingest." $R https://ingest.localhost:8443/metrics
expect 404 "no /metrics through app." $R https://app.localhost:8443/api/metrics
from public-web 000/000 "cannot reach Prometheus" http://prometheus:9090/-/ready
# Every scrape target and probe is up (needs one scrape interval after start).
down=$(curl -sk $R $OPS --max-time 8 https://prometheus.localhost:8444/api/v1/query --data-urlencode 'query=up == 0 or probe_success == 0' |
	grep -o '"instance":"[^"]*"' | cut -d'"' -f4 | tr '\n' ' ')
report "" "$down" "every target scraped and every probe succeeds"
targets=$(curl -sk $R $OPS --max-time 8 https://prometheus.localhost:8444/api/v1/query --data-urlencode 'query=count(up)' | grep -o '"[0-9]*"]' | tr -dc 0-9)
report 16 "$targets" "targets: 5 services, node, 5 readiness and 5 public probes"
rules=$(curl -sk $R $OPS --max-time 8 https://prometheus.localhost:8444/api/v1/rules | grep -o '"type":"alerting"' | wc -l | tr -d ' ')
report 15 "$rules" "alert rules loaded"
watchdog=$(curl -sk $R $OPS --max-time 8 https://alerts.localhost:8444/api/v2/alerts | grep -c '"alertname":"Watchdog"')
report 1 "$watchdog" "Alertmanager receives the Watchdog alert from Prometheus"

echo "# egress"
for s in customer-api admin-api delivery-api ingest-api worker public-web customer-web admin-web; do
	from $s 000/000 "no direct route out" https://api.paddle.com
done
from delivery-api 000/000 "no route to a literal address" https://1.1.1.1
from delivery-api 000/000 "cannot reach the proxy" -x http://egress:3128 https://sandbox-api.paddle.com
from ingest-api 000/000 "cannot reach the proxy" -x http://egress:3128 https://sandbox-api.paddle.com
from public-web 000/000 "cannot reach the proxy" -x http://egress:3128 https://sandbox-api.paddle.com
from customer-api 200/200 "proxy allows sandbox-api.paddle.com" -x http://egress:3128 https://sandbox-api.paddle.com
from customer-api 200/200 "proxy allows api.paddle.com" -x http://egress:3128 https://api.paddle.com
from worker 200/200 "proxy allows sandbox-api.paddle.com" -x http://egress:3128 https://sandbox-api.paddle.com
from customer-api 000/403 "proxy refuses a host off the allowlist" -x http://egress:3128 https://example.com
from customer-api 000/403 "proxy refuses a literal address, even an allowed host's" -x http://egress:3128 "https://$(dig +short api.paddle.com | tail -1)"
from customer-api 403/000 "proxy refuses plain HTTP" -x http://egress:3128 http://api.paddle.com
from customer-api 000/403 "proxy refuses port 465 to a host off the allowlist" -x http://egress:3128 https://example.com:465
from worker 000/403 "webhook port refuses port 465" -x http://egress:3129 https://example.com:465
from worker 200/200 "webhook port allows a public HTTPS host" -x http://egress:3129 https://example.com
from customer-api 000/403 "webhook port refuses services other than the worker" -x http://egress:3129 https://example.com
from worker 403/000 "webhook port refuses plain HTTP" -x http://egress:3129 http://example.com
from worker 000/403 "webhook port refuses cloud metadata" -x http://egress:3129 https://169.254.169.254
from worker 000/403 "webhook port refuses a private address" -x http://egress:3129 https://10.1.2.3
from worker 000/403 "webhook port refuses a name that resolves to loopback" -x http://egress:3129 https://localtest.me
from worker 000/403 "webhook port refuses services inside the unit" -x http://egress:3129 https://postgres:5432

echo "$fails failed"
[ "$fails" -eq 0 ]
