# P14 app monitoring: security and test note

Third version, phase A0 (2026-12-29), from plan version 3 and ADR-0036. Nothing is built: the Test column names what each phase must prove, and none of it has run. Monitoring records are untrusted input from devices that can lie, and they can hold personal data about a customer's end users.

## Where a monitoring byte can be

| Store | What it holds | Kept | Who reads it |
|---|---|---|---|
| Device: queue, timeline file, frame ring | Records before sending, already redacted; the frame ring in memory only, already masked | Until sent, 7 days at most; frames 30 seconds | The app's own process. No-backup locations; the ring never touches disk unless an error takes it |
| `ingest-api` memory | A batch while it is handled | The request | Nobody |
| Valkey | Rate-limit counters under a keyed hash of the address or installation | The limit window | `ingest-api` |
| Monitoring tables | Logs, errors, sessions, issues, hashed installation and user IDs, and with the options on the address and place | The plan's days, 90 at most | Members with `monitoring.read`; sensitive columns need `monitoring.sensitive` |
| Error inbox | Redacted errors waiting for the worker | Minutes | The worker |
| Device: `attachments/` | Masked screenshots and frame bundles waiting to be sent, at most 5 | Until sent, 7 days at most | The app's own process. No-backup locations |
| `app_attachments` | Upload slots, and a raw upload (at most 1 MiB) until the worker draws it again | Raw bytes minutes; rows 14 days | ingest-api writes; the worker reads raw; customer-api never reads raw |
| Monitoring bucket | Screenshots drawn again by the worker, symbol lookups, later OS reports | Screenshots 14 days (worker), 15 (bucket rule); lookups with their build | The worker; customer-api reads `attachments/` only, for members with `monitoring.sensitive` |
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
| A malicious OS report harms the worker | 2 MiB per report; protobuf read field by field with no generated code; at most 50,000 lines, 64 threads and 50 frames each kept | B1: fuzzing of the ANR and tombstone parsers |
| A report carries more than the crash | Only threads, frames, images, the signal and the abort message are kept; the raw report is deleted when its error is grouped, and never reaches the bucket or a backup | B1: no report row survives grouping; no register or memory value in a stored event |
| Attachment upload abused for hosting | A verified token and a one-time ID from an accepted error; byte and pixel caps; the worker re-encodes; streamed with safe headers; a purge action | A4: upload without a token, without a matching error, over size, and of a non-image are refused; a stored image has no metadata; the console gets the image only inside an RPC answer |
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

## A1 slice 1: what has run (2026-12-30)

Built: `ingest-api` with the `config` and `records` calls, migration 00046, `migrate partitions`, the Go decoder and redactor with `docs/spec/vectors/monitor-v1.json`. Tests that now exist and pass:

- A batch with one bad record stores the rest; a retried batch stores nothing and adds its `dropped` counts once (`TestMonitorIngest`, the vectors).
- An unknown app, an app without settings and another organization's ID with this app all answer paused, never off, and store nothing. A deleted app is treated as unknown by the same query, but no test deletes one yet.
- Logs past their share of the Free cap are refused while an error still gets in; at the cap the error is refused too, and both are counted.
- Redaction vectors pass in Go, including every example in the spec, and stored rows hold the redacted text. The inbox record keeps no card number, email, raw user ID, location or tap step.
- A token for another installation leaves records unverified; a stopped app version answers off.
- With a full-body request log sink, an ingest call's row has empty request and response bodies. `pp_admin_api` is denied on every monitoring table, and the architecture test keeps `admin-api` from linking the ingest store or the monitor domain.
- Day partitions have forced RLS and no runtime grants; expired ones are detached and dropped (checked by hand on the dev database, not yet by a test).
- The nightly dump leaves out the rows of `app_log_records`, `app_sessions`, `app_error_inbox` and `monitor_record_ids`, and the restore check still matches (`make backup-drill`, and a marker row absent from a dump with the same flags).

Still owed by A1: a retry across midnight, a failed insert answering 503 with the retry stored, the flood test timing `/v1/check`, the OTA SDK 0.2.0 test, the Kotlin and Swift vectors, consent and the saved stop switch on the device, and an automated test of partition drops.

## A1 slice 2: what has run (2026-12-30)

Built: the `ingest-api` container in the deployment unit, the `ingest.` host on the edge, the `pp_ingest_api` role and `MONITOR_KEY` in the env files, the daily partitions timer, and the partitions gauge and alert.

- `make deploy-check` on the local unit (79 checks, 0 failed) adds: ingest-api publishes no port, has no direct route out and can't reach the egress proxy; plain HTTP to `ingest.` is dropped without a redirect; `/readyz`, `/metrics`, customer API paths and admin RPC answer 404 on `ingest.`; a config call through the edge for an unknown app answers paused.
- The partitions gauge works as `pp_ingest_api`, which reads only the system catalogs (`TestMonitorPartitionGauge`). A unit test keeps its table list equal to `migrate`'s.
- The flood test ran: update checks never failed beside an ingest flood, and ingest shed past its capacity with 503 (`docs/ops/load.md`).

Still owed by A1: a retry across midnight, a failed insert answering 503 with the retry stored, the OTA SDK 0.2.0 test, the Kotlin and Swift vectors, consent and the saved stop switch on the device, an automated test of partition drops, and a run of the flood on a real host with the edge in front.

## A1 slice 3: what has run (2026-12-30)

Built: the Kotlin core (`sdk/kotlin/monitor`), the Swift core (`sdk/swift`, `PatchPilotMonitor`) and `patchpilot monitor embed`.

- Both cores pass every redaction, secret-key, string and trace vector the Go server passes, and stay under 500 ms on hostile 32 KiB inputs for each rule (`VectorTest`, `VectorTests`).
- Redaction happens before a record is written to the queue: tests check stored and sent bodies, attribute values under secret keys, exception messages and step bodies.
- Nothing is sent while consent is pending; refused deletes the queue and counts it; paused collects nothing new and sends nothing; off deletes the queue and the timeline; a malformed config answer changes nothing (the engine tests in both cores).
- The embedded file refuses unknown members, a plain-http URL other than loopback and user info in the URL. The HTTP clients follow no redirects and leave certificate validation to the platform.
- Against a real ingest-api on a scratch database, each core's batches were accepted with no invalid record, and the stored log and inbox rows were redacted.

Gaps: queue files are not encrypted by the SDK. They rely on the app sandbox, Android's no-backup directory and iOS file protection until first unlock. The user ID goes over TLS as given and is hashed by the server, not the device. No device or emulator run yet; slice 4's demo apps are the first.

## A1 slice 4: what has run (2026-12-31)

Built: the React Native wrapper, the Flutter plugin, monitoring in the bare-rn and Flutter demos, `customer.v1.Monitoring`, migration 00047 and the console's Stability Setup screen.

- `TestMonitoringSetup` (integration): a billing member is refused the setup (`PERMISSION_DENIED`), a stranger and an unknown app get `NOT_FOUND`, a developer can't turn monitoring on and the denial is audited, an unknown state is `INVALID_ARGUMENT`. A config call before monitoring was ever on leaves no mark; a second call within the hour doesn't move `sdk_seen_at`; an ordinary error sets the first record day but not the test step; pausing refuses new records and keeps the steps done.
- Migration 00047 grants ingest-api `UPDATE` on the two new columns only, and customer-api `SELECT`, `INSERT` and `UPDATE (monitoring, updated_at)` on settings and `SELECT` on the daily counts. Staff still have no grant. The down migration revokes them.
- Gate, on an Android emulator against the local stack (2026-12-31): monitoring turned on through `SetMonitoring` for both demo apps; each app's SDK called config (the "SDK seen" step); nothing was sent before consent; after consent the records answered 202, the errors reached the inbox as verified records with `sdk.name` `flutter` and `react-native`, the captured JavaScript error kept its two-entry cause chain, and both apps' checklists reported the test error.

Gaps: the gate ran on one Android emulator only, not on iOS or a phone. The RN demo ran as a release build because Metro's port was taken locally. The Setup screen's rendering was checked by component tests, not in a signed-in browser.

## A2: what has run (2026-12-31)

Built: issues (grouping, counts, sampling, the overflow issue, states), `issue.created`, the Issues, issue and Sessions and devices screens, uncaught JavaScript and Dart handlers with frames, and deletion by installation from the SDK and the console.

- `TestMonitorIssues` (integration): errors group into issues by stack, a symbolicated error claims the unsymbolicated issue of the same message; an unverified new issue emits no alert while verified ones do; 26 errors on one issue are all counted and 20 kept; a viewer can't change a state and a release manager can; a resolved issue comes back unresolved and regressed, an ignored one stays ignored; a viewer gets events without user ID hashes and is refused the reveal, a developer's reveal is audited; billing is refused and a stranger gets NotFound on list, state change and installation reads; finding by user ID hash needs `monitoring.sensitive`; a delete call without a token or with another installation's token is a 401, with its token a 202, after which the worker leaves no event of that installation and the issue counts don't move; a developer can't delete from the console and an owner can, both audited.
- `TestMonitorIssueOverflow`: 102 new kinds of error in an hour make 100 issues and one overflow issue holding the other 2, with no hashes.
- `TestGroupingVectors`: the server's grouping agrees with a second implementation on every normalization, hash and join sequence.
- XSS: the console renders every device string as text; component tests cover markup, a `javascript:` file name and a right-to-left override (see the console's tests).

- `TestNewIssueEmailCarriesNoMessage`: an `issue.created` email names the number, type and platform and links to the issue; a hostile message in the event data never reaches its text, and the worker never puts the message in the data.

- Gate on an Android emulator against the local stack (2026-12-31), with customer-api, ingest-api and the worker running: an uncaught Dart error (`dartFlutter`) and a captured one became issues with 17 frames, the in-app frame on top, 6 steps and device details; React Native's captured error grouped by its in-app cause; a fatal JavaScript error in a release build was on disk before the app ended and arrived on the next launch with a `crashed` session; after the core fix, React Native's native rethrow of it no longer opens a second issue; `issue.created` mail reached Mailpit with the number, type, platform and link and no message.

Gaps: no iOS simulator or phone run of the A2 handlers. The console screens were checked by component tests and the build, not in a signed-in browser. The IP and location options still don't exist, so no column holds an address or place.

## A3: what has run (2026-12-31)

Built: source map upload and parsing, symbolication by bundle digest, the hold and the missing-file state, the monitoring bucket, `patchpilot symbols`, the bundle digest from React Native apps, and the console's source lines, missing-file notice and source map list.

- `TestMonitorSymbols` (integration): an upload without `symbols:write` is a 403; a second map for a ready bundle is a 409 (first write wins); another organization gets 404; a broken map is rejected with its reason; uploads are audited. Errors from a store build and from an update are each read with their own bundle's map, so a crash after a rollback is attributed to the code that crashed. A missing map holds the error, then marks it `missing` with the bundle; no digest marks it `no_digest`; a viewer gets frames without source lines and is refused them; a device that sends `symbolication` or a frame `context` has that record refused.
- `FuzzParseSourceMap`: 90 seconds, 6.7 million inputs, under a 512 MiB memory limit, no failure. `TestSourceMapRefusals` covers non-JSON, other versions, index maps, bad characters, short segments, out-of-range indexes and oversize maps.
- Build paths: sources are made relative when parsed, so `/Users/<name>/…` never reaches the console (`TestSourcePathsDropTheBuildMachine`).
- Gate on an Android emulator against the local stack (2026-12-31): the bare-rn release build reported its bundle digest (equal to `shasum` of the bundle in the APK); `patchpilot symbols upload` sent the Gradle-composed map, the worker made it ready, and a real crash came back as `App.tsx:243:27` with the throwing line and three lines either side. A Flutter release build's uncaught error came back with named Dart frames (`main.dart:344`) and its Dart build ID. The API token used for the upload was revoked afterwards.

Gaps: the server can't verify a map against its bundle (no ID inside a source map). The monitoring bucket has no lifecycle rule yet (needed for attachments in A4). No iOS simulator or phone run.


## A4: what has run (2026-12-31)

Built: masked screenshots with errors. Capture and masking in the Kotlin and Swift cores and in Dart, the attachments call, slots, the worker's re-encoding, the read-only bucket identity, `GetScreenshot`, `PurgeScreenshots`, `SetScreenshotCapture`, and the console's screenshot panel, view outline and Screenshots section.

- `TestMonitorScreenshots` (integration): a viewer can't turn screenshots on or purge; an error sent without a token gets no slot, and neither does one sent while screenshots are off. The upload is refused with no token or a forged one (401), with another installation's token or for an ID no accepted error named (404), when it isn't a JPEG (400) or is over 1 MiB (413), the second time for the same slot (404), and once the app turns screenshots off (409). The stored image is a new JPEG without the upload's comment segment; an image of a size the record didn't declare is rejected and never stored. A read without `include_sensitive` carries no screenshot; a viewer's `GetScreenshot` is refused; each owner read is audited; another organization can't read it. A purge deletes the rows and the objects.
- `TestReencodeScreenshot`: metadata and trailing bytes (an HTML tail) are gone after re-encoding; PNG, a wrong size, over 1,280 pixels, a cut-off file and a fake JPEG header are refused. The decoder vectors cover malformed `screenshot` members.
- SDK tests (Kotlin and Swift, the same six scenarios): nothing is captured without `startCapture`, consent or the console setting; the image is uploaded with the installation token only after its record was accepted; 404 deletes and 429 keeps it; at most 5 wait; refused consent deletes them; masks are clipped to the image. Flutter: masks for text, input, secure, image, `MonitorUnmask` and `MonitorMask`.
- Gate on an Android emulator (API 36) against the local stack (2026-12-31), screenshots turned on for both demo apps in the database: the Flutter debug build and the React Native release build each sent a captured error whose screenshot the worker stored. In both stored images every text was covered, the PIN field was masked as `secure`, and the Flutter demo's custom-painted card number as `custom`; layout and colors stayed visible.

Gaps: no physical phone, no iPhone or simulator run (plan §9's device script is in `docs/plans/a4-device-test.md`), no capture-cost measurement on a low-end phone, no store submission with capture on. Masking is best effort; a view drawn by hand without `mask` shows. The console's screenshot read was checked by the integration test and component tests, not in a signed-in browser.

## A5: what has run (2026-12-31)

Built: the frame ring in the Kotlin and Swift cores and in Dart, the `frames` record member and bundle upload, frames slots, the worker's per-frame redraw, `GetFrames`, `SetVideoCapture`, and the console's frame strip and frames setting.

- `TestMonitorFrames` (integration): no frames slot while video is off; a viewer can't turn video on; a JPEG sent to a frames slot is a 404 (a slot takes only its kind); a body that isn't a bundle is a 400 and one over 2 MiB a 413; a bundle with fewer frames than the record named is rejected by the worker and never stored; stored frames are clean JPEGs; a read without `include_sensitive` carries no frames; a viewer's `GetFrames` is refused; frames can't be read as a screenshot; a purge deletes them from the bucket.
- `TestReencodeFrames`: metadata gone after the redraw; a missing frame, a frame of another size, over 480 pixels, a length past the end, a zero length, trailing bytes and a non-JPEG inside are refused. Decoder vectors cover order, duplicates, age, size, count and unknown members.
- SDK tests: Kotlin and Swift frames go with an error as one bundle with the right content type, identical frames are skipped, the ring forgets frames older than 30 seconds and empties at each error, nothing is kept without the video option or in the background, and a wrapper's frames outside the limits are left out. Flutter: the ring's frames go with the next error only, nothing while frames aren't allowed, overlapping ticks are skipped.
- Gate on an Android emulator (API 36), frames turned on in the dev database (2027-01-01): the Flutter debug build sent 8 frames (about two seconds apart) and the React Native release build 11 frames (at least a second apart) with a captured error; both bundles were stored, and their frames were masked like the screenshots. A startup ANR during the run was the emulator under full CPU load from the integration suite (99.8% CPU pressure in the ANR report), before capture was on; none recurred once the suite finished, with capture running.

Gaps: no physical phone or iOS run; no measurement of the ring's frame time or battery cost on a low-end phone, and no threshold to hold it to. Frames have no view outline.

## B1: what has run (2027-01-01)

Built: exit records in the Kotlin core and the Android glue, the `report` record member and report uploads, report slots, the worker's report hold and the ANR and tombstone parsers, R8 mappings and native line tables as symbol files (REST, CLI, worker), `IssueEvent.threads`, and the console's threads panel and symbol file kinds. The CLI's native conversion uses Go's standard library, so the planned helper binary and its supply-chain row no longer apply.

- `TestMonitorExits` (integration): report slots only for verified records whose report kind fits the mechanism; a report is taken with every capture option off; a report sent under the other report kind, a JPEG while screenshots are off, an unverified record's slot, an empty body and one over 2 MiB are refused; the worker waits for a missing report and then groups without it; a tombstone's crashing frame is read with an uploaded line table and an ANR's obfuscated frame with an R8 mapping; no report row is left after grouping; a line table uploaded under another build ID is rejected; an R8 mapping for a non-numeric build is refused.
- Unit tests: `TestApplyANR`, `TestApplyTombstone` and `TestApplyReportRefusesGarbage`; `TestRetrace` (line ranges, an inline chain, a synthesized member, an unknown class, an ambiguous method); the line table round trip on a real linux/arm64 ELF and seven malformed tables; seven decoder vectors for `report`. Fuzzing, 30 seconds each with Go's fuzzer: `FuzzApplyReport` (both kinds; thread, frame and image limits hold), `FuzzParseR8` with `Retrace`, and `FuzzDecode` with `Lookup` found nothing. Kotlin: an ANR of the previous session recorded once with its trace and session, a Java crash the handler saw left out, a long tombstone dropped and a long ANR cut, the capped read.
- Gate on an Android emulator (API 36), Flutter debug build, against the local stack (2027-01-01): a `SIGSEGV` sent to the app produced a 391 KB tombstone, which arrived and was parsed into 40 threads, 13 images and 50 frames of the crashing thread (top frame `kill` in `libc.so`), and the report row was gone afterwards. A 20-second main-thread freeze sent to the background was killed as an ANR; at the next start its error showed `MainActivity.kt:16` (the sleeping line) in the main thread's frames, 26 threads, and the session ended `abnormal`. The React Native release build froze its main thread from the new demo module; its ANR and native crash were not recorded on this run.

Gaps: no physical phone; fuzzing ran only 30 seconds per parser and without a memory ceiling; no R8 or native symbolication seen on a real app build (only in tests); a foreground ANR whose dialog the user answers was not produced on the emulator, which showed no dialog.

## Sentry parity S1, issue triage: what has run (2027-01-01)

ADR-0041. New surfaces and how they are held:

| Concern | Control | Evidence |
|---|---|---|
| A member changes issues beyond their role | Priority, assignee, state conditions and merges need `issues.manage`; grouping rules need owner or admin; each is audited | `TestIssueTriage`: a viewer can't set priority or assign, a developer can't set grouping rules |
| One member reads another's bookmarks or saved searches | Rows keyed by identity; every query filters by the caller | `TestIssueTriage`: the owner sees neither the developer's bookmark nor saved searches and can't delete them |
| An assignee outside the organization | Foreign key to `memberships`, cleared when the membership ends | `TestIssueTriage`: a stranger refused; leaving clears the assignee |
| A merge reaching another tenant | `merge_issues()` refuses any organization but the one set for the transaction; every table it touches has forced row security; customer-api gained no grant on hashes, events or counts | `TestIssueTriage`: another organization's merge answers not found |
| Comments and rules as stored script | Plain text, length-limited; rendered as text by the console | Component tests with markup in comments, tag names and similar issues |
| Grouping rules as a denial of service | At most 100 rules and 8 KiB; globs compile to anchored regular expressions without backtracking (Go's RE2) | `TestParseRulesRefuses` |

Not built and for the founder: a public link to one event. It would be the first Stability page anyone can open without signing in, so it needs a decision on what such a page may show (no device, user, installation, steps, screenshots or source lines), how long a link lives and who may make one.

## U1: the issue page (2027-01-01)

- An event's `grouping` is written by the worker after the join. A device that sends one is refused at decode, like `symbolication`, so a device can't claim an event joined some other issue.
- Grouping lines are device input (types, function and module names, a normalised message). The console shows them as plain text, like every other field of an event.
- "Seen by" names members to other members of the same organization, who can already see each other on the Members page. Rows go when a member leaves (foreign key to memberships). Only identity sessions are recorded; API tokens are not.
- `app_issue_views` has forced row-level security by organization and the app lock policy, and customer-api may only insert and update `seen_at`.

## U2: contexts and build packages (2027-01-01)

- `contexts` accepts five named groups with listed members only (ADR-0042). Anything else an app puts there is dropped at decode, so the field can't carry arbitrary personal data to the console. Text members are cleaned and limited like other device strings and shown as plain text.
- Accessibility settings are sent only when the app passes `accessibilityContext: true`; screen-reader use can reveal a disability.
- `sdkIntegrations` is copied by the server from the batch; a record that carries it is refused, so a record can't claim another SDK's set.
- Build packages come from CI with an API token holding `symbols:write`, never from devices, because a device can't prove which build it runs. The upload is limited to 1 MiB and 2,000 entries, names and versions are refused when they hold control or formatting characters, the table has forced row security and the app lock policy, and each upload is audited as `monitoring.packages`.
- Reading packages needs the same role as reading monitoring; a build of another organization answers not found.

## U3: the Issues query and review state (2027-01-01)

- The query is parsed on the server (ADR-0043) and limited to 500 characters and 20 terms, with values of at most 200 characters. It reaches Postgres as two JSON parameters read by `jsonb_to_recordset` in one fixed query; no SQL text is built from input. Text terms go through the same LIKE escaping as the S1 search.
- Event terms run one `EXISTS` per term and issue over the issue's kept events in the period, on the existing `(org_id, app_id, issue_id, occurred_at)` index. The term limit bounds that work per page.
- `assigned:<email>` matches only the issue's own assignee, so it can't be used to find out whether an email belongs to some account: a non-member's email matches nothing, the same as an unknown one.
- Suggestions read the newest 5,000 kept events of the caller's app, need the same role as reading monitoring, and return values members can already see in the tag breakdown. Another organization's app answers not found.
- `MarkIssuesReviewed` needs issues.manage, skips issues that aren't unresolved, writes an activity entry and is audited as `issue.reviewed`. customer-api may update only `reviewed_at` among the new columns.

## U4: Logs (2027-01-01)

- `ListLogs` and `ListEventLogs` need `monitoring.read`, like the timeline that already showed log lines. Another organization's app answers not found, and an event of another issue returns no lines.
- The Logs query has the Issues query's limits (500 characters, 20 terms, values up to 200 characters) and reaches Postgres as one JSON parameter in a fixed query; text goes through the same LIKE escaping.
- Log bodies and attributes are device input, redacted on the device before they're sent. The console shows them as plain text, isolated for right-to-left text, and never as HTML.
- `installation:` takes only a 16-character short ID and `session:` only a UUID, so neither can be used to probe hashes.

## U5: traces (2027-01-01)

- `span` records are checked like every record (ADR-0045): fixed ops and statuses, IDs by pattern, durations bounded, the description cleaned and redacted like a log body, and `data` cut down to three known HTTP members. A span can't carry a URL's query, a header or a body: the SDKs strip the query and fragment before `recordHttp`, and the server keeps only the method, status and host.
- A tap's label goes into a span only when the app's taps option is on, as for tap steps.
- Tracing is off until an owner or admin sets a sample rate (`SetTraceSampleRate`, apps.manage, audited as `monitoring.trace_rate`). Spans may use at most 40% of the daily record cap, so they can't crowd out errors.
- `app_spans` has forced row security with the tenant, purge and app-live policies, day partitions per retention class, and installation deletion removes its spans. The trace indexes on kept errors and logs cover only rows with a trace.
- `GetTrace` needs `monitoring.read`, returns only the caller's app's rows, and is bounded (1,000 spans, 100 errors, 200 log lines). Another organization's app answers not found; an unknown trace is empty.

## U6: Explore (2027-01-01)

- `RunExplore` needs `monitoring.read` and reads only the caller's app. The dataset, measure and group are checked against fixed lists (ADR-0046) and pick `CASE` branches in four fixed queries; filter terms reach Postgres as one JSON parameter; tag and attribute keys must match the query key pattern. No SQL text is built from input.
- Each run sets a 5-second `statement_timeout` for its transaction and returns at most 50 groups and 5 series, over at most 90 days (sessions 8), so one member can't hold a connection or pull a table out in bulk. A timed-out run answers invalid argument with how to narrow it.
- Values shown are counts, distinct installations, durations and rates. Group values are device input (release names, device models, tags, span descriptions already redacted at intake) and are shown as plain text.
- Saved queries are private to the member who saved them (their identity ID is part of every read and delete), capped at 20 per app and 2 KiB each, with forced row security, the tenant, purge and app-live policies, and deletion when the member leaves the organization.

## U7: dashboards (2027-01-01)

- Dashboards are shared inside the organization: reading needs `monitoring.read`; creating, saving, duplicating and deleting need `issues.manage`, and each change is audited (`dashboard.create`, `dashboard.update`, `dashboard.delete`, with denied attempts recorded). Another organization's app answers not found.
- Every widget is checked as an Explore query when the dashboard is saved (ADR-0047), and runs through `RunExplore` with its limits and timeout; a dashboard adds no query of its own over monitoring data. The page filters add only `release:`, `channel:` and `platform:` terms, which the parser checks like any other.
- A save names the version it read and is refused when someone saved since, so a member can't silently overwrite another's edit. Widgets are capped at 24 and 16 KiB per dashboard, dashboards at 50 per app; the table has forced row security with the tenant, purge and app-live policies, and customer-api may update only the editable columns.

## U8: monitors (2027-01-01)

- Monitors belong to an app. Reading them and their history needs `monitoring.read`; creating, saving, muting and deleting need `issues.manage`, and each change is audited (`monitor.create`, `monitor.update`, `monitor.delete`, with denied attempts recorded). A save names the version it read. Another organization's app or monitor answers not found.
- Targets are checked on every save: members must be in the organization with a role that reads monitoring, and endpoints and Slack channels must be the organization's own. When a monitor fires, `monitor_fire()` queues only targets that still exist, and the email worker checks the recipient's role before each send as it does for other alerts. `GetMonitorTargets` names webhook endpoints by host only, so members who can't manage webhooks never see their URLs.
- Slack channels are added and deleted by owners and admins (`webhooks.manage`, audited as `slack.create`, `slack.delete`). The URL must match `https://hooks.slack.com/services/…`, so a channel can't point the worker at another host. It is sealed with the webhook key (the channel ID as additional data), never returned, and checked again by the egress guard before each post. An integration test confirms it isn't stored in clear.
- The worker evaluates monitors in each organization's tenant transaction, one savepoint per monitor, so a slow or failing monitor affects only itself. Number monitors reuse Explore's SQL with its 5-second timeout and a filter compiled by the same parser when the monitor is saved; the worker runs no parser of its own and no query text from the customer.
- The release guardrail is a `SECURITY DEFINER` function, `monitor_pause()`, that runs in the tenant context, only moves the app's active deployments to paused, audits each as `deployment.monitor_pause` by the system, and never rolls back. Resuming stays a member's action.
- Firings are kept 90 days and the per-issue quiet-period rows 8 days, deleted by the evaluator in each tenant. All five new tables have forced row security with tenant and purge policies, and the app tables have app-live policies.

Not built in U8: a Slack app with sign-in and per-user routing, alerts on errors as a number (issue monitors count every error instead), and a test send for Slack channels.

## S2: release health (2027-01-01)

- Release health is read with `monitoring.read` and written only by ingest (the errored flag and dirty days) and the worker (the counters). Another organization's app answers not found. Filters are checked: a period of 1 to 90 days, a known platform, a channel of at most 100 characters passed as a query parameter.
- Only sessions from verified installations and not from debug builds count, so a forged install ID can't move an app's crash-free rate.
- `app_release_installations` holds installation hashes (not IDs) for 90 days, with forced row security, tenant, purge and app-live policies. Deleting an installation's data (ADR-0036 §27) deletes its rows there and queues its days, so days still within the 8 days of session rows are recounted without it; older day totals keep it, as issue counts do.
- The worker claims dirty days across tenants but recounts each in the day's tenant transaction; the cross-tenant policy exposes only organization, app and day.
- The release page doesn't link the store release: store data needs `store.read`, which some roles that read monitoring don't have.

## S5: mobile vitals and performance issues (2027-01-01)

- Frame counts are accepted only on `ui.load` spans, only as a consistent set of whole numbers (slow and frozen at most the total, at most 864,000), so a device can't plant other data there. App start spans are bounded by the span rules (at most an hour); SDKs drop starts over a minute.
- Performance issues are made by the server from accepted spans: mechanism `performance` isn't in the list an SDK may send, so a device can't forge one. Their records hold the finding's type, a message built from the span's already redacted description and the span's trace reference, nothing else. They don't count toward the daily cap, but they only come from spans that did.
- The Performance tab reads span rows with Explore's 5-second statement timeout, at most 30 days, with `monitoring.read`; another organization's app answers not found. Vitals come only from sampled traces (tracing is off by default).
- The SDKs read the process start time from the OS (Android `Process.getStartUptimeMillis`, iOS `sysctl` `KERN_PROC_PID`) and frame durations from `FrameMetrics`, `CADisplayLink` or Flutter's frame timings; nothing from the screen's content.

## S6 slice a: messages, extra data, view hierarchy, country, device class, scrubbing rules (2027-01-01)

- `extra` is flat: at most 20 keys of 1 to 64 bytes, string values cleaned and redacted like log bodies (secret-looking keys become `[redacted]`), numbers and booleans as they are, anything nested dropped. The view hierarchy is decoded into a fixed shape, so any member a device adds (text included) is dropped; at most 1,000 views and 30 levels, and it is read only with `monitoring.sensitive`, like screenshots.
- `country` and `device.class` are the server's: a record that carries `country` is invalid, and a sent `class` is replaced. Country is looked up from the batch's address in the local country file only when the app records country (the OTA setting, on by default), and the address is never stored.
- Messages can't claim the `performance` mechanism; their level is one of five values, and a wrong one makes the record invalid.
- Scrubbing rules are set by owners and admins (`apps.manage`), audited as `monitoring.scrub_rules_set`, checked line by line, at most 50 rules and 4 KiB. Text patterns compile to RE2 expressions (linear time), so a rule can't make ingest slow. They run after the built-in redaction and apply only to records that arrive after a save.

## S6 slice b: files the app attaches, Dart obfuscation maps (2027-01-01)

- Files use the existing attachment slots: a slot opens only for an accepted record from an installation with a valid token, takes one upload within 7 days, and the file counts toward the app's attachment cap. An error names at most 3; a bigger list, an unknown type, a size outside 1 byte to 256 KiB or an empty name makes the record invalid.
- The worker keeps a file only if it matches its declared type: text must be UTF-8 without NUL, JSON must parse, an image must decode as its declared format and be at most 4,096 pixels a side, and it is drawn again, which drops metadata. Anything else is marked rejected and never stored.
- Files are read only with `monitoring.sensitive` and each read is audited as `monitoring.sensitive_read`. The event lists them only on a sensitive read. The console downloads the bytes from an RPC answer as `application/octet-stream` and never renders them in the page.
- Files are app data the customer chose to send. PatchPilot doesn't scan their contents, and built-in redaction and scrubbing rules don't apply to them. The SDK documentation says so.
- A Dart obfuscation map is uploaded with an API token that has `symbols:write`, like the other symbol files, and the worker keeps only the parsed name table. It renames types and frame names and never changes a message.

## S7: code links, release commits, ownership rules, tracker links (2027-01-01)

- No third-party credential is stored or used, and PatchPilot's servers never call GitHub, GitLab, Bitbucket or Jira. Repository and tracker links are built in the console and opened in the provider's own page, with `rel="noopener noreferrer"`.
- Code mappings and tracker targets accept only `https` URLs without user info, query or fragment, at most 512 bytes. Issue links accept only `https` URLs without whitespace, at most 2,048 characters and 20 per issue. The console renders them as links with `noopener noreferrer nofollow` and never fetches them.
- Commits come from the customer's CI with an API token that has `symbols:write`, like symbol files and build packages, and are audited (`monitoring.commits`). The CLI sends author names, never emails. Subjects and names are cleaned and cut to 256 and 128 bytes, and the console shows them as text.
- Ownership rules name members by email, and the server checks each email against the organization's members when the rules are saved. The worker sees only member IDs. Auto-assignment runs in `issue_auto_assign`, a `SECURITY DEFINER` function the worker may execute. It assigns only when the identity is still a member and the issue has no assignee, and it records the change with no actor.
- Code settings are set by owners and admins (`apps.manage`) and audited as `monitoring.code_settings_set`. Links are added and removed by members who triage issues (`issues.manage`), audited and recorded in the issue's activity. Reading any of it needs `monitoring.read`.
- The new tables follow the tenant, purge and app-live policies like every app table, and the organization and app purges delete them.

## S8: custom metrics (2027-01-01)

- Metric records are checked like other records: a name of at most 128 characters from a fixed set, three types, a finite value within ±1e15 (counters 0 to 1e9), eight units, and at most 10 tags with secret-looking keys redacted and values cleaned. Anything else makes the record invalid. Scrubbing rules apply to tags.
- Metrics are stored like spans: partitioned by retention and day, with tenant, purge and app-live policies and forced RLS on every partition, and deleted with an installation's data. Once the app's records of the day reach 40% of its cap, metrics are refused, as spans are, so a flood of metrics can't crowd out errors. Each SDK core sends at most 120 a minute and counts the rest.
- Explore and number monitors read metrics through the same parameterised query with the 5-second statement timeout. Filter values are bound as parameters, and tag keys are read with `->>`, never built into SQL.

## B2: iOS crashes and hangs, dSYMs (2027-01-01)

- No code runs at crash time. The Swift core reads MetricKit's diagnostics of past processes at a later launch, so there are no signal handlers or async-signal-safety concerns. It parses the payload JSON defensively: a payload that isn't JSON or has no stacks gives nothing, at most 50 frames, 20 threads and 128 images, and times are clamped to now.
- The reports carry addresses, binary names and UUIDs, never memory contents. Messages (termination reasons, Objective-C exception messages) are cleaned and redacted like other exception messages, and consent and monitoring rules apply as for any error.
- dSYMs never leave the customer's machine. The CLI uploads only line tables (function names, file paths and line numbers by address), as for Android native libraries, with a token that has `symbols:write`.

## S9: build sizes (2027-01-01)

- The build archive never leaves the customer's machine. The CLI reads it with Go's zip reader (entry headers only, no extraction or execution) and uploads a summary with a token that has `symbols:write`, audited as `monitoring.build_size`.
- The server checks summaries: three formats, sizes from 0 to 16 GiB, at most 20 categories and 50 files, and names cleaned and cut to 512 bytes. The body is at most 256 KiB. The console shows file names as text.
- PatchPilot hosts no installable builds. Distribution to testers stays with the stores through P10.

## S10: session replay (2027-01-01)

- Replay reuses A5's masked frames and adds no new capture path: the same masking runs on the device before any frame is kept, the same limits apply (480 pixels, one a second, a frame identical to the one before skipped), and frames live in memory until a segment is written. Recording needs the video option allowed by the build, the console and consent, the app's `startCapture()`, and a console rate above 0 (off by default).
- Ingest opens a replay slot only for a verified installation, with video on and a rate above 0. A segment is at most 30 frames and 2 MiB, and a session at most 60 segments (30 minutes). The worker decodes and draws every frame again, so no device bytes are stored as sent. Stored replay counts against a cap per plan over 14 days, separate from the screenshot cap, and an upload past it is refused.
- Listing recorded sessions needs `monitoring.read`. Their frames are fetched a segment at a time with `monitoring.sensitive`, each fetch audited as `monitoring.sensitive_read`, and sent as bytes inside an RPC answer, never as a URL the browser could open. Segments are deleted after 14 days, with the installation's data, by the app's purge, and with the app or organization.

## S11: user feedback (2027-01-01)

- Feedback is user input. Messages are cleaned, redacted like log bodies (card numbers, tokens) and cut to 4,000 characters. A name and an email are kept only when the user typed them, and an invalid email makes the record invalid. The console shows all of it as text.
- Feedback needs consent as logs do, comes through the same verified batch path, and counts toward the ingest cap. It is kept 90 days (the daily retention job deletes older rows organization by organization) and is deleted with the installation's data, by the app's purge and with the app or organization.
- Listing feedback needs `monitoring.read`. Names and emails are returned only when asked for, with `monitoring.sensitive`, and each such read is audited as `monitoring.sensitive_read`. Resolving needs `issues.manage` and is audited as `monitoring.feedback_status`.

## S13: UI profiling (2027-01-01)

- Profiles hold function names, classes, file names and line numbers of the app's main thread, never variables or memory. The sampler reads the stack with `Thread.getStackTrace()` from its own thread and runs no code in the sampled thread. It is off by default and runs only within sampled traces, at most 10 seconds and 1,000 samples a profile.
- The server checks every profile: a trace ID, 1 to 4,000 frames with names cut to 512 bytes, 1 to 1,000 samples with times that never fall, and stacks of 1 to 128 indexes that point into the frames. Anything else makes the record invalid. The stored body is at most 512 KiB. Profiles share the spans' 40% of the daily cap.
- Profiles are partitioned and protected like spans and deleted with the installation's data. Reading them needs `monitoring.read`, as stack traces do. Self time is computed over at most the newest 200 profiles in a period of at most 30 days, so a request can't scan without bound.
