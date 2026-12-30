# P11 plan: Flutter code updates through a forked engine

Status: P11.0 in progress (2026-12-30). Route per ADR-0037 (founder decision 2026-12-30). Research: `docs/research/2026-12-30-flutter-code-push.md`. Replaces the phase list in `docs/plans/flutter-code-push-spike.md`, whose measurements and exit rules carry over into P11.1 to P11.3.

Every phase ends at a gate the founder reviews. Engine and Dart code lives in a separate `patchpilot-flutter` repository; only specs, vectors, CLI and server changes come back to patchpilot-BE.

## P11.0 Desk, licences, toolchain, budgets (no engine code)

- [x] Research on how Shorebird and the alternatives work, store wording and feasibility (2026-12-30).
- [x] Licences recorded in `docs/security/policy-and-licensing-review.md`: Flutter and Dart BSD-3; Shorebird's monorepo fork BSD-3; its updater and CLI MIT or Apache-2.0; its Dart fork private and unavailable.
- [x] Store wording quoted in the policy review (SP3, SP7): Apple §3.3.1(B) and Guideline 2.5.2, Play Device and Network Abuse.
- [x] Toolchain probe of this Mac (2026-12-30): Apple M4, 10 cores, 16 GB RAM, Xcode 27.0, Android NDK 28.2, Flutter 3.47.9 globally, 3.44.2 through FVM. Missing: depot_tools (`gclient`), `gn`, `ninja`. Free disk: 48 GiB.
- [ ] Founder: performance and size budgets, set before measuring: cold-start increase with a patch, slowdown of an interpreted function against compiled, store binary growth, patch size for a one-function change.
- [ ] Founder: written counsel opinions on interpreted Dart patches (Apple §3.3.1(B) and 2.5.2; Play's interpreter exception), needed before P11.5.
- [ ] Founder: staffing for P11.2 onward (Dart VM and engine experience), or acceptance of a slower pace.
- [ ] Founder: disk for engine work (an external SSD or freed space; P11.1 records the real figure), and approval to create the `patchpilot-flutter` repository.

Gate G0: the four founder items above.

## P11.1 Engine lab (Android emulator, no physical devices)

- Install depot_tools; fetch the Flutter monorepo at the pinned stable (newest at the start, 3.50.4 on 2026-12-30) with `gclient`; record the engine and Dart revisions.
- Build the stock engine from source for `android_release_arm64` and the host, and run a sample app on the Android emulator with `--local-engine`. Record disk, time and memory.
- Fork: add a loader hook in the Android embedding that takes one file path from the PatchPilot SDK's Kotlin verifier (the data SDK's verification code reused) and hands it to the engine at start; without a file, or on any error, the store build runs.
- Sample app with three functions a patch will change (a price format, a validation rule, a screen's text logic).

Gate G1: a self-built engine runs the sample app on the emulator; the hook loads only verified paths and falls back on a missing, corrupt or wrongly signed file (tests for each); build cost recorded.

## P11.2 Interpreter for changed functions

- Choose the interpreter base: Dart's bytecode interpreter behind Dynamic Modules (BSD, experimental, add-only today) extended to replace existing functions, or a new one in the forked VM. Decide with a short written comparison.
- Patch builder prototype: compile the changed library to bytecode; the VM routes calls to the replaced functions into the interpreter; everything else stays AOT.
- Android emulator first, then a physical arm64 iPhone (the iOS interpreter cannot be tested in the simulator, as with Shorebird). Needs the Apple Developer Program for release builds.
- Fuzz the patch loader and bytecode reader from the first version.
- Refuse patches with `dart:ffi`, new platform channels or new plugins.

Gate G2: one function's behaviour changes on the emulator and on a physical iPhone from a patch file; the rest runs compiled; refusals and fallback tested; a fuzz run is clean.

## P11.3 Linker, measurements, rebase

- Linker: functions unchanged in the patch keep running from the store binary; report the linked percentage like Shorebird (warn under 90%).
- Measure against the P11.0 budgets on the iPhone and on one current and one low-end Android phone: cold start (median of 20 each way), interpreted against compiled loops, binary growth, patch size.
- Rebase the forks onto the next Flutter stable and record hours and conflicts.

Gate G3: numbers within budget, one rebase done and recorded, go or no-go for integration.

## P11.4 PatchPilot integration (back in patchpilot-BE, each with an ADR)

- `flutter-dart-patch-v1` spec and shared vectors; runtime fingerprint for Flutter (engine revision, Dart SDK, base snapshot hash, plugins, flavour; ADR-0012 schema 2).
- Server: allow runtimes and updates for `framework = flutter` (narrow ADR-0030), the format in the allowlist (ADR-0014 point 4).
- CLI: `patchpilot flutter release` records the base; `patchpilot flutter patch` builds, links and signs.
- SDK: the Kotlin and Swift verifiers plus the Flutter plugin; telemetry events as for React Native.
- Which Flutter lines to support and how fast, from the measured rebase effort.

## P11.5 Security review and store trial

- Threat model for the interpreter input path; external review (ADR-0005 rule); findings closed.
- TestFlight and Play internal testing builds of the sample app, then one App Store and one Play production submission of the sample, with the counsel opinions in hand.

Gate G5: review closed, both stores accept. Only then may the console and site describe Flutter code updates, worded exactly.
