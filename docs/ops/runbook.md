# Runbook: operating the single-unit deployment

For whoever runs the `patchpilot-unit` stack (ADR-0011, ADR-0024). How it is built and what is still undecided for production: `docs/ops/deploy.md`. Signing keys belong to customers and have their own guide: `docs/ops/key-rotation.md`. Preparing a host and the first production deploy: `docs/ops/host-setup.md`. Contacts, severity levels, routine checks and the drill schedule: `docs/ops/on-call.md`.

Commands below assume the backend checkout as the working directory and `DEPLOY_ENV` set to the env file in use (local: `infra/deploy/local.env`, the default). `u` is shorthand for:

```sh
u() { docker compose -f infra/deploy/compose.yaml --env-file "${DEPLOY_ENV:-infra/deploy/local.env}" "$@"; }
```

Nothing in this runbook has been run against a production host; there isn't one yet.

## Start and stop

```sh
NPM_TOKEN=$(gh auth token) make deploy-up DEPLOY_ENV=<env file>   # build and start everything
make deploy-down DEPLOY_ENV=<env file>                            # stop; volumes (database, certificates) stay
u up -d --no-deps customer-api                                    # restart one service with its current env
u restart egress                                                  # after an allowlist change
```

`migrate` runs on every start and exits; the APIs and worker wait for it. If it fails, nothing else starts: `u logs migrate`.

`make deploy-down` keeps the `pgdata` volume. `docker volume rm patchpilot-unit_pgdata` deletes every customer's data. Don't, unless you are about to restore.

## Health

- `u ps`: every service `Up`, Postgres and Valkey `healthy`, `migrate` `Exited (0)`. A service in `Restarting` is failing its config check; its log says which value.
- The Go and web images have no shell, so probe from a throwaway container in the service's network namespace. Ports: customer-api 8080, admin-api 8081, delivery-api 8082, worker 8083, ingest-api 8084.

  ```sh
  docker run --rm --network container:patchpilot-unit-customer-api-1 curlimages/curl:8.17.0 -s http://127.0.0.1:8080/readyz
  ```

  The edge answers 404 for `/healthz` and `/readyz` on every public host on purpose.
- Local unit only: `make deploy-check` runs the staff-ingress, edge, monitoring and egress checks (79 of them). Run it after any change to the compose file, the Caddyfile or the egress config.

## Where the logs are

- **Request, app and crash logs** are in Postgres (ADR-0022): `ops.request_logs` (every HTTP request, redacted bodies), `ops.app_logs` (every log line at the configured level) and `ops.crashes` (server panics, job panics, browser and Next.js errors). Staff with the security or operations role read them in the staff console under Logs and Crashes; each read is audited. Request and app logs are kept 14 days, crashes 90. Follow one request ID from a customer's error message through all three.
- **Container output**: `u logs -f <service>`. Every Go service also writes JSON logs to stdout. When Postgres is down, this is the only place they go, and the capture queue reports dropped records on stderr.
- **Egress decisions**: `u logs egress`. One Squid access-log line per tunnel: `TCP_TUNNEL/200` allowed, `TCP_DENIED/403` refused, with the source address and the host.
- **Edge**: `u logs edge`.
- **Security events**: sign-in, sign-out, sign-out everywhere and back-channel logout in `auth.events` (customers) and `staff.audit_events` (staff, with every staff action); tenant actions in `audit_events`. App log lines with an `event` field starting `security.` (`security.api_token_rejected`, `security.api_token_forbidden`, `security.rate_limited`) are in `ops.app_logs` and stdout.

All times are UTC. The host must keep its clock in sync (systemd-timesyncd or chrony, set up by `infra/host/setup.sh`); session and approval expiry use the database clock, and signed metadata expiry uses the device clock.

| Log | Store | Who can read it | Kept |
|---|---|---|---|
| Request, app and crash logs | Postgres `ops.*` | staff security and operations roles, audited | 14 days (crashes 90) |
| Audit and sign-in events | Postgres `audit_events`, `auth.events`, `staff.audit_events` | org owners and admins (their org's `audit_events`), staff security role | no deletion |
| Container stdout | Docker json-file driver on the host | host operators (root or the docker group) | rotated by the Docker daemon (`max-size` 10 MB, 5 files per container, set in `/etc/docker/daemon.json` by `infra/host/setup.sh`) |
| Edge and egress logs | container stdout | host operators | same |

These all live on the one host, so someone who controls the host can also change them. Shipping logs to a separate store is open (risk R16).

## Rotating secrets

Every runtime secret is in the env file, which lives outside the repo. The pattern is the same for each: change it at the source, update the env file, recreate the services that use it with `u up -d --no-deps <services>`, and check their logs.

| Secret | Change it at | Services to recreate |
|---|---|---|
| Postgres role password (`pp_customer_api`, `pp_admin_api`, `pp_delivery_api`, `pp_worker`, `pp_ingest_api`, `pp_owner`) | `ALTER ROLE <role> PASSWORD '<new>'` as `postgres` (`u exec postgres psql -U postgres -d patchpilot`) | the one service using that role; `migrate` for `pp_owner` |
| `VALKEY_PASSWORD` | env file only (Valkey reads it at start) | valkey, then customer-api, admin-api, delivery-api, ingest-api, worker |
| OIDC client secrets | the IdP's client settings | customer-api (customer client) or admin-api (staff client) |
| S3/R2 access keys | create the new token in the storage console, then delete the old one after the restart | customer-api, worker or delivery-api: each has its own key |
| `PADDLE_API_KEY` | Paddle dashboard, Developer tools | customer-api, worker |
| `PADDLE_WEBHOOK_SECRET` | Paddle notification settings | customer-api, worker. Paddle signs with the new secret at once; events that fail during the swap are retried by Paddle |
| `MONITOR_KEY` | env file only. There is no previous-key slot: installation tokens issued under the old key stop verifying, so records are unverified until each device's next config call (at most an hour), and new installation and user hashes no longer match stored ones | ingest-api |
| `NPM_TOKEN` | GitHub; build time only, never in an image | none |
| `STORE_CREDENTIAL_KEY`, `WEBHOOK_SECRET_KEY`, `IDP_TOKEN_KEY` | `docs/ops/key-rotation.md`, "Sealing keys": the old value moves to `<NAME>_PREVIOUS` until the worker has re-sealed | customer-api, and the worker for the first two |

Rotating the Valkey password signs nobody out, because sessions live in Postgres. It does reset rate-limit counters.

## Adding an egress allowlist entry

The services that call out (customer-api, admin-api, worker) can reach only the hosts in the allowlist file. Everything else is refused by the proxy. Before adding a host, check that the code really calls it and which service does.

1. Edit the allowlist file that `EGRESS_ALLOWLIST` names (local: `infra/deploy/egress-allowlist.txt`). One exact host per line. Don't use a leading dot for a shared provider: `.r2.cloudflarestorage.com` would allow every R2 account, an attacker's included.
2. `make deploy-config` (runs `squid -k parse`).
3. `u restart egress`.
4. Watch `u logs egress` for a `TCP_TUNNEL/200` to the new host when the feature runs.
5. Record the change with the reason. A new outbound dependency is a security review item (ADR-0024), the same as a change to the ingress map.

Alert webhooks (P9.6) don't use the allowlist. They go through the worker-only port 3129, which allows any public address on 443 and refuses private, loopback and link-local ones.

## Incidents

Who to call, how fast, and how to tell customers: `docs/ops/on-call.md`. Write down what happened as you go: time, who, what you saw, what you did. Every staff action below is audited on both sides; the notes cover what the audit log doesn't.

### A bad or suspicious update is rolling out: hold the deployment

1. In the staff console, Incidents: hold the deployment with a reason (10 to 500 characters). Needs the security or operations role. The deployment pauses at once and no new installation gets the update.
2. The customer sees the hold and who placed it, and can't resume until security releases it. They can still withdraw, which is the only way to pull the update from installations that already have it. Contact them and ask for a withdraw if the update itself is the problem.
3. When it's resolved, someone with the security role releases the hold with a note. The deployment stays paused until the customer resumes it.

### A customer API token leaked

- The customer revokes it: API tokens page in the customer console (owner or admin). It stops working on the next request.
- Staff have no tool to revoke a customer's token. If the customer can't be reached and the token is being abused, the fallback is an operator session as the migration role that sets `revoked_at` on that one row in `api_tokens`. RLS is forced on that table, so the session has to set `app.org_id` to the organization first. Record it in the incident notes. This path has not been tested.

### A staff account may be compromised, or someone leaves

1. A staff admin removes the person's roles and ends their sessions in the staff console (Staff page, End sessions; needs a sign-in in the last 10 minutes). Every staff RPC checks roles and the session on each call, so both take effect at once, including support views under an active grant.
2. Disable the account at the staff IdP so they can't sign in again.
3. Review `staff.audit_events` for the account (staff console, Audit).

### A customer account may be compromised, or someone leaves a customer

- The person, if they still can: Settings, Security, Sign out everywhere.
- The customer's organization owner: remove them from the organization (Members). Every request checks membership, so their access to that organization ends at once.
- The customer's IdP account disabled or signed out: the IdP sends a back-channel logout and every PatchPilot session of that person ends. This needs the customer client's back-channel logout URL set to `https://api.<domain>/v1/auth/backchannel-logout` at the IdP.

### Ending support access early

- The customer: any owner or admin revokes the grant in the customer console. It ends immediately.
- Our side: removing the staff member's support role ends their access too, because every support view checks the role.

### The egress proxy is down

Sign-in, Paddle calls and artifact verification fail; delivery to devices keeps working. `u logs egress`, then `u up -d egress`. Don't work around it by putting a service on the `internet` network.

## Backup and restore

Nightly encrypted backups of the database and the verified artifacts go to a separate bucket (ADR-0032). Setup, the monthly restore check, a full restore and the drill log are in `docs/ops/backup.md`. Valkey needs nothing: it holds only rate-limit counters and runs without persistence.

## Monitoring partitions

App monitoring tables are split into one partition per day (ADR-0036 §15). A record for a day without a partition fails to insert, and ingest answers 503. `migrate` creates them on every start (`up partitions`), and `patchpilot-partitions.timer` runs `make partitions` daily at 00:20 UTC to create 14 days ahead and drop expired days. Retention is those drops; no rows are deleted one by one.

- **MonitorPartitionsLow fired.** Run `make partitions DEPLOY_ENV=<env file>` and read its output. It prints each partition it creates or drops and exits non-zero when fewer than 3 future days remain. Then `systemctl status patchpilot-partitions` for why the timer failed. A lock timeout means a long query held a monitoring table; run it again.
- **A unit created before migration 00046** has no `pp_ingest_api` role, and `migrate` stops at 00046 until it exists. As `postgres` (`u exec postgres psql -U postgres -d patchpilot`), create it with the statement from `infra/docker/postgres/init.sql` and a password from the secret store, `GRANT CONNECT ON DATABASE patchpilot TO pp_ingest_api`, and put the URL in `INGEST_DATABASE_URL`. Then set `MONITOR_KEY` and deploy.
