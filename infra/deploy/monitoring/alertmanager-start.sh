#!/bin/sh
# Writes Alertmanager's config from the env file, then runs it. Every alert goes
# to ALERT_SLACK_WEBHOOK_URL (any Slack-compatible incoming webhook) when set;
# the always-firing Watchdog alert goes to ALERT_HEARTBEAT_URL (an external
# heartbeat monitor, docs/ops/monitoring.md) every minute when set. Without
# them, alerts are only visible in Alertmanager. Both go out through the
# egress proxy, so their hosts must be on the allowlist.
set -eu
umask 077
c=/run/pp/alertmanager.yml
alerts=none heartbeat=none
if [ -n "${ALERT_SLACK_WEBHOOK_URL:-}" ]; then
	printf %s "$ALERT_SLACK_WEBHOOK_URL" >/run/pp/slack-url
	alerts=slack
fi
if [ -n "${ALERT_HEARTBEAT_URL:-}" ]; then
	printf %s "$ALERT_HEARTBEAT_URL" >/run/pp/heartbeat-url
	heartbeat=heartbeat
fi
cat >$c <<YAML
route:
  receiver: $alerts
  group_by: [alertname, service, instance]
  group_wait: 30s
  group_interval: 5m
  repeat_interval: 4h
  routes:
    - matchers: ['alertname="Watchdog"']
      receiver: $heartbeat
      group_wait: 0s
      group_interval: 1m
      repeat_interval: 1m
receivers:
  - name: none
YAML
if [ "$alerts" = slack ]; then
	cat >>$c <<'YAML'
  - name: slack
    slack_configs:
      - api_url_file: /run/pp/slack-url
        send_resolved: true
        title: '{{ if eq .Status "firing" }}[{{ .CommonLabels.severity }}] {{ end }}{{ .CommonLabels.alertname }}'
        text: '{{ range .Alerts }}{{ .Annotations.summary }} ({{ .Annotations.runbook }}){{ "\n" }}{{ end }}'
        http_config: { proxy_url: "http://egress:3128" }
YAML
fi
if [ "$heartbeat" = heartbeat ]; then
	cat >>$c <<'YAML'
  - name: heartbeat
    webhook_configs:
      - url_file: /run/pp/heartbeat-url
        send_resolved: false
        http_config: { proxy_url: "http://egress:3128" }
YAML
fi
exec /bin/alertmanager --config.file=$c --storage.path=/alertmanager --web.listen-address=:9093 --cluster.listen-address=
