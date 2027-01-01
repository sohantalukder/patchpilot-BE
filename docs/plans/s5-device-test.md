# S5 device test: app starts and frames on real phones

ADR-0050 §1 and §2 measure app starts and frames through platform hooks that emulators and simulators only approximate: `FrameMetrics` and the first draw on Android, `CADisplayLink` and the kernel's process start time on iOS, and Flutter's frame timings. The unit tests cover the counting and the span shape; this script checks the numbers on phones. Until it passes, S5 is "awaiting device test".

Phones: one Android 8 to 10 (low end), one Android 12 or later, one iPhone.

Before you start:

1. In the console, open each demo app's Stability page, turn monitoring on and set Tracing to 100%.
2. Install the React Native demo as a release build and the Flutter demo, with SDKs from this change.

For each phone and each demo:

| Step | Expected |
|---|---|
| Force-stop the app, open it from the launcher, wait a minute | Performance shows a cold start about as long as the app took to show its first screen (compare with a stopwatch); Android 8 to 10 and iPhone too |
| Android only: press Back until the app's last screen closes, open it again from recents | A warm start, shorter than the cold start |
| iPhone only: leave the app for an hour so iOS may prewarm it, then open it | No cold start for that launch, or one under a second: a prewarmed launch isn't timed |
| Scroll a long list fast for ten seconds, then change screen | The screen's row shows frames, with a few slow frames on the low-end phone and none frozen |
| Tap "Freeze for 2 seconds" (needs a demo button that blocks the main thread) | That screen shows a frozen frame, and Issues gains a FrozenFrames issue at medium priority |
| Flutter only: the same on a Flutter screen | The Flutter screen's frames come from Flutter's own timings (the sdk integrations list `frameTimings`), not the platform's |
| Low-end Android only: use the app for five minutes with tracing at 100% | No visible stutter from counting frames; note battery use before and after |

Report per row: pass, fail with a photo of the phone and the console, or not run.
