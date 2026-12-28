# Runbook: outage, containment and key drills

P12 slice 4. Scripts: `infra/deploy/drills.sh` (`make drills`), integration tests for containment and key rotation. Schedule and owners: `docs/ops/on-call.md`. Load numbers: `docs/ops/load.md`.

## Outage drills

`make drills` runs against the local unit after `make deploy-up` and `make local-ca`. It first waits until no alert is pending, then breaks one service at a time, checks what devices and the APIs see, restores it and times the recovery. `sh infra/deploy/drills.sh valkey worker` runs only those drills. On a production host, run it only in a maintenance window: it stops real services.

| Drill | What devices and APIs see | Alert | Recovery |
|---|---|---|---|
| Postgres stopped | Update checks answer 503 at once, which the SDK treats as "keep the current bundle". | ServiceNotReady fired after 155 s (2 minute `for`, 30 s scrapes). | Checks served again 4 s after Postgres started, without restarting any API. Alert resolved 31 s later. |
| Valkey stopped | Update checks still answered: the delivery API falls back to per-process limits at half the rate. The customer API refuses rate-limited calls with 503 (fails closed). | RateLimiterFallback fired at the first evaluation after the fallback counter rose (16 s). | Rate limits worked again immediately after Valkey started. The alert resolves once 5 minutes pass with no fallback (313 s). |
| Egress proxy stopped | Outbound calls (Paddle, IdP, store APIs, mail) fail at once instead of hanging. Update checks and readiness are unaffected. | None: no alert covers the proxy yet (see Limits). | Outbound calls worked again as soon as the proxy started. |
| Object store unreachable | Update checks and readiness do not need it: devices download artifacts from signed URLs. Uploads, verification and downloads fail until it returns. | None from the unit; download failures show in release health. | Nothing to restart. |
| Worker killed with SIGKILL, as a crash or OOM kill | Docker restarted it at once (restart policy). A job it left running, planted as two hours old, was rescued and finished 13 to 23 s later. | ServiceDown only if the worker stays down 2 minutes. | River retries jobs left running after 5 minutes (`RescueStuckJobsAfter`), since every job times out after one. |
| Ops log retention | The worker deletes request and app logs older than 14 days and crashes older than 90, and keeps the newer ones. | n/a | n/a |

`docker kill` and `docker stop` count as a manual stop and Docker does not restart the container. The drill kills the process from a container in the host's PID namespace instead, which is what a crash or the kernel's OOM killer does.

The local unit always shows two pending alerts: CertificateExpiresSoon (Caddy's local certificates last 12 hours) and BackupMissing (it has no backup bucket). The drill's baseline ignores those two.

## Containment drill

The hold and rollback paths are drilled by their integration tests, against the dev stack with real sign-ins:

```sh
go test -tags integration ./tests/integration/... -run 'TestIncidentHoldsPauseUntilSecurityReleases|TestUnprotectedChannelAndRollback|TestDeploymentApprovalRolloutAndWithdraw|TestGuardrailPausesOnlyWhenTheCustomerAskedForIt'
```

(with the `PP_TEST_*` variables `make integration` sets). They cover a staff incident hold pausing delivery to new installations until security releases it, the customer withdrawing a deployment, a rollback as a new deployment with a higher generation, and the guardrail pausing a rollout. Update checks read the database on every request, so a hold or withdrawal applies to the next check; there is no cache to expire.

The human part (who notices, who places the hold in the staff console, how long that takes) can only be drilled by people. `docs/ops/on-call.md` schedules it quarterly.

## Key drills

- Sealing keys: `TestSealingKeyRotation` re-seals webhook secrets and store keys under a new key with the old one as `_PREVIOUS`, then checks that only the new key opens them. The procedure is in `docs/ops/key-rotation.md`, "Sealing keys".
- Signing keys: customers hold their signing keys and rotate them with the CLI. The protocol vectors (`make vectors`, `make sdk-test`) check that devices accept a root signed by the old root's threshold, and refuse a replayed or older generation, an expired root and a key outside the delegation.
- Backups: `make backup-drill` restores the dev stack into a scratch database (`docs/ops/backup.md`, drill log).

## Drill log

| Date | Drill | Where | Result |
|---|---|---|---|
| 2026-12-28 | Postgres, Valkey, egress proxy, object store | local unit | all ok (table above) |
| 2026-12-28 | Worker crash and ops log retention | local unit | ok: restarted at once, stuck job finished in 23 s, retention kept 1/1/1 |
| 2026-12-28 | Containment (4 integration tests) | dev stack | ok, 11.8 s |
| 2026-12-28 | Sealing-key rotation (`TestSealingKeyRotation`) | dev stack | ok |

## Limits

- The drills ran on one laptop VM (Colima, 4 CPUs, 6 GB), not on a production host.
- Nothing alerts on the egress proxy being down or refusing requests; failed outbound calls show up as job failures (JobsFailing) and Paddle or sign-in errors.
- Valkey has no exporter; its outage shows only through the fallback counter and 503s.
- The object store drill is the local unit's permanent state; an R2 outage on a real host has not been drilled.
