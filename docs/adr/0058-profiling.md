# ADR-0058: UI profiling on Android

Status: accepted for review, 2027-01-01. Phase S13 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01. S12 (AI root cause) was skipped by the founder's decision.

## Context

Sentry's mobile profiling samples the main thread while a screen loads and shows where the time went: a flame graph per profile and the slowest functions across profiles. On Android (the JVM) another thread's stack can be read safely with `Thread.getStackTrace()`. On iOS it needs suspending the thread and walking its frames with Mach calls, which is the kind of code ADR-0054 avoided; Dart and Hermes frames are not on the main thread's native stack at all.

## Decision

1. **Setting.** Owners and admins set a profile sample rate per app, 0 to 1, default 0, audited. The config answer sends it as `capture.profiles`. It applies only to traces that are already sampled (ADR-0045), so the share of screens profiled is the trace rate times the profile rate.
2. **Device (Android).** When a sampled `ui.load` trace starts and the session is drawn under the profile rate, the Kotlin core starts a sampler thread that reads the main thread's stack every 10 ms until the trace ends, at most 10 seconds (1,000 samples). It sends a `profile` record with the trace ID, the start time, and the samples in a compact form: `frames` (each distinct frame once: function, module, file, line, `inApp`) and `samples` (`t`, milliseconds from the start, and `stack`, frame indexes innermost first, at most 128 deep). At most 256 KiB; older samples go first.
3. **Server.** Ingest keeps profiles like spans (shares their 40% cap, app-live, tenant and purge policies, deleted with the installation's data, kept by retention class), in `app_profiles`, a row per profile with its trace ID, screen, release and the samples as JSON. Frames are shown as the device saw them: an R8-obfuscated build shows obfuscated names in profiles for now.
4. **Console.** The Performance page gains Profiles: the newest profiles of a screen and the functions with the most self time across a screen's profiles over the period. One profile opens as a flame graph (time left to right, callers above callees), with the trace it belongs to linked.
5. **Not built.** iOS (needs Mach thread sampling), Dart and Hermes JavaScript frames, continuous profiling outside traces.

## Consequences

- Profiling costs the device a thread waking every 10 ms during a profiled screen load; off by default.
- Only native Android and the native side of React Native and Flutter Android apps get profiles.
