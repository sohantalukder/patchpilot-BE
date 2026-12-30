# ADR-0039: Session reports from the data SDKs

Status: Accepted 2026-12-30 (founder: "Add real telemetry" for the Flutter, Kotlin, Swift and KMP apps).
Date: 2026-12-30

## Context

Insights (ADR-0017 and its amendments) are built only from device events, and only the React Native code-update SDK sends them. Apps that use the data SDKs alone (signed config, flags, resources and store prompts on Kotlin, Swift, KMP and Flutter) had empty charts. Every event named a code-update runtime (`device_events.runtime_id NOT NULL`, a foreign key to `runtimes`), and runtimes are React Native fingerprints (`rn1-…`), so a data-only app had nothing to name.

## Decision

1. **Contract.** `EventBatch.runtimeId` becomes optional. A batch without it may hold only `session_start` events with no `updateId`; anything else is a 400. A new optional `appVersion` (the store build's version, the same pattern as release versions) goes with the batch.
2. **Storage.** `device_events.runtime_id` may be NULL only for `session_start` (a check constraint). `app_version` is a new column. Delivery accepts a batch without a runtime only for a platform the app has (`app_platforms`; delivery-api may read only the org, app and platform columns there). Otherwise it stores nothing and answers 202, the same rule as an unknown runtime, so IDs can't be probed.
3. **Rollups.** Installs, reach, hours, OS, SDK, channel and country count these sessions like any other. The runtimes rollup (Native build) skips them. The dimensions rollup gains `app_version`.
4. **SDKs.** The Kotlin SDK (Android, JVM, iOS through KMP) and the Swift SDK get `reportSession()`. The Flutter plugin forwards it to both. It sends one `session_start` with the embedded IDs, the installation ID the SDK already keeps for flag splits, the OS's major.minor version, the SDK version and the app version. One attempt, no queue: a failed report is dropped. The app calls it, once per launch. Nothing is sent automatically, the same opt-in as the React Native SDK's `--telemetry` (ADR-0017 §5).
5. **Console.** Insights → Devices gains "App version" (per platform). Installations that send none (React Native) are left out of that view rather than shown as not reported.

## Consequences

- Data-only apps get installations, reach, best time to release, OS, SDK, channel, country and app version. Update funnels, failed devices and Native build stay React Native only, because those describe code updates.
- A customer turning on `reportSession()` must cover it in their privacy policy and store labels, as for React Native telemetry and country (ADR-0017 amendments).
- Dropping a failed report under-counts on bad networks. A persisted queue like the React Native SDK's is the upgrade if that matters.
- Rolling back 00044 deletes the runtime-less events.

## Alternatives considered

- Registering a fake runtime per data build: it would put non-React-Native rows into the fingerprint table and the Native build chart, and need a CLI step at every build. Rejected.
- Reporting automatically on the first `refresh()`: hidden network traffic the app didn't ask for, and apps that never refresh would report nothing. Rejected for an explicit call.
