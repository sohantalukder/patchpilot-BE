# Publishing the data SDKs

Nothing is published yet. This page lists what is ready and what still needs the founder.

The SDKs (`sdk/kotlin`, `sdk/swift`, `sdk/flutter/patchpilot_data`, `sdk/react-native`) are MIT licensed (founder decision 2026-12-26), each with its own LICENSE file. The backend and consoles are not.

## Ready

- **Kotlin / KMP (`io.github.sohantalukder:patchpilot-data`).** `sdk/kotlin` writes a Central Portal bundle with
  `./gradlew publishAllPublicationsToStagingRepository` into `build/staging-deploy`: five modules (root, android, jvm,
  iosArm64, iosSimulatorArm64), each with jar or klib, sources jar, javadoc jar and a POM with name, description, URL,
  MIT license, developer and SCM. Files are signed when the `signingInMemoryKey` and `signingInMemoryKeyPassword` Gradle
  properties are given (see Signing key below; never in the repo). The 0.1.0 bundle is built and signed: 28
  signatures, all verified with gpg.
- **Flutter (`patchpilot_data`).** The pubspec has homepage, repository and topics, and there's a CHANGELOG.
  `flutter pub publish --dry-run` on a copy (with `publish_to` removed and the Swift symlink dropped) reports
  0 warnings.

## Signing key

- PGP key `50D58FBD` (fingerprint `82708CC5C493CB5ADC82ACBD464FC0A450D58FBD`), RSA-4096, "Sohan Talukder
  <mdtalukder.sohan@gmail.com>", expires 2028-12-25. Published to keyserver.ubuntu.com and keys.openpgp.org.
- It lives on the founder's Mac only: the GnuPG keyring, plus two macOS Keychain items, "PatchPilot Maven signing key
  passphrase" (`patchpilot-maven-signing`) and "PatchPilot Maven signing private key (armored)"
  (`patchpilot-maven-signing-key`, stored hex-encoded). Neither is in this repository.
- The first key, `36B9E275`, was revoked the day it was made: its encrypted private key was printed into a chat log
  by mistake. Nothing was signed with it.
- Signed bundle and upload zip (`build/patchpilot-data-0.1.0-central-bundle.zip`), from `sdk/kotlin`:

  ```
  ORG_GRADLE_PROJECT_signingInMemoryKey="$(security find-generic-password -s patchpilot-maven-signing-key -w | xxd -r -p)" \
  ORG_GRADLE_PROJECT_signingInMemoryKeyPassword="$(security find-generic-password -s patchpilot-maven-signing -w)" \
  ./gradlew publishAllPublicationsToStagingRepository
  (cd build/staging-deploy && zip -qr ../patchpilot-data-0.1.0-central-bundle.zip io -x "*maven-metadata*")
  ```

  Upload the zip at central.sonatype.com under Publish Component.

## Needs the founder

1. **The Maven Central namespace `io.github.sohantalukder`** (founder decision 2026-12-26, free). Sign in to the
   Central Portal with the `sohantalukder` GitHub account and it is verified automatically. It doesn't depend on the
   PatchPilot name, which isn't a cleared trademark. A published group can't be moved later.
2. **Sign in** to central.sonatype.com with GitHub and to pub.dev with Google. A pub.dev verified publisher needs a
   domain, so packages publish under the Google account for now.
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
