# P14 app monitoring: security and test note

Third version, phase A0 (2026-12-29), from plan version 3 and ADR-0036. Nothing is built: the Test column names what each phase must prove, and none of it has run. Monitoring records are untrusted input from devices that can lie, and they can hold personal data about a customer's end users.

## Where a monitoring byte can be

| Store | What it holds | Kept | Who reads it |
|---|---|---|---|
| Device: queue, timeline file, frame ring | Records and frames before sending, already redacted and masked | Until sent, 7 days at most; frames 30 seconds | The app's own process. No-backup locations |
| `ingest-api` memory | A batch while it is handled | The request | Nobody |
| Valkey | Rate-limit counters under a keyed hash of the address or installation | The limit window | `ingest-api` |
| Monitoring tables | Logs, errors, sessions, issues, hashed installation and user IDs, and with the options on the address and place | The plan's days, 90 at most | Members with `monitoring.read`; sensitive columns need `monitoring.sensitive` |
| Error inbox | Redacted errors waiting for the worker | Minutes | The worker |
| Monitoring bucket | Attachments, symbol files, uploaded OS reports | Attachments 14 days; symbol files with their build | The worker; customer-api streams attachments to members with `monitoring.sensitive` |
| `ops.request_logs` | Method, path, status and timing of ingest calls. Never a body | 14 days | Staff |
| `ops.app_logs`, `ops.crashes` | Service log lines and panics. Code must never put record content in a log line or an error | 14 and 90 days | Staff |
| River job arguments | IDs only | River's own retention | The worker |
| Webhook and email deliveries | Issue number, error type, counts | 45 days | Members; the mail provider |
| Audit events | Who changed a setting, a state, or read sensitive data. No record content, no filter text | Not deleted | Members with `audit.read` |
| Nightly backup | None of the above monitoring tables or the monitoring bucket | | |
| Organization export | No monitoring data | | |

## Threats

| Threat | Control | Test, and the phase that owes it |
|---|---|---|
| A fault in ingest loses or doubles records | Per-record validation; duplicates refused in the insert statement; the device removes a batch only on 202 | A1: a batch with one bad record stores the rest; a retried batch stores 0, also across midnight; a failed insert answers 503 and the retry is stored |
| A log flood harms update checks or sign-in | `ingest-api` has its own container, role, pool and concurrency limit; its own River queues; Valkey holds limits only | A1: `/v1/check` latency stays inside its budget while ingest is flooded; ingest sheds with 503; OTA jobs are not delayed |
| Storage exhaustion | Daily caps per app with a reserved share for errors and sessions; a cap on new issues per hour; sampling of stored events; partitions by retention class | A1: records past the cap are refused and shown; a log flood doesn't block an error. A2: a flood of unique errors lands in one overflow issue |
| Forged records steer alerts or pauses, or hide a real crash rate | Only verified records from installations first seen before the code version count; unverified records are marked; attestation can be required for a pausing guardrail | A2: an unverified flood opens no alert. B3 and C3: forged `ok` and `crashed` sessions without tokens change no rate and trip no guardrail; residual risk below |
| The SDK harms the host app | The saved stop is read before any handler is installed; self-disable after three failed starts; handlers call the previous handler; capture has a time budget | A1: with `off` saved, nothing is installed and the queue is deleted; with `paused`, the queue is kept. An unknown app gets `paused`, never `off`. B2, on devices: Sentry and Crashlytics installed beside it still receive their crashes |
| A crash is shown against the wrong code | The session header is saved when the bundle is chosen; the bundle digest travels with the session | A3: a launch crash followed by a rollback is attributed to the update that crashed, and its stack is read with that update's map |
| Shipped OTA SDKs break | Monitoring config is a separate file | A1: an app with OTA SDK 0.2.0 and a monitor config still updates |
| Secrets and card numbers in logged text | Redaction on device and server over the listed fields; HTTP steps carry no query string, header or body | A1: shared vectors pass in Go, Kotlin and Swift, including every example in the spec; build IDs and frames are never altered |
| End users' data reaches staff | Bodies never reach the request log; no record content in log lines; no grant for `pp_admin_api`; support grants exclude monitoring | A1: with `DEBUG_CAPTURE=full`, the request log row for an ingest call has no body; `pp_admin_api` is denied on every monitoring table; the staff API has no monitoring content route |
| Data outlives its retention | Partitions dropped by class; a bucket lifecycle rule; nothing in the backup | A1: an expired partition is gone and a fresh one stays; the dump has no monitoring rows. A4: an attachment is gone after its window |
| Cross-tenant reads or writes | Forced RLS on parents and every partition; reads through tenancy authorization. Ingest takes the tenant from an unauthenticated body, so on that path RLS only keeps a write inside the tenant it names | A1 and A2: strangers get NotFound on every read and state change; a new partition has RLS forced and no grants; org B's ID with org A's app stores nothing |
| Too many people read sensitive data | `monitoring.read` and `monitoring.sensitive`; sensitive reads audited; no monitoring scope for MCP | A2: a viewer sees an issue without the address, user ID or source; a developer's reveal writes an audit event; an MCP token is refused |
| Stored XSS and injection through logged text | Rendered as text; no links built from record content; control and format characters removed at ingest; CSV fields guarded; alerts carry no message text | A2: component tests with markup, a `javascript:` file name and bidi characters; the alert mail for a hostile message has none of its text |
| Symbol files leak or are poisoned | `symbols:write`; first upload wins; the file's own ID is checked; no download route; an audit event per upload; a separate bucket | A3: a second map for an existing digest is refused; a map whose ID doesn't match is refused; another organization gets NotFound |
| A malicious symbol file harms the worker | Size and count limits before decoding; parsing at upload with a memory limit; native files converted on the customer's machine | A3: fuzzing of the map and function-map parsers under a memory ceiling. B1: fuzzing of the R8 and line-table parsers |
| The CLI's helper is a supply-chain risk | Built from pinned source in PatchPilot's release pipeline, inside the CLI archive under the same checksums, never fetched at run time | B1: the release check verifies its checksum; it runs with no network |
| Attachment upload abused for hosting | A verified token and a one-time ID from an accepted error; byte and pixel caps; the worker re-encodes; streamed with safe headers; a purge action | A4: upload without a token, without a matching error, over size, and of a non-image are refused; a stored image has no metadata; the response headers are checked |
| A sensitive screen leaves the phone | Capture needs four switches; masking before writing; drop on failure; always-masked view kinds | A4 and A5, on devices: no unmasked frame on disk at any point; a forced masking failure produces no frame; a secure window, a web view and a hidden view show nothing readable |
| Collecting before the end user agreed | Pending holds for 7 days at most and captures no screen; refused deletes | A1: nothing is sent while pending; held records expire; refusing empties the queue |
| Erasure by someone else | Deletion from the SDK needs the installation token | A2: a deletion call without a token is refused |
| The client address used beyond its purpose | A keyed hash in limit keys; truncation before lookup; stored only with the IP option | A2: with both options off no column holds the address or a place; at the truncated level the stored address and the lookup input are truncated |

Limitations known at A0:

- An attacker who registers many installations before a code version ships can still forge verified counts. Attestation is the control for customers who turn it on.
- Masking is best effort. Custom-drawn views and maps can show through.
- Redaction catches known shapes. A name or an account number logged in plain text is stored.
- A duplicate is possible when an answer was lost and the retry comes more than three days later.
- Monitoring data is not backed up.
- Until Release 2, native crashes are not caught; after it, native Android crashes need Android 12 or later.
- No claim of GDPR, PCI DSS or other compliance follows from these controls. The legal reading named in the plan's section 6 is outstanding.
