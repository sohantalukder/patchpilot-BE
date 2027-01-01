# ADR-0050: Mobile vitals and performance issues

Status: accepted for review, 2027-01-01. Phase S5 of `docs/plans/sentry-parity.md`. Layout preview: the "Performance (S5)" frame on the Stability preview canvas. Built in the S-series run the founder asked for on 2027-01-01, to be reviewed at its end; iOS frame and start timing await a test on a physical iPhone.

## Context

U5 gave PatchPilot traces: one per screen, with `ui.load`, `ui.action` and `http.client` spans, sampled per trace at the app's rate (ADR-0045). The span contract already names `app.start.cold` and `app.start.warm`, but no SDK sends them, and nothing measures how smoothly a screen draws. Sentry shows cold and warm start, screen load, slow and frozen frames and HTTP timing per screen and release, and opens performance issues for frozen frames, slow starts and repeated calls.

## Decision

1. **App start.** The SDK core sends one `app.start.cold` span per process whose first screen shows, from the process start to that screen's first frame, and an `app.start.warm` span when a screen is created again in a live process with no screen left (Android), each as a child of the first screen's `ui.load`. Starts over 60 seconds are dropped as not a start. On iOS only cold starts are measured; prewarmed launches are dropped.
2. **Frames.** While a screen's trace is open the platform layer counts drawn frames: slow when a frame took longer than 1.5 frame intervals at the display's rate, frozen over 700 ms. The `ui.load` span carries `frames.total`, `frames.slow` and `frames.frozen`; the server keeps them only on `ui.load`, as whole numbers with slow and frozen at most total. Android counts through `FrameMetrics` (Android 7 and later), iOS through `CADisplayLink`, Flutter through its own frame timings, which a Flutter app reports to the core because the platform can't see Flutter's frames. React Native uses the platform count.
3. **Sampling.** Vitals come only from sampled traces, at the app's trace rate (off by default), and say so.
4. **Performance issues.** At intake, the server turns three findings into an error record in the app's inbox, so grouping, issues, counts, monitors and the issue page treat them as errors: a `ui.load` with a frozen frame (`FrozenFrames`, one issue per screen), an `app.start.cold` of 5 seconds or more (`SlowColdStart`), and five or more `http.client` spans with the same description under one parent in a batch (`RepeatedHttpCall`, one issue per description). The record has mechanism `performance` (which an SDK can't send), is handled, carries a fingerprint that names the finding, and links to its span's trace. It is derived, so it doesn't count toward the daily record cap.
5. **Performance tab.** Stability gains Performance: cold and warm start (count, median, p75, p95) by release, screens (loads, median and p95 load, slow and frozen frame rates) and HTTP calls by host and path (count, p95, failure rate), for a period of 1 to 30 days, a release and a platform, from the span rows with Explore's 5-second limit.

## Options not taken

- A separate performance issue store: every issue screen, alert and count would need a second path.
- Time to full display: needs an app call to say when a screen is complete; left for a later slice with the SDK API.
- Main-thread I/O and image decoding issues: need a profiler (S13).
- Frame delay totals: counts of slow and frozen frames are what Sentry's lists show first.

## Consequences

- Nothing shows until an app turns tracing on.
- Flutter apps get frame counts only with the SDK's Flutter package, which reports them.
- A repeated call split across two batches isn't found.
