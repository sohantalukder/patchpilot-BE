# App monitoring: logs, errors and crashes from customer apps

Status: plan version 3, 2026-12-29, approved by the founder the same day with its recommendations. Phase A0 is written. No code exists. It replaces version 2, whose faults are listed in `docs/plans/app-monitoring-review.md`; fault numbers below (F1 to F35) point there. ADR-0036, `docs/spec/monitor-v1.md` and `docs/security/p14-app-monitoring.md` were rewritten from this plan on 2026-12-29.

## 1. What the founder decided

- PatchPilot catches a mobile app's logs, errors and crashes and shows them in the console, in its own storage. Each error shows which code caused it, what the app was doing, and the device and app details that help (2026-12-28).
- Screenshot, video, IP address and location are options the customer chooses (2026-12-28).
- Dependencies accepted: `go-sourcemap`, a GeoIP reader, KSCrash. The IP option has two levels with the full address available. Whether a falling crash-free rate pauses a rollout is the customer's choice. The hosting region depends on the customer. Pricing is to be fair (2026-12-28).
- React Native and Flutter both from the start. The first release has readable errors, the screenshot and the video. The goal is a full replacement for Sentry and Crashlytics (2026-12-29).

The goal is the largest of the options offered. This plan reaches it in four releases, so that each one is usable and testable before the next begins.

## 2. Shape of the system

```
app ──> monitor SDK (shared Kotlin and Swift core; React Native, Flutter wrappers)
          │  logs, errors, sessions, attachments
          ▼
      ingest-api (new container, own database role and pool)
          │  logs and sessions: stored directly      errors: inbox
          ▼
      PostgreSQL (partitioned by retention class and day)  ◄── worker: symbolicate, group, count, alert
          ▲
      customer-api ──> console: Stability (Issues, Sessions and devices, Logs)
      CLI: symbols upload, symbols check
```

Three choices set the shape, and each answers faults from the review:

1. One monitor core, written once in Kotlin and once in Swift, with thin wrappers. This is how the Data SDKs are built (ADR-0029). React Native and Flutter get every feature in the same phase, and a native Android or iOS app can call the core directly. The existing OTA engine's event queue is not reused: it rewrites and syncs its whole file on every add.
2. Ingest runs in its own container, so a log flood can't take CPU or database connections from update checks (F10).
3. Monitoring is a separate SDK package and a separate embedded config file. An OTA customer who doesn't want it links no crash handler, and a shipped OTA SDK never sees a config key it would refuse (F6).

## 3. The SDK

### 3.1 What a developer writes

React Native:

```ts
import { Monitor } from '@sohantalukder/patchpilot-react-native-monitor';

Monitor.start();                       // once, at the top of index.js
Monitor.setConsent('granted');         // or 'pending' (default) or 'refused'
Monitor.log.warning('Cart was empty at checkout', { cartId });
Monitor.addStep('Tapped Pay');
Monitor.captureError(error);
Monitor.setUser('u-4821');             // stored hashed unless the customer turns that off
Monitor.sendTestError();               // shows up in the console's setup checklist
```

Flutter:

```dart
await Monitor.start();                 // in main(), before runApp
Monitor.setConsent(Consent.granted);
Monitor.log.warning('Cart was empty at checkout', {'cartId': id});
// MaterialApp(navigatorObservers: [Monitor.navigatorObserver])
```

The same calls exist in Kotlin and Swift for native apps. The spec fixes names and defaults before any code.

### 3.2 What it does on the device

- Config: `PatchPilotMonitor.embedded.json`, written by `patchpilot monitor embed`, holds the app's IDs, the ingest URL and which capture options the build allows.
- Start: before installing any handler, the core reads its saved server settings. If monitoring is stopped for this app, app version, OS or SDK version, it does nothing. It also disables itself after three launches in a row that died inside its own start-up (F5).
- Identity: each record names the app version and build, and the code it ran: the update ID and the bundle's SHA-256 for React Native, the Dart build ID for Flutter. The React Native wrapper hashes the embedded bundle once per binary, off the main thread (F8). A session header with these is saved at the moment the bundle is chosen, so a crash a millisecond later still knows what was running, and a rollback on the next start can't change the answer (F7).
- Timeline ("Steps before the error"): the last 100 entries in a ring. JavaScript and Dart entries are flushed in batches to an append-only file with a checksum per record; no sync per line (F24).
- Queue: its own file store, bounded by count and bytes. It sends at launch, on going to the background, when enough records wait, and at once for an error (F21).
- Consent: three states. Pending holds records for at most 7 days and never captures the screen (F35).
- Errors: uncaught JavaScript errors, promise rejections, Flutter framework, platform and isolate errors, uncaught JVM exceptions. The SDK always calls the handler that was installed before it, so another crash SDK in the same app keeps working, and an option leaves native crashes to that SDK (F23). Cause chains are kept.
- Redaction before anything is written, by rules both cores and the server implement from shared vectors (F17).
- Storage: no-backup locations on both platforms. On iOS the core stays idle until the device has been unlocked once.
- Debug builds send only when a developer opts in, and are marked as debug.

### 3.3 Screenshot and video

- One capture and masking layer per platform, used by both the screenshot and the frame ring. Native capture on Android and iOS serves React Native and native apps; Flutter captures in Dart.
- Text, inputs and images are masked by default. Web views, video, camera previews and secure fields are always masked; a window the app marked secure is masked whole.
- Masking happens before a frame is written. A frame is dropped if the view tree changed during capture or masking failed.
- The ring keeps the last 30 seconds, at most one frame a second and only when the screen changed.
- Capture starts only when the build allows it, the console setting is on, consent is granted and the host app has called `Monitor.startCapture()`. Apple's guideline 2.5.14 and Google Play's policy put consent and a visible indication on the host app.
- With masking on, a banking app's frames show its layout and where the user was, with text and images covered. The customer can unmask per app or per view.

## 4. The protocol

`monitor-v1` is rewritten from scratch with vectors. The rules that change:

- Per-record validation. A bad record is dropped and counted; the batch survives. The answer gives accepted, duplicate and invalid counts (F2).
- Limits are UTF-8 bytes after unescaping. Each record has its own size cap and a stated order for shrinking; the SDK packs batches by encoded size (F3).
- NUL and unpaired surrogates become U+FFFD on the device and again on the server (F4).
- Session ID, update ID and bundle digest are on the record, not the batch (F16, F8).
- A record can carry a cause chain and threads. Large OS crash reports are uploaded as files and parsed on the server (F18).
- Unknown members are ignored inside open maps, an unknown enum value drops one record, and the answer says which protocol versions the server speaks (F20).
- A batch names an app and platform. A runtime ID is optional, so Flutter and native apps can send (review section 5).
- Record IDs are UUIDv7.

Settings and the stop switch come from `POST /v1/monitor/config`, which the core calls at start and caches with an expiry. It also returns an installation token: an HMAC by the server over the organization, app, installation and the day it was first seen. Records sent with a valid token are verified; records without one are stored and marked unverified (F11).

## 5. The server

### 5.1 Ingest

- `ingest-api`: a new container in the deployment unit with its own role `pp_ingest_api`, a small connection pool and a concurrency limit that sheds load with 503.
- Limits per address and installation are applied before the body is read. Request and response bodies are never copied to the ops request log (F25).
- Duplicates are refused in the insert statement, checking the last three day partitions. Valkey is used for rate limits only (F1).
- Logs and sessions are written directly. Errors go to an inbox table (F14).
- A daily record cap per app, kept in PostgreSQL and cached for 10 seconds. Crash and session records have a reserved share so a log flood can't crowd them out. Hourly ingest counts are added up in memory and flushed every 10 seconds.
- A cap on new issues per app per hour; the overflow goes to one "too many new issues" issue.

### 5.2 Storage

- Tables are partitioned by retention class (the plan's days, stamped at ingest) and then by day. Retention drops whole partitions; no rows are deleted one by one (F15).
- Partitions are created 14 days ahead and dropped by `migrate partitions`, run as the owner role from a host timer, with an alert when fewer than three future days exist (F9).
- Sessions: a row per session during its open window, then counters by the session's start hour and code version. `ok` is what remains after crashed and abnormal (F12).
- Installations affected are counted from hashed membership tables per day (F13).
- Attachments and symbol files go to a separate bucket with its own credential and lifecycle rule. That bucket and the monitoring tables are left out of the nightly backup, and the docs say so (F26, F27).
- Free-text search is limited to 24 hours; filters and time ranges go further.

### 5.3 The worker

- Its own River queues for symbolication and for monitoring alerts, so OTA publishing never waits behind them.
- For each inbox row, in one transaction: make the stack readable, compute the hashes, attach to an issue or open one, decide whether to keep the event, update counters, delete the inbox row.
- Grouping waits for symbols: an error whose symbol file hasn't arrived is held for a short period before it falls back to grouping by type and message (F19).
- Source maps are parsed once at upload into a compact lookup, so the cost per event is a search. Parsers run with memory limits.

### 5.4 Readable code

| Code | File the customer uploads | How |
|---|---|---|
| JavaScript in an OTA update | Nothing | `patchpilot bundle` builds the composed Hermes map and uploads it under the bundle's SHA-256 |
| JavaScript in a store build | The map Gradle already writes; on iOS after adding `SOURCEMAP_FILE` | `patchpilot symbols upload --bundle … --map …` in a Gradle task and an Xcode build phase the docs give |
| Dart, not obfuscated | Nothing | The trace is already readable |
| Dart, obfuscated | The `--split-debug-info` files | Converted by the CLI's helper |
| Java and Kotlin | R8 `mapping.txt` | Applied by a Go port of `rust-proguard` |
| Swift, Objective-C, C and C++ | dSYM, unstripped `.so` | Converted by the CLI's helper to line tables |

Uploads need a new token scope, `symbols:write`. The first upload for an ID wins, the file's own ID is checked against the declared one, and every upload is audited (F31). The helper is built from pinned source in PatchPilot's release pipeline and ships inside the CLI archive.

Every error that stays unreadable says which file is missing, in plain words with a copy button, and the console shows which builds have their files.

## 6. Security and privacy rules

- Verified installations only: guardrails, crash-free rates and new-issue alerts count records that carry a valid installation token from an installation first seen before the code version was published. Optional app attestation (Play Integrity, App Attest) can be required per app for pause guardrails. A determined attacker who registers installations in advance can still forge counts; the console labels the numbers as device-reported (F11).
- New permissions: `monitoring.read` for issues and logs, `monitoring.sensitive` for IP addresses, user IDs, source excerpts and attachments. Neither is in the MCP agent scope. Sensitive reads are audited (F29).
- Staff have no path to this data. Support grants do not cover it (F28).
- Attachments need a verified token and a one-time ID from an accepted error. The worker re-encodes every image. They are served as a stream by customer-api with safe headers. Customers can purge them (F30).
- Alerts carry the issue's number, error type and counts, and no message text (F32).
- Deleting an installation's data from the SDK needs the installation token (F33).
- `user.id` is stored as a keyed hash per organization unless the customer turns that off. Monitoring uses an ID derived from the installation ID, so its records don't join to billing records (F34).
- Device details are coarse by default: OS major and minor, model, architecture.
- The IP address is truncated before the location lookup unless the full level is on.
- A per-app "children's app" switch forces identifiers, location and capture off.
- The iOS SDKs ship a privacy manifest with the API reasons they really use and the data types collected. The existing OTA SDK needs one too; it uses the disk-space API and a file timestamp today and ships none.
- The console's store disclosure sheet is labelled a minimum and asks the customer what their app logs.
- Needed before any customer's real users send data: a lawyer's reading of the consent position, EU transfers and Bangladesh's rules for bank data; a data processing agreement; a rewrite of the public SDK page that today promises no IP address, log or stack trace is collected.

No claim of GDPR, PCI DSS or other compliance follows from this design.

## 7. The console

One area per app called Stability. The staff console's "Logs" and "Crashes" become "Service logs" and "Service crashes".

| Screen | Holds |
|---|---|
| Setup | A checklist that turns green step by step: SDK seen, consent granted somewhere, test error received, symbol files present for the newest build. Shown until complete |
| Issues | List with trend, installations affected, first and last code version, state. Filters: state, app version, update, channel, platform, OS, device, verified or not. Bulk resolve |
| One issue | The founder's two-column page: code and stack on the left with the screenshot and frames below; steps before the error and device and app details on the right; trend, versions and installations underneath. Older and newer event. Flag values and the data revision at the time. A share link |
| Sessions and devices | Find an installation by its short ID or hashed user ID; its sessions, errors and logs in order |
| Logs | Time window, filters, text search within 24 hours, a link to one line, jump to its session |
| Health | Crash-free sessions and installations per app version and per update, each beside the one before. A section of Insights, with one session count for the whole console |
| Settings | Per app: monitoring on or off, capture options, IP level, location, hashing, children's app, caps and what was refused, attachment purge |

Every screen has an empty state, a "setup incomplete" state, and a locked state for ranges past the plan's days, using the patterns Insights has. New shared components: stack-frame list, code excerpt, hourly chart, filter bar, date-time range, virtual list, frame strip. Layouts are shown to the founder with previews before each page is built.

Links run both ways between an update's page and its issues.

## 8. Releases and phases

A phase ends at a gate with tests and a stop for review. Phases marked "device" can't pass on emulators alone; section 9 says how they are tested.

### Release 1: readable errors with screenshot and video, React Native and Flutter

| Phase | Customer gets | Built |
|---|---|---|
| A0 Contract | Nothing yet | ADR-0036, the spec with first vectors, the security note with a data-flow table of every store, the SDK's calls and defaults, console layouts |
| A1 Foundation | A test error from a React Native and a Flutter app appears in the console | `ingest-api`, config endpoint and tokens, limits and caps, partitions and `migrate partitions`; the monitor core in Kotlin and Swift (config, queue, consent, redaction, timeline file, session header, send triggers, stop switch); both wrappers; the Setup screen. Load test with a flood against `/v1/check` |
| A2 Errors and issues | Uncaught and captured errors grouped into issues, with steps, device details, flags, and a new-issue email | JavaScript, Dart and JVM handlers, cause chains, the inbox worker, grouping with vectors, sampling, counters, issue states, Issues and Sessions and devices screens, permissions, deletion by installation |
| A3 Readable code | File, function, line and source lines for JavaScript; readable Dart | Hermes maps by bundle digest for OTA and store builds, `symbols upload` and `symbols check`, upload-time preprocessing, the missing-file state |
| A4 Screenshot (device) | The masked screen at the moment of an error | Capture and masking on Android, iOS and in Dart; the attachment route, bucket, re-encoding and serving; the view outline |
| A5 Video (device) | The 30 seconds before an error | The frame ring and its metadata, the frame strip |

### Release 2: native crashes

| Phase | Customer gets | Built |
|---|---|---|
| B1 Android crashes (device) | Readable Java and Kotlin crashes, ANRs, native crashes on Android 12 and later | Exit records with the session match and de-duplication, raw report upload and server parsing, the R8 port, the symbol helper for `.so` and obfuscated Dart |
| B2 iOS crashes (device) | Crashes, hangs and terminations | KSCrash as namespaced source at a pinned tag in the monitor package, MetricKit as a second source, dSYM conversion, a coexistence test with Sentry and Crashlytics installed |
| B3 Health | Crash-free rates per version and update | Session counters, the Health section, verified-only counting |

### Release 3: logs, alerts and rollout control

| Phase | Customer gets | Built |
|---|---|---|
| C1 Logs | The Logs screen | Search, links, retention classes at volume |
| C2 Alerts | Regressed, spiking and health alerts by mail, webhook and Slack | Rules with quiet periods and hourly caps, on their own queue |
| C3 Guardrail | A deployment that alerts or pauses on its crash-free rate | Comparison with the previous version, minimum samples, verified installations, optional attestation |

### Release 4: what a replacement still needs

Kotlin Multiplatform's exception hook; an in-process NDK handler for Android below 12; app start and frame timing; issue tracker links; a Sentry import endpoint; a column store when PostgreSQL is the limit. Each is decided when Release 2 shows what customers miss.

Until Release 2 ships, a native crash (a signal, an out-of-memory kill, a hang) is not caught. The docs say so, and a customer can keep Crashlytics beside PatchPilot for that period; the SDK is built to coexist.

## 9. Testing on real devices

Phases A4, A5, B1 and B2 need physical phones, and the existing SDK has never run on a physical iPhone. An AI agent can build, run unit tests, and drive emulators and simulators; it can't hold a phone. Each device phase has a written test script the founder runs, with the expected result per step:

- At least one low-end Android phone on Android 8 to 10, one on Android 12 or later, and one iPhone.
- The two demo apps (React Native and Flutter), each with a screen that triggers every error kind, a secure field, a web view and a custom-drawn view.
- Capture cost: frame time and battery measured on the low-end phone, with a pass threshold set in A0.
- A store submission of a demo app with capture on, before any customer is told capture is safe to ship.

## 10. Capacity and caps

The deployment unit has 4 vCPU, 8 GB and an 80 GB disk. The review's estimate is 0.43 GB a day for an app with 100,000 daily active installations, and 4.3 GB a day for one with a million. One PostgreSQL on this host holds a few apps of the first size and none of the second.

Proposed daily record caps per app, to be corrected by the A1 load test: Free 10,000, Starter 100,000, Pro 500,000, Business 2,000,000, with a share reserved for errors and sessions. Attachments: 14 days and 1 GB per app. Past a cap, records are refused and the console shows how many.

Pricing follows the decision already made: included in the plan up to the cap. Flutter and native apps produce no OTA activations, so the plans need a second measure for them, such as monthly active installations; that needs its own decision before those apps are billed.

## 11. Not planned

Continuous session recording, on-device video encoding, wireframe replay, tracing into the customer's backend, server or web monitoring, user feedback forms, asking for the location permission, AI summaries.

## 12. Decisions

Accepted by the founder on 2026-12-29 ("accept your recommendations"):

1. The daily record caps in section 10, to be corrected by the A1 load test.
2. Flutter and native apps are measured by monthly active installations. The plan table change is made before those apps are billed.
3. `monitoring.sensitive` goes to owner, admin and developer.
4. User IDs are stored hashed by default.

Still the founder's to do: choose the phones for section 9 before phase A4, and get the lawyer's reading named in section 6 before any customer's real users send data.

## 13. Risks

1. Size. A full replacement is several times the work of everything in the plan's first version. The releases are ordered so that stopping after any one leaves something usable.
2. A crash shown against the wrong code. The bundle digest and the session header are the controls, and A3's gate tests a rollback.
3. The SDK harming the host app. The saved stop switch, self-disable and capture budget are the controls; B2's coexistence test is the proof.
4. A screenshot leaking a sensitive screen through a view the masking missed. Masking is best effort in every product that does it.
5. Forged records. Tokens raise the cost and attestation closes most of it for customers who turn it on.
6. Volume beyond one server.
7. The legal position, until a lawyer has read it.
