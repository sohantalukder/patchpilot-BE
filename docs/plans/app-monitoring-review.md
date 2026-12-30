# App monitoring: faults found in plan version 2

Status: 2026-12-29. Five independent reviews read plan version 2, ADR-0036, `docs/spec/monitor-v1.md` and the P14 security note against this repository's code, the frontend repository and primary sources on the web. Each was told to find faults. This file lists what they found and the fix each needs. Nothing here is built. Plan version 3 (`docs/plans/app-monitoring.md`) is written from this list and the founder's answers to the three questions at the end: both frameworks from the start; readable errors, screenshot and video in the first release; a full replacement.

Sizes and rates in the capacity section are estimates from the review and have to be measured.

## 1. Faults that would lose data or break an app

| # | Fault | Fix |
|---|---|---|
| 1 | Dedupe in Valkey: when the insert fails after the IDs are marked, the retry is treated as a duplicate and the device drops the batch. Across midnight with Valkey down, records are stored twice. At 5 million records a day the keys need about 1 GB; Valkey has 256 MB and no eviction, and its failure takes every rate limiter with it | Dedupe in the insert statement over the last three day partitions, as `InsertEvents` does today. Record IDs are UUIDv7 |
| 2 | One out-of-range value refuses the whole batch. Legitimate values do this: an Android version name such as "4.2.0 (beta)", a Swift frame with line 0, a long C++ function name. The first is in the batch header, so that device never reports again | Validate per record, drop bad ones, answer with accepted, duplicate and invalid counts. Truncation rules for every field. Header strings are clipped, never refused |
| 3 | One error with 50 frames, 100 timeline entries and a raw trace can pass the 256 KiB batch limit and take 99 other records with it. Limits don't say whether they count bytes before or after unescaping | A cap per record, a stated shrink order, batches packed by encoded size, limits in UTF-8 bytes after unescaping |
| 4 | NUL bytes and lone surrogates, which JavaScript strings carry, are refused by PostgreSQL. The device would retry the batch forever | The SDK and the server both replace them with U+FFFD |
| 5 | The remote stop: an unregistered runtime gets the same answer as "monitoring off", so every device wipes its held crash reports. Its probe request is invalid by the spec. It arrives only after a batch and lasts one launch, so an SDK that crashes at start never hears it | The stop travels in the signed `/v1/check` answer, is saved with an expiry, and is read before any handler is installed. "Pause sending" and "wipe" are separate. The SDK disables itself after repeated launch crashes in its own code |
| 6 | Adding `monitoring` to `PatchPilot.embedded.json` makes shipped SDKs refuse the file, which turns OTA updates off (`Engine.kt:38-40`, `Engine.swift:22-30`) | A second file for monitoring config, or `embed` refuses when the installed SDK is too old |
| 7 | A launch crash is attributed to the wrong update: by the start that reads it, the OTA engine has rolled back. A crash before the first timeline write has nothing to join | `launchBundle` writes a session header (session, update, bundle digest, version, start time) in the same save as its state. The update ID also goes in the 128-byte process summary and in KSCrash's user info |
| 8 | Nothing ties the bundle inside a store build to its source map. The CLI has no store build step, `release register` sends no digest, and the spec has no digest field. Version and build collide across variants and rebuilds, which gives wrong file and line numbers that look right | The device hashes its embedded bundle once per binary and sends `bundleDigest`. A `patchpilot symbols upload` command hashes the built file. The docs give the Gradle task and the Xcode `SOURCEMAP_FILE` line the customer adds |
| 9 | Partition removal with `DETACH … CONCURRENTLY` inside a function can't run; PostgreSQL refuses it in a transaction | A `migrate partitions` command run as the owner role from a host timer, with a lock timeout, away from the backup. The worker keeps no schema rights |
| 10 | Log ingest shares delivery-api's one CPU and ten database connections with `/v1/check`. A flood starves update checks | A separate ingest container, role and pool in the same unit, shedding with 503. The load test floods ingest while timing `/v1/check` |

## 2. Faults in the design's logic

| # | Fault | Fix |
|---|---|---|
| 11 | Every count that steers an alert or a pause can be forged with invented installation IDs. Faked `ok` sessions hide a real crash rate from a customer who chose "pause" | `/v1/check` issues an installation token. Only verified installations that were offered the update count toward guardrails, crash-free rates and new-issue alerts. Unverified records are stored and marked. App attestation as an optional per-app signal |
| 12 | Sessions on hourly counters can't apply "no final status after 5 days counts as ok", can exceed 100% when a start record was dropped, and put a crash reported next launch in the wrong hour. The SDK already sends `session_start`, so the console would show two session counts | One session source. Store started, crashed and abnormal; ok is the remainder. Bucket by the session's start and update |
| 13 | Distinct installations can't be counted from hourly totals | Hashed membership tables per day, as `telemetry_installations` does |
| 14 | Ingest stores an error, then the worker is meant to sample it out, rewrite its frames and set its issue, with no way to find new rows and no right to delete | Errors go to an inbox table. The worker claims a row, symbolicates, groups, decides, writes the final event only if kept, and deletes the inbox row, in one transaction |
| 15 | Retention by deleting rows per organization inside 90-day partitions writes, deletes and vacuums most rows of Free and Starter plans. The claim that the worker can't delete a fresh row is false under this repo's policies | Partition by retention class, then by day; drop whole partitions. A restrictive delete policy if any delete grant remains |
| 16 | One session ID per batch doesn't fit a queue that holds several sessions and the previous session's crash | Session ID on each record, optional for background work |
| 17 | Redaction over every string turns build IDs and addresses into `[card]`, redacts keys such as `shipping_option` and `session_count`, and can't be written identically on three platforms. Device regex engines backtrack | A list of fields that are redacted, key matching on word boundaries, exact patterns in an RE2-safe subset published in the spec |
| 18 | The error model has one exception and one stack: no cause chain, no threads. ANR dumps and tombstones exceed the 32 KiB raw trace | Cause chains and threads in the record; raw OS reports uploaded as files and parsed on the server, which moves the attachment route to the Android crash phase |
| 19 | Grouping isn't a specification: the wrapper list doesn't exist, plan and spec disagree, the first-frame rule merges unrelated errors, and an error opens a second issue when its symbols arrive late | Rewrite with vectors. Group only after symbols are present or a waiting period has passed |
| 20 | No way for the protocol to grow: unknown members are refused and enums are closed, so a newer SDK meeting an older server loses crash reports, as ADR-0017 already recorded for device events | The answer advertises the protocol version; unknown members are ignored inside open maps; an unknown enum value drops the record, never the batch |
| 21 | Upload only happens inside `check()`, which runs when JavaScript calls it. A session's logs would arrive on the next launch | The monitor has its own send triggers: launch, background, record count, error |
| 22 | The 2-second launch block has no safe place to run, can't send while consent is pending, and is pointless once the engine has rolled back | Block only when the previous session is flagged as a launch crash, consent is granted and the update wasn't just quarantined. Customers can turn it off |
| 23 | Another crash SDK in the same app: the Hermes rejection tracker has one slot and the last caller wins, `ErrorUtils` has one slot, and KSCrash beside Sentry's own KSCrash fork is untested. The same failure is also reported twice (JVM handler and exit record, KSCrash and MetricKit) | Always call the previous handler. An option to leave native crashes to the other SDK. De-duplication rules in the spec. A gate test with Sentry and Crashlytics installed |
| 24 | The timeline file: one async native call and one fsync per log line isn't usable, a torn tail corrupts it, and on iOS the folder is unreadable before first unlock | A JavaScript ring flushed in batches to an append-only file with a checksum per record and no fsync |

## 3. Data that ends up where it must not

| # | Fault | Fix |
|---|---|---|
| 25 | In staging, or with `DEBUG_CAPTURE=full`, the first 64 KiB of every batch is copied into `ops.request_logs`, which staff read | The ingest handlers omit request and response bodies unconditionally |
| 26 | Nightly `pg_dump` keeps monitoring rows for 30 days past retention and past a deletion, and a restore brings erased installations back | Monitoring data is left out of the dump and the docs say it isn't backed up |
| 27 | The artifact store has no delete path and is copied to the backup bucket, so the 14-day attachment window can't hold, and source maps with full source sit beside public artifacts | A separate bucket with its own credential and lifecycle rule, not backed up |
| 28 | Support grants exclude telemetry beyond daily counts (ADR-0020), so "a support grant is the only path" is wrong | State that grants never cover monitoring |
| 29 | Every role holds `apps.read`, so Billing, Viewer and the MCP agent scope would read source excerpts, IP addresses and screenshots. Error text reaching an agent that can request deployments is a prompt-injection path | `monitoring.read` and `monitoring.sensitive`, a token scope kept out of MCP, audit of sensitive reads |
| 30 | Attachment upload needs only one forged error first, so it is open content hosting inside a tenant, with no format check and no takedown path | Upload needs a verified installation token and a one-time ID from an accepted error. The worker re-encodes images. Served as a stream with safe headers. A purge action |
| 31 | A stolen CI token can upload a second map for an existing bundle and control the file names and source shown in the console | A `symbols:write` scope, first write wins, the file's own ID checked against the declared key, an audit event per upload |
| 32 | Error text in alert email and Slack is an injection channel from PatchPilot's verified sender | Alerts carry issue number, type and counts, with no message text. Control and format characters are stripped at ingest |
| 33 | Deletion requested from the SDK by installation ID is unauthenticated | It needs the installation token, or creates a request the customer confirms |
| 34 | `user.id` is a direct identifier outside redaction, and the shared installation ID links monitoring to billing records | A keyed hash per organization by default, and a derived monitoring ID |
| 35 | "Pending" consent collects before consent with no time limit, including frames on disk | A hold limit, no screen capture while pending |

## 4. Statements in version 2 that are wrong

- KSCrash is not a drop-in: versions after 2.6.1 are SwiftPM only, React Native apps link statically, and a host app that already links KSCrash gets duplicate symbols. It has to ship as a separate package with namespaced source at a pinned tag.
- The privacy manifest list was wrong. The existing SDK already uses the disk-space API and a file timestamp, uses no UserDefaults, and ships no manifest at all. The manifest also needs collected-data declarations.
- "Its native cores already have the queue, the consent switch and the upload" is false. The existing queue rewrites and fsyncs its whole file on every add.
- Truncating an IP address does not make it non-personal, and CNIL's exemption is about audience measurement.
- Deletion requests go to the customer as controller; Article 11 was misread.
- The store disclosure the console generates is a minimum; it can't know what the app logs.
- Children's apps were not considered. They need a per-app switch that forces identifiers, location and capture off.
- A data processing agreement is needed for any customer with EU end users, and the mail and Slack providers become sub-processors if alerts carry error text.
- Apple's guideline 2.5.14 covers logging user activity, so taps and the timeline fall under it, not only screenshots.

Confirmed in this round: Metro's `composeSourceMaps` keeps `sourcesContent` and the function map from the packager's map.

## 5. Product and delivery

- Flutter, native Android and iOS and KMP get nothing until the last phase, which is one table row holding four SDKs. The protocol can't carry their records: it requires a runtime ID, and runtimes exist only for React Native apps. Their Health page would be empty because it is drawn per update.
- There is no onboarding design. A customer has about thirteen steps and one store review before any data, three of them with unnamed commands. Missing: the SDK's calls and an init sample, the default consent state, a test-error call, a setup checklist, a "symbols received" status, debug-build behaviour, and how staging and production data are told apart.
- The console section is four bullets. Missing: empty and setup states, one installation's or one session's errors and logs, filters by app version and channel, links between an update's page and its errors, event navigation, an app settings page (none exists), and the components (code viewer, stack list, hourly chart, image strip, filter bar).
- Names collide with what exists: staff "Logs" and "Crashes", update "Health", "Problems", the device "Timeline", "Insights".
- The first phase ships a warnings table. A first slice a customer would notice is readable errors with steps, device details, a test-error call and a new-issue email.
- The R8 port sits in a phase before any Java crash exists.
- Phases that need physical devices have no test plan: which phones, who runs them, what passes. The existing SDK has never run on a physical iPhone.
- "Video" as designed is one masked frame a second shown as a strip. With masking on, a banking app's strip is mostly grey boxes.
- Flag values and the data revision at the time of an error are not attached, though PatchPilot owns both.
- Unassigned: publishing five unpublished SDK packages, the public docs page that today promises no IP address, log or stack trace is collected, pricing for frameworks that produce no activations, a staff screen for ingest volume and the stop switch, alerts on the pipeline itself.

## 6. Capacity, estimated

The deployment unit has 4 vCPU, 8 GB and an 80 GB disk; PostgreSQL is capped at 1 GB with default settings. With 5 warning-or-worse logs and 0.05 errors per daily active installation:

| Daily active installations | Per day | 30 days | 90 days |
|---|---|---|---|
| 5,000 | 0.02 GB | 0.7 GB | 2 GB |
| 100,000 | 0.43 GB | 13 GB | 38 GB |
| 1,000,000 | 4.3 GB | 128 GB | 385 GB |

One PostgreSQL on this host holds a few apps of 100,000 or fewer. A single app with a million exceeds the disk in under three weeks. The daily cap needs numbers in the ADR, free-text search has to be limited to 24 hours under the 5-second statement limit, and M1 has to measure real row sizes, write-ahead log volume and `/v1/check` latency during a flood.

## 7. Three questions that decide the shape of version 3

1. Which app is the first real user, and what framework is it? If it is Flutter, the monitoring core is built once in the shared Kotlin and Swift SDKs with thin React Native and Flutter wrappers, as the Data SDKs are, and Flutter arrives in the first phase.
2. Which screen makes this worth having: a readable error with its steps and device details, or the screenshot and video? That decides whether capture is in the first release.
3. Is this a replacement for Sentry or Crashlytics, or a stability view for PatchPilot users tied to updates and flags? The second is a fraction of the work.
