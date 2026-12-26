# Publishing the data SDKs

Nothing is published yet. This page lists what is ready and what still needs the founder.

The SDKs (`sdk/kotlin`, `sdk/swift`, `sdk/flutter/patchpilot_data`, `sdk/react-native`) are MIT licensed (founder decision 2026-12-26), each with its own LICENSE file. The backend and consoles are not.

## Ready

- **Kotlin / KMP (`io.github.sohantalukder:patchpilot-data`).** `sdk/kotlin` writes a Central Portal bundle with
  `./gradlew publishAllPublicationsToStagingRepository` into `build/staging-deploy`: five modules (root, android, jvm,
  iosArm64, iosSimulatorArm64), each with jar or klib, sources jar, javadoc jar and a POM with name, description, URL,
  MIT license, developer and SCM. Files are signed when the `signingInMemoryKey` and `signingInMemoryKeyPassword` Gradle
  properties are given (pass them with `-P` or `ORG_GRADLE_PROJECT_*` in CI, never in the repo). Signing hasn't been
  tried here because gpg isn't installed on the build Mac.
- **Flutter (`patchpilot_data`).** The pubspec has homepage, repository and topics, and there's a CHANGELOG.
  `flutter pub publish --dry-run` on a copy (with `publish_to` removed and the Swift symlink dropped) reports
  0 warnings.

## Needs the founder

1. **The Maven Central namespace `io.github.sohantalukder`** (founder decision 2026-12-26, free). Sign in to the
   Central Portal with the `sohantalukder` GitHub account and it is verified automatically. It doesn't depend on the
   PatchPilot name, which isn't a cleared trademark. A published group can't be moved later.
2. **A Central Portal account, a PGP key** published to a key server, and a pub.dev account (a verified publisher
   also needs a domain).
3. **A public home for the Swift SDK.** SwiftPM installs packages from a git repository with `Package.swift` at the
   root, and `sdk/swift` sits inside this repository. It needs its own repository (or a mirror) with version tags.

## Order

The Flutter plugin wraps the other two, so publish in this order:

1. Kotlin to Maven Central.
2. Swift as a tagged repository.
3. Flutter, after these changes:
   - drop `mavenLocal` from `android/build.gradle.kts`;
   - replace the `PatchPilotData` symlink in `ios/patchpilot_data/Package.swift` with a `.package(url:from:)` on the Swift repository;
   - remove `publish_to: none`.
