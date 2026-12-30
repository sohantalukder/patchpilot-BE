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
