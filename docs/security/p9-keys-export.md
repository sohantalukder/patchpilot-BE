# P9.5 security note: signing keys view and organization export

Scope: ADR-0025, migration 00020, `customer.v1.Apps/ListRoots`, `customer.v1.Exports`, `opslog.OmitResponseBody`, the customer Signing keys tab and the Export data section of Settings, and the accessibility fixes in both consoles.

## Threats and controls

- **Key material leaves the server.** The server holds no private keys (ADR-0014). `ListRoots` returns key IDs, roles, thresholds, channels and dates; it does not return the public keys, signatures or the envelope. The integration test checks that a public key's base64 is not in the response.
- **Another tenant's roots.** `ListRoots` goes through the member gate and loads the app inside the caller's organization first; RLS on `app_roots` backs it up. Another organization's app and an unknown app are both NotFound.
- **Someone exports an organization they shouldn't.** Only owners and admins hold `org.export`; other roles are refused and audited. Non-members get NotFound. A stolen session older than 10 minutes cannot export: a fresh sign-in at the identity provider is required.
- **The export carries secrets.** Each section is SQL that lists its columns. Token hashes, signed update payloads, envelopes, deployment approval requests, rollout seeds and Paddle IDs are never selected. Data revisions are exported with their manifest text since P10 (ADR-0025 amendment). The test checks the zip for the token secret, `tokenHash`, `envelope`, `rolloutSeed` and `approvalRequest`.
- **The export mixes tenants.** Every query filters by `org_id` inside a transaction whose `app.org_id` is the caller's organization, so RLS limits the rows twice. The test puts a second organization with an app next to the first and checks its name, app ID and owner's email are absent.
- **Exports used to overload the API.** One export per organization runs at a time (`pg_try_advisory_xact_lock`) and one succeeds per 5 minutes; the customer RPC rate limit (300 a minute per identity) still applies. The audit log in an export is capped at 10,000 events.
- **Staff read the export through the request log.** The handler sets `OmitResponseBody`, so `ops.request_logs` keeps the status and byte count but no body. The test reads the log row for the export's request ID and checks the body is empty.
- **The downloaded file runs in the console's origin.** The browser receives bytes from a JSON RPC response and saves them through a `Blob` with `download`; nothing is rendered or navigated to.
- **Retrying a ticket check does harm.** Only operations retry, only failed jobs, through `staff_retry_job`. The check is idempotent (ADR-0025 point 6): a decided attachment is skipped, the verified copy is a conditional write and the state change applies only while pending.

## Evidence (2026-12-25)

- Migration 00020 up, down, up (`make integration`).
- `make integration` (whole suite): new `TestMembersSeeSigningRootsReadOnly` and `TestOrganizationExport`; `TestStaffRetryOnlySafeFailedJobs` retries a `ticket_attachment_check` job.
- `make lint`, `make test` (authz matrix includes `org.export` for owners and admins only), `make proto-lint`.
- Frontend: `signing-roots`, `key-rules`, `organization-export` and `console-shell` tests.

## Limits

- The export is built in customer-api's memory. At the audit cap it is a few MB; much larger organizations need the worker and storage design.
- Deployments and updates in the integration test's export are empty lists (the test avoids waiting on the artifact worker), so their row shape is checked by query compilation only.
- The step-up check trusts the identity provider's `auth_time`, as the support approval does.
- No malware or content scan applies; the export holds only the organization's own records.
- The accessibility pass was a code review with unit tests, not a screen reader session or an automated audit run in a browser.
