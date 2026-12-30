# ADR-0037: Flutter code updates through a forked engine and Dart VM (P11)

Status: Accepted 2026-12-30 for the route (founder decision); each phase below still stops at its own gate. Supersedes the "defer the fork" recommendation in `docs/research/2026-12-30-flutter-code-push.md` §5.2 and refines Track A of `docs/plans/code-updates-flutter-and-native.md`.
Date: 2026-12-30

## Context

P11 was "Flutter code-push research", gated R&D and not an MVP dependency (IMPLEMENTATION_PLAN §P11, ADR-0001). Research on 2026-12-30 (`docs/research/2026-12-30-flutter-code-push.md`) found:

- Shorebird is the only production Flutter code-push system. It forks the Flutter monorepo (public, BSD-3), links a Rust updater (MIT/Apache-2.0) and keeps its Dart SDK fork private. That fork holds the hard parts: an interpreter for changed functions on iOS, a compiler mode that keeps output close to the release, and a linker that keeps unchanged code running compiled.
- On Android, Shorebird ships new AOT machine code. Google Play's Device and Network Abuse policy bans downloading `.so` files and native code, except code run by a VM or interpreter with only indirect access to Android APIs. Apple's agreement (§3.3.1(B)) allows downloaded interpreted code that keeps the app's purpose; Guideline 2.5.2 reads stricter.
- A seam-based interpreter package (dart_eval) scored higher on cost and risk. The founder weighed that and chose the engine-fork route on 2026-12-30: patches may change any Dart function, as with Shorebird.

## Decision

1. **Route.** PatchPilot forks the Flutter monorepo (framework, tool, engine) and the Dart SDK at one pinned Flutter stable at a time, and builds the interpreter, the stable-output compiler mode and the linker itself. Nothing from Shorebird's private Dart fork is available or used. Shorebird's public BSD-3 and MIT/Apache-2.0 code may be read; reusing any file needs the per-file licence check in `docs/security/policy-and-licensing-review.md`.
2. **Interpreted on both platforms.** Changed functions run in the Dart interpreter on Android as well as iOS. PatchPilot never downloads AOT snapshots, `.so` files or other machine code to a device, whatever a competitor does. Patches cannot add `dart:ffi` calls, new platform channels or new plugins; the patch tool refuses them.
3. **Trust model unchanged.** A Flutter patch is a new payload format, `flutter-dart-patch-v1`, signed with the customer's content key and deployed with the deployment key exactly as React Native bundles are (ADR-0005, ADR-0014, ADR-0016). Kotlin and Swift code in the SDK verifies roots, both signatures, target, generation and hashes before the engine is handed a file path. The engine trusts only that path. Crash-loop quarantine and fallback to the store build follow ADR-0016.
4. **Where the code lives.** The engine and Dart forks, their build scripts and the sample app live in a separate repository (`patchpilot-flutter`, to create with founder approval), never in patchpilot-BE. Only specs, vectors, the CLI and server changes come back here, each with its own ADR when P11.4 starts.
5. **Phases and gates** (detail in `docs/plans/p11-flutter-engine-fork.md`):
   - P11.0 desk, licences, toolchain, budgets, counsel request (no engine code).
   - P11.1 engine lab: stock engine built from source, then a forked engine with a verified-patch loader hook, on the Android emulator.
   - P11.2 interpreter: one changed function interpreted while the rest runs compiled, Android emulator first, then a physical iPhone.
   - P11.3 linker, measurements and one rebase onto the next stable.
   - P11.4 PatchPilot integration: format spec and vectors, runtime fingerprint, CLI, server allowlist, SDK.
   - P11.5 external security review of the interpreter input path and a store trial with a sample app on both stores.
   Nothing is advertised to customers before P11.5's gate. The site keeps "Flutter: data and UI updates" until then.
6. **One Flutter line first.** P11.1 to P11.3 target one stable (the newest when P11.1 starts; 3.50.4 on 2026-12-30, to confirm). Supporting several lines and a release cadence (Shorebird's bar: new minors in 5 business days, patches in 1) is a P11.4 decision with measured rebase effort.

## Consequences

- This is the largest engineering commitment in the plan: research estimates 12 to 24 months to Shorebird-class iOS performance and about half to one engineer permanently for rebases. The interpreter and linker need Dart VM experience the team does not have; P11.2 onward is blocked until that is staffed or the founder accepts a slower, learn-as-we-go pace.
- Interpreted code is slower than compiled code. Without the linker (P11.3), a patch on a hot path will be visibly slow; budgets are set in P11.0 before anything is measured.
- An interpreter parsing downloaded input is new attack surface: fuzzing from P11.2 and an external review in P11.5 (ADR-0005 rule).
- Apple decides case by case and Play's exception depends on the code being interpreted with no new native access. Written counsel opinions are required before P11.5's store trial.
- The engine build needs far more disk than this Mac has free today (48 GiB on 2026-12-30, with the depot_tools, gn and ninja toolchain not installed); P11.1 measures the real figure and the founder provides the space.

## Alternatives considered

- **Seam-based interpreter package (dart_eval) or Dart Dynamic Modules only:** cheaper and safer, but patches reach only points the app declared in advance. Rejected by the founder on 2026-12-30 in favour of patching any function. Dynamic Modules stays a candidate base for the interpreter in P11.2.
- **Integrate with or resell Shorebird:** no self-hosting and its own RSA keys, so it cannot keep the customer-held key and two-key model.
- **AOT patches on Android:** fastest, but matches Play's literal ban on downloaded `.so` and native code.
- **Server-driven UI only (Track B):** continues in parallel; it does not change Dart logic.
