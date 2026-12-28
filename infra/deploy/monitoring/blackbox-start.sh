#!/bin/sh
# Runs the blackbox exporter. On the local unit, /etc/blackbox/ca.crt is Caddy's
# local CA (PROBE_CA_FILE, make local-ca) and public probes trust it instead of
# the system roots; elsewhere it is empty. Certificate checks always stay on.
set -eu
cp /etc/blackbox/blackbox.yml /run/pp/blackbox.yml
if [ -f /etc/blackbox/ca.crt ] && [ -s /etc/blackbox/ca.crt ]; then
	printf '      tls_config: { ca_file: /etc/blackbox/ca.crt }\n' >>/run/pp/blackbox.yml
fi
exec /bin/blackbox_exporter --config.file=/run/pp/blackbox.yml --web.listen-address=:9115
