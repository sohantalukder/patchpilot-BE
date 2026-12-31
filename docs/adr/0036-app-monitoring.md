# ADR-0036: App monitoring: logs, errors and crashes from customer apps (P14)

Status: Proposed 2026-12-29, third version, with the A0 gate. Written from plan version 3 (`docs/plans/app-monitoring.md`), which the founder approved on 2026-12-29 with its recommendations. Two earlier versions from 2026-12-28 are replaced; `docs/plans/app-monitoring-review.md` lists the faults that ended the second. Amends ADR-0006, ADR-0007, ADR-0011, ADR-0017 and ADR-0020.
Date: 2026-12-29

## Context

Device events (ADR-0017) say that an update was downloaded, started or rolled back, and nothing about why. The founder asked for PatchPilot to catch an app's logs, errors and crashes and show them in the console, in its own storage, with the code that caused each error, what the app was doing, the device and app details, and as options a screenshot, a short video, the IP address and the location.

Founder decisions:
- 2026-12-28: dependencies `go-sourcemap`, a GeoIP reader and KSCrash accepted; the IP option has two levels with the full address available; pausing a rollout on crash rate is the customer's choice; the hosting region depends on the customer; pricing is to be fair.
- 2026-12-29: React Native and Flutter both from the start; readable errors, the screenshot and the video in the first release; the goal is a full replacement for Sentry and Crashlytics; the plan's recommendations accepted, which fixes the record caps of point 16, the `monitoring.sensitive` roles of point 24 and hashed user IDs by default.

## Decision

### SDK

1. **One monitor core in Kotlin and one in Swift, with thin wrappers** for React Native and Flutter, the way the Data SDKs are built (ADR-0029). Native Android and iOS apps call the core directly. The OTA engine's event queue is not reused.
2. **A separate package and a separate embedded file.** `PatchPilotMonitor.embedded.json` is written by `patchpilot monitor embed`. `PatchPilot.embedded.json` is not changed, because shipped SDKs refuse unknown keys in it and turn updates off.
3. **Settings, the stop switch and an installation token come from a config call** (`docs/spec/monitor-v1.md`). The saved answer is read before any handler is installed. The core also disables itself after three starts in a row that ended in its own start-up.
4. **Every record names the code that ran**: app version and build, and for React Native the update ID and the bundle's SHA-256, for Flutter the Dart build ID. The React Native wrapper hashes the embedded bundle once per binary. A session header with these is saved when the bundle is chosen.
5. **Its own queue and send triggers**: at launch, on going to the background, by record count and at once for an error. The timeline is an append-only file with a checksum per record, flushed in batches.
6. **Consent has three states.** Pending holds records for at most 7 days and never captures the screen. Capture also needs the build flag, the console setting and a start call from the host app.
7. **Handlers always call the one installed before them**, and an option leaves native crashes to another crash SDK.
8. **Native crashes (Release 2).** iOS: KSCrash as namespaced source at a pinned tag inside the monitor package, with MetricKit as a second source. Android: the JVM handler and `ApplicationExitInfo`, with raw OS reports uploaded and parsed on the server. The update ID travels in the 128-byte process summary and in KSCrash's user info.
9. **Screenshot and video** share one capture and masking layer per platform, native for React Native and native apps and in Dart for Flutter. Masking happens before a frame is written, and a frame is dropped when masking can't be trusted. Web views, video, camera previews and secure fields are always masked.

### Protocol

10. **`monitor-v1`**, PatchPilot's own. Records are validated one by one; the answer counts accepted, duplicate, invalid and refused. Limits are bytes after unescaping, with a cap per record and a shrink order. Unknown members are ignored inside open maps, an unknown enum value costs one record, and the server advertises its protocol versions. A batch names an app and platform; no runtime ID is needed, so every framework can send. Sentry envelopes are not accepted.
11. **Redaction on the device and again on the server**, over a fixed list of free-text fields, with word-boundary key matching and patterns from an RE2-safe subset, proven by shared vectors.

### Server

12. **`ingest-api` is a new binary and container** in the deployment unit, with role `pp_ingest_api`, its own small pool and a concurrency limit that sheds with 503. Its handlers never let a body reach the ops request log.
13. **PostgreSQL is the authority for duplicates and caps.** Duplicates are refused in the insert statement over the last three day partitions. Valkey holds rate limits only.
14. **Logs and sessions are stored directly; errors go to an inbox.** For each inbox row the worker symbolicates, groups, decides whether to keep the event, updates counters and deletes the row in one transaction. Symbolication and monitoring alerts have their own River queues.
15. **Tables are partitioned by retention class, then by day.** Retention drops whole partitions. `migrate partitions`, run as `pp_owner` from a host timer with a lock timeout, creates 14 days ahead and drops expired ones; an alert fires below three future days. No runtime role holds DDL rights, and no SECURITY DEFINER function does DDL. Each partition gets RLS enabled and forced and no grants of its own.
16. **Caps.** Daily records per app: Free 10,000, Starter 100,000, Pro 500,000, Business 2,000,000, with a share reserved for errors and sessions. New issues per app per hour are capped, with one overflow issue. Attachments: 14 days and 1 GB per app. The A1 load test corrects these numbers. Refused records are counted and shown.
17. **Sessions** are a row each for 8 days, then counters by start hour and code version. **Installations affected** come from hashed membership tables per day.
18. **Grouping** uses three hashes per error (app, system, value) in `app_issue_hashes`, by the rules in the spec. An error waits up to 10 minutes for a missing symbol file.
19. **Symbol files**: source maps are preprocessed at upload into a lookup; R8 mappings are applied by a Go port of `rust-proguard`; native debug files are converted in the CLI by a helper built from pinned source in PatchPilot's release pipeline and shipped inside the CLI archive. Upload needs the token scope `symbols:write`; the first upload for an ID wins; the file's own ID is checked; every upload is audited.
20. **Attachments and symbol files live in a separate bucket** with its own credential and lifecycle rule. That bucket and the monitoring tables are not in the nightly backup.
21. **Verified records.** A record with a valid installation token, from an installation first seen before its code version was first reported, is verified. Only verified records count toward crash-free rates, guardrails and new-issue alerts. App attestation can be required per app for a pausing guardrail.
22. **Alerts** carry the issue's number, error type and counts, never message text, and are capped per rule per hour.
23. **IP address and location.** The address is truncated before the lookup in DB-IP's local file unless the full level is on, and stored on error records only when the IP option is on. Rate-limit keys use a keyed hash.

### Access and privacy

24. **Permissions.** `monitoring.read` (all roles that hold `apps.read` except Billing) for issues and logs. `monitoring.sensitive` (owner, admin, developer) for IP addresses, user IDs, source excerpts and attachments; those reads are audited. `issues.manage` (owner, admin, developer, release manager) for issue states. None of them is in the MCP agent scope.
25. **Staff have no access.** `pp_admin_api` has no grant, and support grants (ADR-0020) do not cover monitoring data. Staff see ingest volume per organization as counts and can set the stop switch.
26. **User IDs are stored as a keyed hash per organization** unless the customer turns that off. Monitoring stores a keyed hash of the installation ID, so its records don't join to billing records by ID.
27. **Deletion** of an installation's data from the console (owner, admin) or from the SDK with the installation token. Counts already added to an issue stay.
28. **A children's-app switch per app** forces identifiers, location and capture off.
29. **Each iOS SDK ships a privacy manifest** with the API reasons it uses and the data types collected. Free storage is never sent from iOS.
30. **Region.** Nothing assumes one; the unit can be stood up where a customer needs it.

### Order

31. Four releases, by the plan's section 8: readable errors with screenshot and video for React Native and Flutter; native crashes and health; logs, alerts and the guardrail; the remaining replacement items.

## Amendments to earlier decisions

- ADR-0006 §7 said events are partitioned only after measured need. Monitoring tables are partitioned from the start, because their retention is dropping partitions.
- ADR-0007 §6 and ADR-0017 §1 still describe device events. Monitoring records may hold what the customer's app logged and the options above.
- ADR-0011: the unit gains the `ingest-api` container.
- ADR-0020: support grants do not cover monitoring data.

## Options not taken

- **Monitoring inside the OTA SDK and its embedded file**: breaks shipped SDKs and links a crash handler into every OTA customer.
- **Ingest on delivery-api**: a log flood would take the CPU and connections that update checks need.
- **Dedupe in Valkey**: loses batches after a failed insert and needs more memory than Valkey has.
- **Deleting rows per organization for retention**: most rows of the short plans would be written, deleted and vacuumed.
- **Partition management in a SECURITY DEFINER function**: `DETACH … CONCURRENTLY` can't run in a transaction, and DDL rights would reach a runtime role.
- **Whole-batch rejection**: one odd version string would silence a device for good.
- **Sentry-compatible ingest, Sentry's Symbolicator, OS crash reports alone on iOS, our own signal handlers, on-device video encoding, a hosted GeoIP API**: as in the plan's review history.

## Consequences

- A fifth binary to build, deploy and watch, and a second bucket.
- Monitoring data is not backed up. A lost database loses it.
- PatchPilot stores personal data about its customers' end users once a customer turns this on. The customer discloses it and gets consent where needed. A lawyer's reading, a data processing agreement and a rewrite of the public SDK page are needed before any customer's real users send data. No compliance claim follows.
- Until Release 2, native crashes are not caught.
- Forged records remain possible for an attacker who registers installations ahead of time; attestation is the answer for customers who need more.
- One PostgreSQL on the current unit holds a few apps of about 100,000 daily active installations (an estimate; A1 measures it).
- KSCrash runs handlers inside the customer's app.

## Verification

A0 is documents only. The contract file for `ingest-api`, the decoder and the first vectors come in A1 with their code. Each phase's tests are in `docs/security/p14-app-monitoring.md`.

## Implementation notes, phase A1 slice 1 (2026-12-30)

Choices made while building `ingest-api`, where this record left room or where the code differs from it:

- Duplicates are found in one table, `monitor_record_ids`, partitioned by arrival day and kept four days, instead of in each kind's own table. One statement claims a batch's IDs over the last three days. It works the same for errors after the worker has deleted their inbox rows, and two same-day retries racing each other collide on its primary key. Batch IDs go in the same table, which makes `dropped` counts idempotent.
- An app with no settings row is paused: monitoring stays off until the customer turns it on. A known app gets a token even while paused, so its devices are verified from the day it is turned on.
- Daily counts are written in the batch's own transaction. Adding them up in memory and flushing every 10 seconds waits for the A1 load test to show it is needed.
- The per-installation limit runs after the body is parsed, because the installation ID is in the body. The per-address limit runs before.
- Rate-limit keys are an HMAC under a key derived from `MONITOR_KEY`, not the platform limiter's plain SHA-256, which can be reversed for IPv4 addresses.
- `MONITOR_KEY` is the only secret; the token, installation-hash, user-hash and limit keys are derived from it. Rotating it makes old tokens invalid, so records are unverified until each device's next config call, at most an hour later.
- Stops match the record's own session for the app version, `device.osVersion` exactly for the OS, and `name@version` for the SDK.
- Location is always dropped and the client address is never stored, until those options exist in the settings.
- The decoder is Go's `encoding/json/v2`: it refuses duplicate member names and turns lone surrogates into U+FFFD. The request, a record, an exception and a frame refuse unknown members; `sdk`, sessions and `code` ignore them, so a newer SDK can add fields without losing a batch.
- Limits the spec didn't give, chosen here: a thread holds at most 50 frames, an image ID is 8 to 64 lowercase hexadecimal characters, and the trace lines redaction leaves alone are frame lines (`at …`, `#NN …`) and the Dart header lines. The trace rule has vectors; the spec gains all three when it is next revised.

## Implementation notes, phase A1 slice 2 (2026-12-30)

- `ingest-api` is served on its own host, `ingest.<domain>`, so a CDN or WAF can limit it apart from update checks. It is on the backend and edge networks only, with no route out and no object store.
- `migrate` runs `up partitions` on every start, so a new unit can store records at once. The host timer runs `migrate partitions` daily at 00:20 UTC.
- ingest-api reports `patchpilot_monitor_partition_days_ahead` from the system catalogs, and `MonitorPartitionsLow` fires below 3 days. The gauge lives in ingest-api because `migrate` has no long-running process to scrape.
- Load test (`docs/ops/load.md`): one ingest-api with 1 CPU stores about 21,000 records a second and sheds past that. Update checks never failed beside the flood; their p95 rose from 1.4 ms to 6.4 ms at 16,000 records a second and to 52 ms at saturation. Daily counts stay in the batch's transaction.
- The caps of §16 hold for throughput and not for disk: about 375 bytes per stored log means a Business app at its cap for 90 days holds about 67 GB, and a Pro app about 17 GB. Open for the founder: lower caps for the 90-day class, a per-organization storage limit, or a smaller log share for paid plans.

## Implementation notes, phase A1 slice 3 (2026-12-30)

- The Kotlin core is a module of `sdk/kotlin`, `patchpilot-monitor`, with Android and JVM targets only. iOS apps, KMP apps' iOS side and the wrappers' iOS hosts use the Swift `PatchPilotMonitor` library, as §1 says. Neither depends on the data SDK.
- Each core has its own small JSON reader, copied from the data SDK's. That is the debt ADR-0029 point 4 already records, now one copy larger.
- Redaction on the devices uses scanners for the JWT, PEM and card rules and platform regular expressions for the rest, with RE2's `\b` and `\s` written as ASCII classes and possessive or bounded repetition. The spec's sentence on backtracking engines now says this, and each core has a timing test on hostile 32 KiB inputs.
- The queue is one file per record, named by time and a per-process sequence so records written in the same millisecond keep their order. The timeline is one append-only file with a CRC-32 per line.
- iOS can't tell a debug build from inside a library, so the app passes `debugBuild` (the wrappers will pass it for their apps).
- What this version catches: uncaught JVM exceptions on Android and the JVM, and what the app or a wrapper reports. Native crashes on both platforms stay in Release 2. The capture flags are read and saved, but nothing captures the screen or taps yet.
- `sendTestError` sends type `PatchPilotTestError` with the fingerprint `patchpilot-test-error`, which the Setup screen will look for.

## Implementation notes, phase A1 slice 4 (2026-12-31)

- The React Native wrapper is `sdk/react-native-monitor` (`@sohantalukder/patchpilot-react-native-monitor`, a TurboModule like the data wrapper) and the Flutter plugin is `sdk/flutter/patchpilot_monitor` (Pigeon, like `patchpilot_data`). Both call the cores and add no engine of their own. They send `sdk.name` `react-native` and `flutter`.
- `captureError` in both wrappers sends the error's type and message, its cause chain in JavaScript (up to 8), and the platform trace as `rawTrace`, with no frames. Frame parsing and the uncaught JavaScript and Dart handlers are A2. The React Native wrapper does not yet hash the embedded bundle (F8); that comes with A3's maps by bundle digest. The Flutter plugin reports `NativeRuntime.buildId` as `dartBuildId` when the runtime has one (AOT builds).
- The Android core's activity counter is clamped at zero. A wrapper starts the core after the first activity has started, so before the clamp the count went to -1 and `onBackground` never ran.
- The Setup checklist reads two times that ingest-api now writes on the settings row (migration 00047): `sdk_seen_at`, at most once an hour per app on a config call, and `test_error_at`, when an accepted error carries the fingerprint `patchpilot-test-error`. Consent is read as "a record was stored", because devices send only with consent; that is the first day `monitor_ingest_daily` counts an accepted record. A forged config call or test error can tick a step; it changes nothing else.
- Neither mark is written while an app has no settings row, so a device that called before the customer ever turned monitoring on leaves no trace.
- `customer.v1.Monitoring` holds `GetMonitoringSetup` (`monitoring.read`, every role but billing, §24) and `SetMonitoring` (`apps.manage`, owners and admins, audited as `monitoring.set_on`, `_paused`, `_off`). API tokens can't call either. The console's Setup screen offers on and pause; off, which makes devices delete their queue, waits for the Settings screen.
- The symbol-files step of the plan's checklist joins with A3, when there are symbol files.

## Implementation notes, phase A2 (2026-12-31)

- The worker drains the inbox on its own River queue, `monitor`, every 5 seconds with one worker, so issue numbers (max + 1 per app) can't race and OTA jobs never wait behind it. It finds which organizations have waiting errors through a select-only worker policy, then works inside each organization's tenant transaction: up to 200 errors per organization per run, all in one transaction. A row it can't read is logged and dropped rather than blocking the rest.
- Grouping follows the spec's version 1 in `internal/domain/monitor/group.go`. Its vectors were produced by a second implementation written from the spec alone (Python), and they caught two normalization faults before release: an apostrophe paired with the next quote, and compressed IPv6. Both readings now agree.
- No error waits for symbols yet. That hold arrives with symbol files in A3; until then a Hermes release error groups by its value and is marked unsymbolicated, and the first symbolicated error with the same normalized message claims its issue (rule 3).
- Sampling keeps an issue's first error and at most 20 a UTC hour; everything is counted. The cap on new issues is 100 an app a UTC hour, with one overflow issue that records no hashes.
- Installations affected come from `app_issue_installations`, one row per issue, installation and UTC day, partitioned by day and kept 90 days. Kept events are partitioned like log records. Hourly counts are a plain table the worker prunes after 90 days.
- `issue.created` is a new alert event type (webhooks and email), emitted only for an issue a verified error opened. Email recipients need `monitoring.read`. The data holds the app, number, error type and platform.
- Permissions: `monitoring.sensitive` (owner, admin, developer) and `issues.manage` (owner, admin, developer, release manager), as point 24 says. In A2 the only sensitive field is the user ID hash; addresses, source excerpts and attachments come later.
- Deletion: `POST /v1/monitor/delete` needs the installation's token (401 otherwise); the console's delete needs `apps.manage`. Both queue a row in `monitor_deletions`; the worker deletes the installation's logs, sessions, kept events and waiting errors within a minute. Issue counts and the per-day installation rows stay, as point 27 says. The SDK forgets the installation once the server accepts, and starts a new one.
- The SDK treats a `400` from delete as done, so a malformed request can't stop monitoring on a device for good; the server then deleted nothing.
- The issue list filters by state, platform, app version (from kept events) and verified only. Filters by update, channel, OS and device, named in plan §7, are not built yet.
- The React Native wrapper's fatal capture is a synchronous TurboModule call, so the error and the `crashed` session are on disk before React Native's own handler can end the process. Promise rejections are captured in release builds only, because the Hermes rejection tracker has one slot and LogBox uses it in development.
- Found on the emulator: React Native rethrows a fatal JavaScript error as `com.facebook.react.common.JavascriptException`, which the Kotlin core's JVM handler then recorded as a second issue. The spec's duplicate rule now holds on Android: once a wrapper has reported a fatal error, the JVM handler leaves that one class out and still calls the previous handler. iOS's `RCTFatalException` waits for native crash capture in Release 2.
- The test error's frames on Android began with the runtime's own `VMStack` and `Thread.getStackTrace` frames, so its culprit read `getStackTrace (Thread.java)`. Both are dropped now.
- Grouping ignores line numbers, so two different errors thrown from the same anonymous closure group together, as the spec says. The demo apps show it: the Flutter demo's captured and uncaught errors share an issue.

## Implementation notes, phase A3 (2026-12-31)

- Source maps are uploaded like artifacts: `POST /v1/apps/{app}/symbols` (token scope `symbols:write`) presigns a PUT to the staging bucket, `complete` queues the worker, which checks the declared length and SHA-256, parses the map and writes a compact lookup (gob, gzipped) to a new monitoring bucket, `pp-monitor`, with its own credential and never backed up. The first map for a bundle wins (a unique index on processing and ready rows); every upload is audited.
- A map is keyed by the bundle's SHA-256, which the CLI computes over the built file and the device reports as `bundleDigest`. A source map has no ID of its own to check, so the server can't prove a map belongs to its bundle; first-write-wins, the scope and the audit are the controls, as point 19 allows for this kind of file.
- The parser is PatchPilot's own VLQ decoder rather than `go-sourcemap`: it needs a serializable lookup and hard limits while parsing (64 MiB, 100,000 sources, 1,000,000 names, 5,000,000 segments, 32 MiB of kept source text). Only the app's own sources keep their text, for excerpts; `node_modules` text is dropped. It was fuzzed for 90 seconds under a 512 MiB memory limit, 6.7 million inputs, with no failure.
- Source paths lose the build machine's folders when the map is parsed: a library file keeps the path from `node_modules/` on, an app file the path below the app files' common directory. A real React Native map names `/Users/<name>/…`.
- The worker reads JavaScript bundle frames (`.bundle`, `.jsbundle`, `.hbc`) with the lookup for the session's bundle, so an error from an OTA update is read with that update's map and one from the store build with its own. Rewritten frames carry up to three lines of source either side, shown only with `monitoring.sensitive`.
- An error whose map is missing, for a bundle first reported within the last day, waits in the inbox up to 10 minutes (`held_until`), then is grouped as sent and marked `missing` with the bundle's digest; one with no digest is marked `no_digest`. A map uploaded later doesn't rewrite stored events; the next errors join the old issue by rule 3.
- The React Native wrapper reports the bundle: the OTA engine's launched update (a new `launchedUpdate()` accessor in the OTA SDK, read by reflection so apps without it link nothing) or a SHA-256 of the embedded bundle, cached per binary. The cores now keep the session's code across later sessions in the same process; before, a session started after 30 seconds in the background lost it.
- `patchpilot symbols upload` and `symbols check`; `patchpilot bundle` composes Metro's and hermesc's maps, and `update create` uploads the composed map under the update's bundle digest. A token without `symbols:write` only warns there.
- Dart in a default release build (not obfuscated) is already readable: function, file and line, with the Dart build ID. Obfuscated and split-debug-info builds wait for the symbol helper in B1.
- Organization and app purges delete each source map's staged upload and stored lookup before the rows.

## Implementation notes, phase A4 (2026-12-31)

- An error record names its screenshot (`screenshot`: an ID, the size and the masks), and the JPEG follows in `POST /v1/monitor/attachments/{id}` once the record is accepted. ingest-api opens a slot only for a kept error of a verified batch while the app's screenshot option is on; the slot takes one upload within 7 days, checked and filled in one statement. The upload carries only the installation token, whose MAC already names the organization, app and installation.
- The raw upload waits in `app_attachments.raw` (at most 1 MiB), so ingest-api needs no bucket credential at all. The worker decodes it with limits (the header first, at most 1,280 by 1,280, the size the record declared), draws it again as a new JPEG, which drops every metadata segment and trailing byte, and writes `attachments/<org>/<app>/<id>.jpg` to the monitoring bucket.
- The worker marks a slot for deletion when its error isn't kept, with an installation's data, after 14 days (slots after 7), and on a purge; one job deletes the object and the row. App and organization purges delete the objects first. The bucket also gets a 15-day rule on `attachments/` as a backstop: a SeaweedFS TTL in `make dev`, an R2 lifecycle rule in production (`production.env.example`). Source map lookups have no such rule.
- customer-api reads screenshots with a new read-only identity limited to `attachments/` (`pp-monitor-read`). `GetScreenshot` returns the JPEG inside the RPC answer, so the browser never receives it as a page or from the bucket's origin; the console shows it as a `data:` image. Plan point 21's "served as a stream with safe headers" is met this way: there is no response a browser could render as a document.
- Cap: 1 GiB of stored screenshots per app over 14 days; past it an upload gets 409 and the device deletes the file.
- Capture is native for native and React Native apps: Android copies the resumed activity's window with `PixelCopy` (Android 8 and later; nothing below), iOS draws the key window's hierarchy. Masks come from the view tree before and after the pixels are read, and a difference drops the screenshot. Flutter captures in Dart from a `MonitorScreen` widget, masks from the render tree, and passes a PNG to the core, which turns it into the same JPEG form; the native capture is off in Flutter apps.
- Masked by default: text (including React Native's `PreparedLayoutTextView`, a ViewGroup, and its iOS text views), inputs and images. Always: secure fields, web views, video and camera surfaces, and an Android window with `FLAG_SECURE` as one `window` mask. `mask(view)` / `MonitorMask` cover a custom-drawn view; `unmask` lifts the default for a view's subtree. Android's `Switch` is a `TextView`, so switches are masked as text; that errs on the safe side.
- Per-app unmasking (plan §3.3) isn't built; only per view. React Native has no per-view mask or unmask yet, because the core can't see RN's `nativeID` without depending on React Native.
- The SDK keeps at most 5 waiting screenshots, sends one only after its record left the queue, and deletes it on any final answer, after 7 days, on refused consent, on `off` and with `deleteData()`. A fatal error's screenshot is written before the process ends; capture waits at most 500 ms for the main thread.

## Implementation notes, phase A5 (2026-12-31)

- Frames are separate JPEGs (at most 480 pixels on a side, quality 50), never a video file encoded on the device, as point 9 and the plan's "not planned" list require. An error names them in a `frames` member (each frame's time before the error and size), and the bundle follows in the same `attachments` call with `Content-Type: application/vnd.patchpilot.frames`: each frame as a 4-byte big-endian length and the JPEG. At most 30 frames, 30 seconds and 2 MiB.
- The ring is in memory only, one per process: Kotlin and Swift cores tick once a second (a `PixelCopy` or hierarchy draw at the frame size) while the app is in the foreground and frames are allowed, and skip a frame identical to the one before. Flutter keeps its ring in Dart and passes the frames with the error; a tick that would overlap a slow capture is skipped, so a debug build keeps one frame every two seconds or so. A fatal error writes its bundle before the process ends. The ring empties at each error, on `stopCapture`, in the background, on refused consent and with `deleteData`.
- Frames reuse the screenshot slot (`kind` `frames`, with each frame's size in `frame_sizes`); a slot takes only an upload of its kind. The worker splits the bundle, checks the count and every size against the record, redraws each frame and stores the bundle in the same format under `attachments/…/<id>.frames`. Frames share the screenshot's cap, retention, purge and deletion paths.
- The console's option is `capture_video` (`SetVideoCapture`, audited as `monitoring.video_on` and `_off`); `GetFrames` returns the JPEGs inside the RPC answer, oldest first, with `monitoring.sensitive` and an audit. Frames carry no masks of their own; the outline belongs to the screenshot.
- No capture-cost threshold was set in A0, so none is enforced; the ring's cost is one masked capture a second while frames are on, measured on no phone yet.

## Implementation notes, phase B1 (2027-01-01)

- Android exit records come from `ApplicationExitInfo` (Android 11 and later). At every session start the Kotlin core writes the session ID as the process state summary; at the next start it takes exits newer than the last one it handled whose summary names the session in `session.json`, and records an error for each with the exit's time, that session and its steps, then a `crashed` (or, for an ANR, `abnormal`) session status. `REASON_ANR` becomes `osAnr`, `REASON_CRASH_NATIVE` and `REASON_CRASH` become `osCrash`. A Java crash is skipped when the JVM handler or a wrapper already wrote a fatal error for that session, which is the spec's de-duplication rule applied on the device.
- The OS report travels as raw bytes, as point 8 decided: the ANR trace (cut at 2 MiB) or, from Android 12, the protobuf tombstone (dropped past 2 MiB), named by a `report` member and sent through the `attachments` call with its own content type. It uses the screenshot slots with kinds `anr` and `tombstone`, but needs only monitoring on (no capture option) and doesn't count against the attachment cap.
- The worker holds an error with a report until the report arrives, looking again every 15 seconds and giving up 10 minutes after the error arrived. It parses the ANR text (thread blocks, `at` lines, `native:` lines with build IDs) or the tombstone with `protowire` against AOSP's `tombstone.proto` field numbers, keeps threads, frames, images, the signal and the abort message, and deletes the report row in the same transaction that groups the error. Registers, memory dumps, mappings, open files and the log buffer are never stored.
- Amends point 19: R8 mappings are keyed by the app build (Android `versionCode`) the session reports, because R8 puts no map ID in stack traces. The R8 port reads line ranges, inline chains, `sourceFile` metadata and synthesized members; outlines and `rewriteFrame` are not applied yet.
- Amends point 19: native files are converted by the CLI itself with Go's `debug/elf` and `debug/dwarf` into a gzip text line table (`internal/nativelines`), so there is no separate helper binary to build, pin or ship. It reads the GNU build ID, DWARF subprograms (or the symbol table) and line rows; inlined frames are not expanded and C++ names stay mangled. The same table serves Flutter's `--split-debug-info` files: the worker turns a `build_id` and `virt` addresses in an obfuscated Dart trace into frames. Obfuscated Dart type names are not read back.
- A missing R8 mapping or line table doesn't hold an error, unlike a missing source map: it is grouped from what it has. An error whose report never came is grouped as the device sent it, with no frames.
- The console shows the event's threads under the cause chain (`IssueEvent.threads`, RPC package 0.23.0) and lists every symbol file kind with its debug ID.
