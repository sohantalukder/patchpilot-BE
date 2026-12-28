#!/bin/sh
# Renders prometheus.yml.tmpl with the unit's domain and HTTPS port, then runs Prometheus.
set -eu
sed -e "s/__DOMAIN__/${DOMAIN:?}/g" -e "s/__HTTPS_PORT__/${HTTPS_PORT:?}/g" \
	/etc/prometheus/prometheus.yml.tmpl >/run/pp/prometheus.yml
exec /bin/prometheus --config.file=/run/pp/prometheus.yml --storage.tsdb.path=/prometheus \
	--storage.tsdb.retention.time=15d --storage.tsdb.retention.size=2GB --web.listen-address=:9090
