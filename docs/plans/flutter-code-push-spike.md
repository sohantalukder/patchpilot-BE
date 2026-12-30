# Spike brief: Dart code updates for Flutter (Track A, phase A0)

Status: superseded on 2026-12-30 by `docs/plans/p11-flutter-engine-fork.md` (ADR-0037). Its measurements and exit rules carry over into P11.1 to P11.3; one change: patches are interpreted on Android as well, never AOT.

## Question the spike answers

Can PatchPilot run a changed Dart function from a signed patch on a physical iPhone and a physical Android phone, with the unchanged code still running compiled from the store build, at a cost the team can carry? The answer decides whether Track A is built (A1 onward in `code-updates-flutter-and-native.md`) or Flutter apps stay on UI screens.

## Scope

In scope:
- Fork the Flutter engine and Dart SDK at one pinned Flutter stable version (pick the newest stable when the spike starts; record the exact engine and Dart revisions).
- Build a release of a small Flutter app with the fork, then a patch that changes one function's behaviour (for example a price formatting bug), delivered as a local file.
- Load the patch at startup and run the changed function through an interpreter on both platforms. The unchanged functions keep running compiled.
- Fall back to the store build when the patch is missing, corrupt or fails to start.

Out of scope: signing, the delivery API, the CLI, the console, more than one Flutter version, plugins or native code in patches, and the simulator (Shorebird reports its interpreter works on physical arm64 iOS devices only; expect the same).

## What to measure

| Measure | How |
|---|---|
| Works on device | The patched function's output changes on one iPhone and one Android phone; everything else behaves as the store build |
| Startup cost | Cold start with and without a patch, median of 20 runs each, same device |
| Speed of patched code | A loop over the changed function, interpreted against compiled |
| Size | Store binary size with the fork against stock Flutter; size of a one-function patch |
| Rebase effort | Rebase the fork onto the next Flutter stable (or a newer beta if none is out) and record the hours and conflicts |
| Build cost | Time and disk for a clean engine build on the spike machine |

## Exit criteria

Go to A1 only if all hold: the patch works on both physical devices; startup cost and size growth are small enough that the founder would ship them (decide the numbers before measuring); one rebase was done and its effort recorded; and nothing in the fork needs code under a license PatchPilot can't use.

## Needs before starting

- **People:** someone with Flutter engine (C++) and Dart VM experience, or time budgeted to learn them. This is the open founder decision.
- **Machine:** an Apple silicon Mac with plenty of free disk for the engine checkout and builds (check the Flutter engine's current contributing docs for sizes and tools), Xcode and the Android NDK the engine version expects.
- **Devices:** one physical iPhone (arm64, a supported iOS version) and one physical Android phone (arm64).
- **Accounts:** an Apple developer account to install release builds on the iPhone; Play Console internal testing is optional for the spike.

## Rules

- Flutter and Dart are BSD licensed, so forking them is fine. Shorebird's engine fork and tools may be read, but no code is copied unless its license allows it, and the licence is recorded in `docs/security/policy-and-licensing-review.md`.
- No store submission during the spike.
- The spike's code lives in its own repository or branch and does not merge into patchpilot-BE. Only the findings come back, as an ADR.

## Output

A short report with the measurements above, the go or no-go recommendation, and if go, an ADR draft for the patch format (`flutter-dart-patch-v1`), the Flutter runtime fingerprint and the server changes A1 needs.
