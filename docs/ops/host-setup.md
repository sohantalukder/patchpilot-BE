# Runbook: set up a host and deploy for the first time

ADR-0011, ADR-0024, ADR-0032. `infra/host/setup.sh` prepares one Ubuntu 24.04 or 26.04 LTS VM to run the `patchpilot-unit` stack. After that, `docs/ops/deploy.md` and `docs/ops/runbook.md` apply. On-call and contacts: `docs/ops/on-call.md`.

The script has been checked with shellcheck, `bash -n` and its dry run in an Ubuntu 24.04 container (`make host-check`). It has not been run on a real VM yet; there isn't one. Run it on a throwaway VM first and read the self-check.

## What the script does

- Installs Docker Engine and the compose plugin from Docker's apt repo for the release's codename, after checking the repo key's fingerprint. Container logs are capped at 5 files of 10 MB each.
- Creates the `deploy` user in the docker group, with SSH key login only and passwordless sudo. The docker group can already act as root, so sudo adds no power, only a log of each use. `DEPLOY_SSH_KEY` becomes the whole `authorized_keys`.
- Hardens sshd with `/etc/ssh/sshd_config.d/00-patchpilot.conf`: no root login, no passwords, no keyboard-interactive, only `deploy`, 3 tries, no X11 or agent forwarding, local port forwarding only (the staff tunnel). It runs `sshd -t` first and removes the file if sshd refuses it.
- Sets UFW to deny all incoming except 22/tcp (only from `ADMIN_SSH_FROM` if set), 80/tcp and 443/tcp. The rules are reset on each run.
- Turns on unattended security upgrades, with a reboot at `REBOOT_TIME` (05:00 UTC) when an update needs one. The unit's containers restart on their own after a reboot.
- Installs `patchpilot-backup.service` and its timer: `make backup DEPLOY_ENV=<env file>` as `deploy` from the checkout, nightly at `BACKUP_TIME` (03:00 UTC) plus up to 30 minutes, and at the next boot if a run was missed.
- Installs `patchpilot-partitions.service` and its timer: `make partitions DEPLOY_ENV=<env file>` daily at 00:20 UTC plus up to 10 minutes, which keeps 14 days of monitoring partitions ahead and drops expired ones (ADR-0036 §15).
- Caps the journal at 1 GB and one month, sets the clock to UTC with NTP.
- Ends with a self-check that prints `ok`, `FAIL` or `skip` per line and exits 1 on any `FAIL`.

### Docker and UFW

Docker writes its own iptables rules for published ports, ahead of UFW, so UFW does not filter them. That is safe here because only the edge publishes ports: 80 and 443, which UFW allows anyway, and the staff port on `127.0.0.1`, which nothing outside the host can reach. The self-check lists every published port and fails if one other than 80 or 443 is bound beyond loopback. Run it after every `make deploy-up`.

## Before you start

You need:

- a VM with Ubuntu 24.04 or 26.04 LTS, at least 4 vCPU, 8 GB RAM and 80 GB disk (the stack's memory limits add up to about 5 GB);
- an SSH key pair for `deploy`, made on your own machine (`ssh-keygen -t ed25519 -f ~/.ssh/patchpilot_deploy`);
- optionally the address you administer from, for `ADMIN_SSH_FROM` (for example `203.0.113.7/32`).

Paths below use `/srv/patchpilot/patchpilot-BE` for the checkout and `/srv/patchpilot/production.env` for the env file. Any absolute paths without spaces work.

## Provision the VM

Pick one of the three ways. Each needs the same three values.

### By hand

```sh
scp infra/host/setup.sh ~/.ssh/patchpilot_deploy.pub ubuntu@<host>:
ssh ubuntu@<host> 'sudo DEPLOY_SSH_KEY="$(cat patchpilot_deploy.pub)" \
  PATCHPILOT_DIR=/srv/patchpilot/patchpilot-BE DEPLOY_ENV=/srv/patchpilot/production.env bash setup.sh'
```

After this run, sshd accepts only `deploy`. Keep the first session open and check `ssh -i ~/.ssh/patchpilot_deploy deploy@<host>` from a second terminal before you close it.

### Cloud-init, script as user-data

The provider runs a user-data file that starts with `#!` as root on first boot. Put the three values right after the first line:

```sh
{ sed -n 1p infra/host/setup.sh
  printf "export DEPLOY_SSH_KEY='%s'\n" "$(cat ~/.ssh/patchpilot_deploy.pub)"
  echo 'export PATCHPILOT_DIR=/srv/patchpilot/patchpilot-BE'
  echo 'export DEPLOY_ENV=/srv/patchpilot/production.env'
  sed 1d infra/host/setup.sh; } > user-data.sh
```

The script is about 14 KB. Some providers limit user-data to 16 KB; use the cloud-config form below if yours is smaller.

### Cloud-init, cloud-config with `runcmd`

```yaml
#cloud-config
write_files:
  - path: /root/patchpilot-setup.sh
    permissions: "0700"
    encoding: gz+b64
    content: <output of: gzip -9c infra/host/setup.sh | base64>
runcmd:
  - [env, "DEPLOY_SSH_KEY=<contents of patchpilot_deploy.pub>", PATCHPILOT_DIR=/srv/patchpilot/patchpilot-BE, DEPLOY_ENV=/srv/patchpilot/production.env, bash, /root/patchpilot-setup.sh]
```

Either way, the output is in `/var/log/cloud-init-output.log`. After first boot, sign in as `deploy` and run `sudo cloud-init status --wait`, then `sudo bash /root/patchpilot-setup.sh --check` (or the copy in the checkout).

### Running it again

From the checkout, as `deploy`: `sudo DEPLOY_SSH_KEY="$(cat ~/.ssh/authorized_keys)" PATCHPILOT_DIR=... DEPLOY_ENV=... bash infra/host/setup.sh`. `--check` alone runs only the self-check and reads both paths from the backup unit. `DRY_RUN=1` prints every command and file it would write and changes nothing.

On a fresh host the self-check prints `skip` for the env file and the checkout, which don't exist yet, and the backup timer fails each night until they do.

## First deploy

As `deploy` on the host.

1. Clone both repos at the release tag, side by side: `git clone <patchpilot-BE> /srv/patchpilot/patchpilot-BE` and the same for patchpilot-FE. Both are private: use a read-only deploy key per repo.
2. Make the env file and keep it private:

   ```sh
   cd /srv/patchpilot/patchpilot-BE
   install -m 600 infra/deploy/production.env.example /srv/patchpilot/production.env
   cp infra/deploy/egress-allowlist.txt /srv/patchpilot/egress-allowlist.txt
   ```

   Fill every `<...>` from the secret store. Set `FE_DIR=/srv/patchpilot/patchpilot-FE`, `EGRESS_ALLOWLIST=/srv/patchpilot/egress-allowlist.txt` and add the production hosts to that list (`docs/ops/runbook.md`, "Adding an egress allowlist entry"). Set `ADMIN_PUBLISH=127.0.0.1:8444`: until there is a VPN, staff reach the listener only through an SSH tunnel.
3. `make deploy-config DEPLOY_ENV=/srv/patchpilot/production.env`. It validates the compose file with your values, the Caddyfile and the Squid config.
4. Build and start. Read the token without putting it in shell history:

   ```sh
   read -rs NPM_TOKEN && export NPM_TOKEN
   make deploy-up DEPLOY_ENV=/srv/patchpilot/production.env
   unset NPM_TOKEN
   ```

   Then `docker compose -f infra/deploy/compose.yaml --env-file /srv/patchpilot/production.env ps` as in the runbook's Health section.
5. Check it. `make deploy-check` is written for the local unit (`*.localhost`, ports 8443 and 8880) and doesn't run against production as it is. Instead:
   - on the host: `sudo bash infra/host/setup.sh --check`. The published-port line now covers the running unit;
   - from another machine: `nmap -Pn -p- <host>` shows only 22, 80 and 443 open;
   - `curl -sI https://app.<domain>/` answers, `https://api.<domain>/openapi.yaml` answers 200, and `https://api.<domain>/readyz` answers 404;
   - `curl -k --resolve admin.<domain>:443:<host ip> https://admin.<domain>/` gets no answer, and `http://admin.<domain>/` with the same `--resolve` on port 80 gets no redirect.
6. Create the first staff admin through the tunnel below, as in `docs/ops/staff-bootstrap.md`.
7. Run the first backup by hand and a restore check from your own machine, as in `docs/ops/backup.md` ("Set up", steps 4 and 5). Then `systemctl list-timers patchpilot-backup.timer` shows the next run. Write the restore check in the drill log there.

## Staff access over the SSH tunnel

```sh
ssh -N -L 8444:127.0.0.1:8444 -i ~/.ssh/patchpilot_deploy deploy@<host>
```

Keep the local port 8444: admin-api's origin is `https://admin.<domain>:8444`, and a different port fails its origin check. `admin.` has no public DNS record, so add `127.0.0.1 admin.<domain>` to `/etc/hosts` on the staff machine, then open `https://admin.<domain>:8444`.

Every staff member who uses the tunnel signs in to the host as `deploy`, which is also root on the host. Until there is a VPN, give the tunnel only to people you would also give the host. A key per person in `DEPLOY_SSH_KEY` at least shows whose key opened each session in the sshd log.

Open point: the staff host has no public DNS record and its HTTP port drops connections, so Caddy can't get a public certificate for it through the HTTP or TLS-ALPN challenge. It needs a DNS challenge (a Caddy build with the DNS provider's module) or Caddy's internal CA for `admin.` with its root installed on staff machines. This is a founder decision, not yet made.

## What the script does not do

These stay with the founder:

- the provider's own firewall or security group. Set it to the same three ports, and SSH only from your address if you can;
- DNS records for `app.`, `api.`, `updates.`, `events.` and `www.` (none for `admin.`);
- disk encryption: whether the provider encrypts volumes at rest, and whether that is enough;
- the off-site backup bucket, its keys and the offline age key (`docs/ops/backup.md`);
- a VPN for staff, which would replace the tunnel;
- VM snapshots or provider backups of the host itself;
- metrics and alerts, which run inside the unit (`docs/ops/monitoring.md`).

It also leaves Docker's own packages alone after the first install, because unattended upgrades take only Ubuntu security updates. Upgrade Docker by hand in a quiet hour: `sudo apt-get update && sudo apt-get install --only-upgrade docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin`. Containers restart with the daemon.

The backup unit's log starts with `make: go: Command not found`. The Makefile asks Go for its path at load time; the host has no Go, and `make backup` doesn't need it.
