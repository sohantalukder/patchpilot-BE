# B2 device test: iOS crashes, hangs and dSYMs

Simulator and unit tests cover the parsing, the records and the server. MetricKit delivers diagnostics only on a real device, so this check needs one. About 20 minutes.

## You need

- An iPhone on iOS 15 or later, with a development build of a test app that starts `PatchPilotMonitor` and has monitoring on in the console.
- Consent set to `granted` in the app.
- The build's dSYM (Xcode: Product → Archive, or `DWARF with dSYM File` in Debug).

## Steps

1. Upload the dSYM: `patchpilot symbols upload --dsym path/to/App.app.dSYM`. Each architecture prints its UUID, and Stability → Symbol files lists it as Native lines (iOS), ready.
2. Add a crash button to the app that calls `let p: UnsafeMutablePointer<Int>? = nil; p!.pointee = 1`. Run the app **without** Xcode attached (Xcode catches the crash first), tap it, then open the app again.
3. Within a minute of the relaunch (iOS 15+ delivers crash diagnostics at the next launch), Stability shows a new issue: type `SIGSEGV` or `EXC_BAD_ACCESS`, mechanism `osCrash`, unhandled. The top frame names the button's function, file and line. The session shows as crashed in Releases.
4. Add a hang button that blocks the main thread for 5 seconds (`Thread.sleep(forTimeInterval: 5)`), tap it, then close and reopen the app. Hang diagnostics can take up to a day on some iOS versions. When it arrives, the issue is `AppHang` with mechanism `osHang` and the main thread's frames.
5. Crash once more from a wrapper (React Native: `throw new Error("x")` in a handler so the app aborts). Only the wrapper's fatal error shows, not a second `SIGABRT` crash for the same session.
6. Without the dSYM (delete it from Stability), crash again: the frames show addresses only, and the issue groups by them.

## Record

Write the iOS version, device, what arrived and how long it took in `docs/PROGRESS.md` under B2, and mark B2 device-tested in `docs/plans/sentry-parity.md`.
