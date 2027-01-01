# ADR-0055: Build size analysis

Status: accepted for review, 2027-01-01. Phase S9 of `docs/plans/sentry-parity.md` ("build size and distribution for monitoring"), built in the S-series run the founder asked for on 2027-01-01.

## Context

Sentry analyses each build's size (what takes space, how it changed from the last build) and hosts builds for testers. PatchPilot already ships store builds to Google Play and App Store Connect (P10), whose internal testing and TestFlight are how testers install them.

## Decision

1. **Analysis on the customer's machine.** `patchpilot monitor size --platform <android|ios> --app-version <v> --app-build <b> --file <app>` reads an `.apk`, `.aab` or `.ipa` (all zip files) and uploads a summary, never the file: the download size (the sum of compressed entry sizes, an estimate of what a device downloads), the install size (the sum of uncompressed sizes), the size of each category, and the 50 largest files. Categories: Android `Code` (`.dex`), `Native libraries` (`lib/`), `Resources` (`res/`, `resources.arsc`, `resources.pb`), `Assets` (`assets/`), `Flutter` (`libflutter.so`, `libapp.so`, `flutter_assets/`), `Signature` (`META-INF/`), `Other`; iOS `Code` (the app's executable), `Frameworks`, `Extensions` (`PlugIns/`, `Extensions/`), `Assets` (`.car`, images, fonts), `Flutter` (`Flutter.framework`, `App.framework`), `Signature` (`_CodeSignature/`, `embedded.mobileprovision`), `Other`.
2. **Storage.** One summary per app, platform, version and build; a new upload replaces it. An API token that can upload symbols uploads it, audited. At most 20 categories and 50 files, paths at most 512 bytes.
3. **Console.** A Sizes page lists the app's builds newest first with download and install size and the change from the previous build of the same platform, and shows one build's categories and largest files next to the previous build's.
4. **Distribution.** Not hosted by PatchPilot: store releases (P10) put builds in Play internal testing and TestFlight.

## Options not taken

- Uploading the binary and analysing it on the server: the build would leave the customer's machine and PatchPilot would store executables.
- Hosting builds for testers: serving installable executables needs its own abuse, signing and storage decisions.

## Consequences

- Sizes are estimates from the archive: the store's own download size can differ (app thinning, split APKs).
