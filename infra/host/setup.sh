#!/bin/bash
# Prepares a fresh Ubuntu 24.04 or 26.04 LTS VM for the single-unit stack
# (ADR-0011, docs/ops/host-setup.md): Docker Engine and the compose plugin from
# Docker's apt repo, a deploy user with SSH key login only, sshd hardening, UFW
# with only 22, 80 and 443 open, unattended security upgrades with a reboot at a
# fixed time, the nightly backup timer (ADR-0032), the daily monitoring
# partitions timer (ADR-0036), log size caps, and UTC time
# with NTP. Ends with a self-check. Running it again is safe. It holds no secret.
#
# Environment:
#   DEPLOY_SSH_KEY  required: the deploy user's SSH public key(s), one per line.
#                   This file becomes the whole authorized_keys.
#   PATCHPILOT_DIR  required: absolute path of the patchpilot-BE checkout.
#   DEPLOY_ENV      required: absolute path of the production env file.
#   ADMIN_SSH_FROM  optional: CIDR allowed to reach SSH (default: anywhere).
#   BACKUP_TIME     optional: UTC time of the nightly backup (default 03:00).
#   REBOOT_TIME     optional: UTC time of reboots that updates need (default 05:00).
#   DRY_RUN=1       print what it would do and change nothing.
#
# By hand, as root (after this, SSH accepts only the deploy user):
#   DEPLOY_SSH_KEY="$(cat deploy.pub)" PATCHPILOT_DIR=/srv/patchpilot/patchpilot-BE \
#     DEPLOY_ENV=/srv/patchpilot/production.env bash setup.sh
#   bash setup.sh --check    self-check only; reads the paths from the backup unit
#
# As cloud-init user-data: either this file with the three variables exported
# right after the first line, or a #cloud-config that puts this file in place
# with write_files and runs it from runcmd. docs/ops/host-setup.md has both.
set -euo pipefail

DEPLOY_USER=deploy
UNIT_DIR=/etc/systemd/system
SSH_DROPIN=/etc/ssh/sshd_config.d/00-patchpilot.conf
SUDOERS=/etc/sudoers.d/90-patchpilot-deploy
# Docker's release signing key (https://docs.docker.com/engine/install/ubuntu/).
DOCKER_KEY_FPR=9DC858229FC7DD38854AE2D88D81803C0EBFCD88
DRY_RUN=${DRY_RUN:-0}
CHANGED=0

die() { echo "setup.sh: $*" >&2; exit 2; }

run() {
	if [ "$DRY_RUN" = 1 ]; then echo "+ $*"; else "$@"; fi
}

# put <path> <mode> [owner]: write stdin to path if it differs; sets CHANGED=1 when it does.
put() {
	local path=$1 mode=$2 owner=${3:-root:root} new
	new=$(cat)
	if [ "$DRY_RUN" = 1 ]; then
		echo "+ write $path ($mode $owner)"
		printf '%s\n' "$new" | sed 's/^/|   /'
		return 0
	fi
	if [ -f "$path" ] && [ "$(cat "$path")" = "$new" ] && [ "$(stat -c '%a %U:%G' "$path")" = "${mode#0} $owner" ]; then
		return 0
	fi
	install -d "$(dirname "$path")"
	printf '%s\n' "$new" >"$path.new"
	chmod "$mode" "$path.new"
	chown "$owner" "$path.new"
	mv "$path.new" "$path"
	CHANGED=1
}

# Self-check. Each line is ok, FAIL or skip; any FAIL makes the exit status 1.
fails=0
report() {
	local label=$1; shift
	if "$@" >/dev/null 2>&1; then echo "ok   $label"; else echo "FAIL $label"; fails=$((fails + 1)); fi
}

ufw_ok() {
	local s
	s=$(ufw status verbose) || return 1
	grep -q '^Status: active' <<<"$s" && grep -q 'deny (incoming)' <<<"$s" || return 1
	grep -qE '^22/tcp +ALLOW IN' <<<"$s" && grep -qE '^80/tcp +ALLOW IN' <<<"$s" && grep -qE '^443/tcp +ALLOW IN' <<<"$s" || return 1
	! grep 'ALLOW IN' <<<"$s" | grep -vE '^(22|80|443)/tcp( \(v6\))? +ALLOW IN' >/dev/null
}

sshd_valid() { install -d -m 0755 /run/sshd && sshd -t; }

sshd_effective() {
	local t want
	t=$(sshd -T) || return 1
	for want in 'permitrootlogin no' 'passwordauthentication no' 'kbdinteractiveauthentication no' \
		'pubkeyauthentication yes' "allowusers $DEPLOY_USER" 'maxauthtries 3'; do
		grep -qx "$want" <<<"$t" || return 1
	done
}

deploy_user_ok() {
	local home
	home=$(getent passwd "$DEPLOY_USER" | cut -d: -f6) || return 1
	grep -qw docker <<<"$(id -nG "$DEPLOY_USER")" && [ -s "$home/.ssh/authorized_keys" ]
}

docker_ok() { systemctl is-active --quiet docker && docker compose version; }

timer_ok() { systemctl is-enabled --quiet "$1" && systemctl is-active --quiet "$1"; }

upgrades_ok() {
	local U='' R=''
	eval "$(apt-config shell U APT::Periodic::Unattended-Upgrade R Unattended-Upgrade::Automatic-Reboot)"
	[ "$U" = 1 ] && [ "$R" = true ] && systemctl is-enabled --quiet apt-daily-upgrade.timer
}

time_ok() {
	[ "$(timedatectl show -p NTP --value)" = yes ] && [[ $(timedatectl show -p Timezone --value) =~ ^(Etc/)?UTC$ ]]
}

# Docker writes its own iptables rules for published ports, ahead of UFW. So the
# firewall does not cover them: only the edge may publish, and beyond loopback
# only on 80 and 443.
published_ok() {
	local ports
	ports=$(docker ps --format '{{.Ports}}') || return 1
	! tr ',' '\n' <<<"$ports" | grep -oE '[^ ]+:[0-9]+->' |
		grep -vE '^(127\.[0-9.]+|\[::1\]):' | grep -vE ':(80|443)->$' >/dev/null
}

admin_publish_loopback() {
	local v
	v=$(sed -n 's/^ADMIN_PUBLISH=//p' "$DEPLOY_ENV" | tail -1 | tr -d "\"'")
	[[ $v =~ ^127\.0\.0\.1:[0-9]+$ ]]
}

env_private() { [[ $(stat -c '%U %a' "$DEPLOY_ENV") =~ ^$DEPLOY_USER\ [46]00$ ]]; }

self_check() {
	echo "# self-check"
	report "ufw active, incoming denied, only 22, 80 and 443 allowed" ufw_ok
	report "sshd -t accepts the config" sshd_valid
	report "sshd: no root, no passwords, no keyboard-interactive, AllowUsers $DEPLOY_USER, MaxAuthTries 3" sshd_effective
	report "$DEPLOY_USER is in the docker group and has an authorized key" deploy_user_ok
	report "docker is running and has the compose plugin" docker_ok
	report "patchpilot-backup.timer is enabled and active" timer_ok patchpilot-backup.timer
	report "patchpilot-partitions.timer is enabled and active" timer_ok patchpilot-partitions.timer
	report "unattended security upgrades on, with automatic reboot" upgrades_ok
	report "clock is UTC and NTP is on" time_ok
	report "Docker publishes nothing beyond loopback except 80 and 443 ($(docker ps -q 2>/dev/null | wc -l | tr -d ' ') containers running)" published_ok
	if [ -f "${DEPLOY_ENV:-}" ]; then
		report "ADMIN_PUBLISH in $DEPLOY_ENV is on 127.0.0.1" admin_publish_loopback
		report "$DEPLOY_ENV is owned by $DEPLOY_USER and readable by it only" env_private
	else
		echo "skip env file ${DEPLOY_ENV:-(unknown)} does not exist yet"
	fi
	if [ -f "${PATCHPILOT_DIR:-}/Makefile" ]; then
		echo "ok   checkout found at $PATCHPILOT_DIR"
	else
		echo "skip no checkout at ${PATCHPILOT_DIR:-(unknown)} yet; the backup and partitions timers fail until it exists"
	fi
	echo "$fails failed"
	[ "$fails" -eq 0 ]
}

case "${1:-}" in
"") ;;
--check)
	[ "$(id -u)" = 0 ] || die "--check needs root (ufw and sshd -T)"
	unit=$UNIT_DIR/patchpilot-backup.service
	PATCHPILOT_DIR=${PATCHPILOT_DIR:-$(sed -n 's/^WorkingDirectory=//p' "$unit" 2>/dev/null)}
	DEPLOY_ENV=${DEPLOY_ENV:-$(sed -n 's/^ExecStart=.* DEPLOY_ENV=//p' "$unit" 2>/dev/null)}
	self_check
	exit
	;;
*) die "usage: setup.sh [--check]" ;;
esac

# Inputs.
[ -n "${DEPLOY_SSH_KEY:-}" ] || die "DEPLOY_SSH_KEY is required: the deploy user's SSH public key. Password login is turned off, so without a key nobody could sign in."
[ -n "${PATCHPILOT_DIR:-}" ] || die "PATCHPILOT_DIR is required: absolute path of the patchpilot-BE checkout (it may not exist yet)."
[ -n "${DEPLOY_ENV:-}" ] || die "DEPLOY_ENV is required: absolute path of the production env file (it may not exist yet)."
key_re='^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) [A-Za-z0-9+/]+={0,3}( .*)?$'
keys=0
while IFS= read -r line; do
	[ -n "$line" ] || continue
	[[ $line =~ $key_re ]] || die "DEPLOY_SSH_KEY has a line that is not an SSH public key: ${line:0:30}..."
	keys=$((keys + 1))
done <<<"$DEPLOY_SSH_KEY"
[ "$keys" -gt 0 ] || die "DEPLOY_SSH_KEY has no key in it."
for p in "$PATCHPILOT_DIR" "$DEPLOY_ENV"; do
	[[ $p == /* && $p != *[[:space:]]* ]] || die "PATCHPILOT_DIR and DEPLOY_ENV must be absolute paths without spaces: $p"
done
ADMIN_SSH_FROM=${ADMIN_SSH_FROM:-}
[ -z "$ADMIN_SSH_FROM" ] || [[ $ADMIN_SSH_FROM =~ ^[0-9a-fA-F:.]+/[0-9]{1,3}$ ]] || die "ADMIN_SSH_FROM must be a CIDR such as 203.0.113.7/32: $ADMIN_SSH_FROM"
BACKUP_TIME=${BACKUP_TIME:-03:00}
REBOOT_TIME=${REBOOT_TIME:-05:00}
for t in "$BACKUP_TIME" "$REBOOT_TIME"; do
	[[ $t =~ ^([01][0-9]|2[0-3]):[0-5][0-9]$ ]] || die "BACKUP_TIME and REBOOT_TIME must be HH:MM: $t"
done
[ "$DRY_RUN" = 1 ] || [ "$(id -u)" = 0 ] || die "run as root (or with DRY_RUN=1)"
# shellcheck source=/dev/null
. /etc/os-release
[ "${ID:-}" = ubuntu ] || die "needs Ubuntu, found ${ID:-unknown}"
case "${VERSION_ID:-}" in 24.04 | 26.04) ;; *) die "needs Ubuntu 24.04 or 26.04 LTS, found ${VERSION_ID:-unknown}" ;; esac
CODENAME=${UBUNTU_CODENAME:-$VERSION_CODENAME}
ARCH=$(dpkg --print-architecture)
[ "$DRY_RUN" = 1 ] && echo "# dry run on Ubuntu $VERSION_ID ($CODENAME, $ARCH): nothing below is changed"

export DEBIAN_FRONTEND=noninteractive
APT_INSTALL=(apt-get install -y -q --no-upgrade -o Dpkg::Options::=--force-confold)

echo "# base packages"
run apt-get update -q
run "${APT_INSTALL[@]}" ca-certificates curl gnupg git make ufw unattended-upgrades

echo "# Docker from Docker's apt repo, signed, for $CODENAME"
if [ "$DRY_RUN" = 1 ]; then
	echo "+ fetch https://download.docker.com/linux/ubuntu/gpg to /etc/apt/keyrings/docker.asc, refuse unless its fingerprint is $DOCKER_KEY_FPR"
else
	install -d -m 0755 /etc/apt/keyrings
	curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc.new
	gnupg_home=$(mktemp -d)
	if ! grep -qE "^fpr:+$DOCKER_KEY_FPR:" <<<"$(GNUPGHOME=$gnupg_home gpg --show-keys --with-colons /etc/apt/keyrings/docker.asc.new 2>/dev/null)"; then
		rm -rf /etc/apt/keyrings/docker.asc.new "$gnupg_home"
		die "Docker's apt key does not have the fingerprint $DOCKER_KEY_FPR; not trusting it"
	fi
	rm -rf "$gnupg_home"
	chmod 0644 /etc/apt/keyrings/docker.asc.new
	mv /etc/apt/keyrings/docker.asc.new /etc/apt/keyrings/docker.asc
fi
put /etc/apt/sources.list.d/docker.sources 0644 <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $CODENAME
Components: stable
Architectures: $ARCH
Signed-By: /etc/apt/keyrings/docker.asc
EOF
run apt-get update -q
run "${APT_INSTALL[@]}" docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
CHANGED=0
put /etc/docker/daemon.json 0644 <<'EOF'
{
  "log-driver": "json-file",
  "log-opts": { "max-size": "10m", "max-file": "5" }
}
EOF
run systemctl enable --now docker
if [ "$CHANGED" = 1 ]; then run systemctl restart docker; fi

echo "# clock"
run timedatectl set-timezone Etc/UTC
run timedatectl set-ntp true

echo "# deploy user"
if ! id "$DEPLOY_USER" >/dev/null 2>&1; then
	run useradd --create-home --shell /bin/bash --user-group "$DEPLOY_USER"
fi
# The docker group can already act as root on this host.
run usermod -aG docker "$DEPLOY_USER"
run usermod -L "$DEPLOY_USER"
home=$(getent passwd "$DEPLOY_USER" | cut -d: -f6 || true)
home=${home:-/home/$DEPLOY_USER}
run install -d -m 0700 -o "$DEPLOY_USER" -g "$DEPLOY_USER" "$home/.ssh"
put "$home/.ssh/authorized_keys" 0600 "$DEPLOY_USER:$DEPLOY_USER" <<<"$DEPLOY_SSH_KEY"
# Password login is off, so sudo can't ask for one. It adds no power the docker
# group lacks, and each use is logged.
put "$SUDOERS" 0440 <<EOF
$DEPLOY_USER ALL=(ALL) NOPASSWD:ALL
EOF
if [ "$DRY_RUN" != 1 ] && ! visudo -cqf "$SUDOERS"; then
	rm -f "$SUDOERS"
	die "visudo refused $SUDOERS; removed it"
fi
parent=$(dirname "$PATCHPILOT_DIR")
[ -d "$parent" ] || run install -d -m 0750 -o "$DEPLOY_USER" -g "$DEPLOY_USER" "$parent"

echo "# sshd"
CHANGED=0
put "$SSH_DROPIN" 0644 <<EOF
# infra/host/setup.sh. sshd keeps the first value it reads for each keyword, and
# this file sorts before the others in sshd_config.d (cloud-init's included).
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
AuthenticationMethods publickey
AllowUsers $DEPLOY_USER
MaxAuthTries 3
X11Forwarding no
AllowAgentForwarding no
AllowTcpForwarding local
EOF
if [ "$DRY_RUN" = 1 ]; then
	echo "+ sshd -t, then systemctl try-reload-or-restart ssh"
elif ! sshd_valid; then
	rm -f "$SSH_DROPIN"
	die "sshd -t refused the config; removed $SSH_DROPIN and left sshd as it was"
elif [ "$CHANGED" = 1 ]; then
	systemctl try-reload-or-restart ssh
fi

echo "# firewall"
# Reset each run, so the rules are exactly these and a changed ADMIN_SSH_FROM
# leaves no old rule behind. Published Docker ports bypass UFW; the self-check
# covers them.
run ufw --force reset
run ufw default deny incoming
run ufw default allow outgoing
if [ -n "$ADMIN_SSH_FROM" ]; then
	run ufw allow from "$ADMIN_SSH_FROM" to any port 22 proto tcp
else
	run ufw allow 22/tcp
fi
run ufw allow 80/tcp
run ufw allow 443/tcp
run ufw --force enable

echo "# unattended upgrades"
put /etc/apt/apt.conf.d/20auto-upgrades 0644 <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
EOF
put /etc/apt/apt.conf.d/52patchpilot-unattended-upgrades 0644 <<EOF
// infra/host/setup.sh. Which updates install comes from 50unattended-upgrades:
// security updates only. Docker's packages are upgraded by hand.
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "$REBOOT_TIME";
Unattended-Upgrade::Remove-Unused-Kernel-Packages "true";
EOF
run systemctl enable --now apt-daily.timer apt-daily-upgrade.timer

echo "# nightly backup"
put "$UNIT_DIR/patchpilot-backup.service" 0644 <<EOF
[Unit]
Description=PatchPilot backup (ADR-0032, docs/ops/backup.md)
Requires=docker.service
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
User=$DEPLOY_USER
WorkingDirectory=$PATCHPILOT_DIR
ExecStart=/usr/bin/make backup DEPLOY_ENV=$DEPLOY_ENV
TimeoutStartSec=3h
EOF
put "$UNIT_DIR/patchpilot-backup.timer" 0644 <<EOF
[Unit]
Description=Nightly PatchPilot backup

[Timer]
OnCalendar=*-*-* $BACKUP_TIME:00 UTC
RandomizedDelaySec=30min
Persistent=true

[Install]
WantedBy=timers.target
EOF

echo "# daily monitoring partitions"
put "$UNIT_DIR/patchpilot-partitions.service" 0644 <<EOF
[Unit]
Description=PatchPilot monitoring day partitions (ADR-0036, docs/ops/runbook.md)
Requires=docker.service
After=docker.service

[Service]
Type=oneshot
User=$DEPLOY_USER
WorkingDirectory=$PATCHPILOT_DIR
ExecStart=/usr/bin/make partitions DEPLOY_ENV=$DEPLOY_ENV
TimeoutStartSec=30min
EOF
put "$UNIT_DIR/patchpilot-partitions.timer" 0644 <<EOF
[Unit]
Description=Daily PatchPilot monitoring partitions

[Timer]
OnCalendar=*-*-* 00:20:00 UTC
RandomizedDelaySec=10min
Persistent=true

[Install]
WantedBy=timers.target
EOF
run systemctl daemon-reload
run systemctl enable --now patchpilot-backup.timer patchpilot-partitions.timer

echo "# journald"
CHANGED=0
put /etc/systemd/journald.conf.d/50-patchpilot.conf 0644 <<'EOF'
[Journal]
SystemMaxUse=1G
MaxRetentionSec=1month
EOF
if [ "$CHANGED" = 1 ]; then run systemctl restart systemd-journald; fi

if [ "$DRY_RUN" = 1 ]; then
	echo "# dry run finished: nothing was changed and the self-check was skipped"
	exit 0
fi
self_check
