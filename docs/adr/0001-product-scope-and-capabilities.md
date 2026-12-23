# ADR-0001: Product scope and per-platform capabilities

Status: Accepted 2026-12-23 (P0 gate approved by founder)
Date: 2026-12-23

## Context

PatchPilot (working name, not a cleared trademark) delivers signed over-the-air content to mobile apps that already ship the PatchPilot SDK in a store build. App stores restrict downloaded executable code. Apple App Review Guideline 2.5.2 and the interpreted-code terms of the Apple Developer Program License Agreement allow some interpreted code under conditions. Google Play's Device and Network Abuse policy forbids self-updates outside Play and downloading executable code, with a conditional exception for code running in a virtual machine or interpreter. Neither store pre-approves a product category, so every capability needs its own policy check.

## Decision

1. Capabilities per platform:

   | Platform | MVP | Later (gated) | Never on public stores |
   |---|---|---|---|
   | Bare React Native (Android, iOS) | Signed Hermes bytecode bundle and changed assets, next-launch activation | Asset deltas, several tested runtime lines | New native code, native modules, permissions, ABI changes |
   | Flutter | None in MVP. P10: signed data, config, flags, resources, telemetry | Dart code OTA only if P11 research passes engineering, security and policy review | Native plugins, engine changes, machine code |
   | KMP | None in MVP. P10: shared config, flags, resources, telemetry | Declarative UI from a preinstalled allowlisted renderer | Replacing compiled Kotlin or native logic |
   | Native Android | None in MVP. P10: assets, config, flags, release status | Play In-App Updates orchestration | APK, DEX, JAR or `.so` self-updates |
   | Native iOS | None in MVP. P10: assets, config, flags, release status | App Store Connect operations | Downloaded Mach-O, frameworks or native executables |
   | Expo | Out of scope | Reassess after launch | No Expo dependency or protocol anywhere |

2. The MVP is bare React Native on one pinned React Native, Hermes and New Architecture line, tested on physical Android and iOS release builds (ADR-0008). Flutter engine research (P11) is not a dependency of the MVP.

3. Artifact formats are allowlisted per capability. The MVP accepts `rn-hermes-bundle-v1` (one Hermes bytecode bundle plus an asset manifest and asset files) and `data-json-v1` (signed config and flag revisions). Everything else is rejected at upload, including APK, AAB, IPA, DEX, JAR, ELF, Mach-O, `.so`, `.dylib`, `.framework`, shell or other scripts, plain JavaScript source bundles for Hermes runtimes, symlinks, path traversal, duplicate archive entries and archives whose expanded size exceeds the declared limit.

4. Policy gate. Before a tenant can publish to a production channel, the tenant attests that the update does not change the app's primary purpose, add features inconsistent with the reviewed build, or bypass store review. Attestation is a customer statement, not proof of compliance. Each novel runtime capability needs independent technical and policy review before production use (see `docs/security/policy-and-licensing-review.md`).

5. Marketing and docs never promise review bypass, private APIs, arbitrary native replacement, "unhackable" delivery, or parity across frameworks.

## Consequences

- Customers on Expo, Flutter code push, or native code changes are not served by the MVP. This shrinks the market at launch and keeps the security story honest.
- Store policy is a moving input. The policy review document needs a re-check at each P-gate that touches delivery and before launch.
- Format allowlisting puts real parsing and archive validation on the server (P4), which is attack surface and gets fuzz tests.

## Alternatives considered

- Expo protocol compatibility: rejected by CLAUDE.md, and it would tie the protocol to a third party's release cadence.
- Flutter code push in MVP: rejected. It needs engine or compiler work with no proven policy path, and the plan estimates 12 to 24+ months.
