# ADR-0054: iOS crashes and hangs from MetricKit, dSYM line tables

Status: accepted for review, 2027-01-01. Phase B2 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01. The founder chose "build and test on the simulator; the founder runs the device test" for device work.

## Context

The Swift core records errors the app or a wrapper hands it, but no native iOS crash or hang. Catching crashes in-process needs signal and Mach exception handlers that may only call async-signal-safe code, which is where crash reporters hide their hardest bugs. Apple's MetricKit (iOS 14 and later) gives an app, at a later launch, a diagnostic for each crash and hang of its past processes, with a call stack tree of binary UUIDs and offsets. It misses nothing the OS saw and runs no code at crash time.

## Decision

1. **Capture.** On iOS 14 and later the Swift core subscribes to `MXMetricManager` at start. For each `MXCrashDiagnostic` it records an unhandled error with mechanism `osCrash`: type the signal name (`SIGSEGV`, `SIGABRT`…) or, with none, `EXC_` and the Mach exception type; message the termination reason or the Objective-C exception's name and reason when iOS gives them. For each `MXHangDiagnostic` it records an unhandled error with mechanism `osHang`, type `AppHang`, message "The main thread was blocked for N s". Each error carries the attributed thread's frames (innermost first, at most 50) in one `native` exception, the other threads as `threads` (at most 20), and `images` with each binary's UUID (32 lowercase hexadecimal digits), name and base (the frame address minus its offset into the binary). A frame is `inApp` when its binary is the app's executable or an embedded framework inside the app bundle.
2. **Session.** The core keeps the last 10 sessions (ID, start, code) in its state. A diagnostic goes to the newest of them that started before the payload's end time, else to the current session. A crash also sends a `crashed` session record for that session. A crash is skipped when a wrapper already recorded a fatal error for that session, which is the device de-duplication rule Android exits follow.
3. **dSYMs.** `patchpilot symbols upload --dsym <path>` reads a `.dSYM` bundle or a Mach-O file, thin or universal, and for each architecture with DWARF builds a `native_lines` table keyed by its UUID, with addresses relative to the `__TEXT` segment, so an image base plus an address's offset looks up. Only the line table leaves the machine, as for Android.
4. **Server.** The worker applies `native_lines` tables to `native` frames of iOS errors, as it does for Android. An iOS error may carry `images`. Nothing else in the protocol changes: the mechanisms and the `native` language already exist.

## Options not taken

- In-process signal handlers (or PLCrashReporter): immediate reports but async-signal-safety risks and a new dependency. MetricKit's delay (the next launch) is acceptable for crash reports.
- Watchdog hangs from a main-thread ping: MetricKit's hang diagnostics come from the OS with stacks, at no cost to the app.

## Consequences

- iOS crashes show up after the app is opened again, not at once. On iOS 14 some diagnostics arrive once a day.
- Devices on iOS 13 and earlier report no native crashes.
- Verified on the simulator and in unit tests; a device test script is in `docs/plans/b2-device-test.md` and B2 stays "awaiting device test" until the founder runs it.
