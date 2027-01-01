# Source maps for readable JavaScript stacks

A release build runs Hermes bytecode, so an error on a device reports positions in that bytecode, such as `index.android.bundle:1:48213`. A source map turns each position back into your file, function and line. PatchPilot keeps one map per bundle, keyed by the bundle's SHA-256, which is the digest the device reports with every error.

Uploading needs an API token with the `symbols:write` scope. `patchpilot symbols check` only needs `apps:read`.

The first map uploaded for a bundle wins. Uploading the same map again succeeds; uploading a different map for the same bundle fails, because the bundle that shipped can only have one true map. Rebuild the bundle if you need a new map.

## OTA updates

Nothing to do. `patchpilot bundle` writes the composed map next to the bytecode (`build/patchpilot/<platform>/bundle/<bundle>.map`), and `patchpilot update create` uploads it under the bundle's SHA-256. If the token lacks `symbols:write`, or the upload fails for any other reason, the CLI prints a warning and the update still ships; its stack traces just stay unreadable.

`patchpilot bundle` composes the map with React Native's own `node_modules/react-native/scripts/compose-source-maps.js`, so it needs `node` and an installed project.

## Store builds

Run the upload after each release build, from CI or locally:

```sh
patchpilot symbols upload --platform <android|ios> --bundle <shipped bundle> --map <composed map> [--app-version 1.4.0]
patchpilot symbols check --platform <android|ios> --bundle <shipped bundle>   # exit 0 ready, 3 missing or not ready
```

The CLI checks that the map is a version 3 source map before sending anything, then waits until the server has processed it. A rejected map exits non-zero with the reason.

### Android

React Native's Gradle plugin already writes the composed Hermes map for release builds. With React Native 0.89 the files are:

- bundle: `android/app/build/generated/assets/react/release/index.android.bundle` (copied into the APK and AAB byte for byte)
- map: `android/app/build/generated/sourcemaps/react/release/index.android.bundle.map`

Add this to the end of `android/app/build.gradle` to upload after every release bundle:

```groovy
def patchpilotUploadSourceMap = tasks.register("patchpilotUploadSourceMap", Exec) {
    def generated = layout.buildDirectory.dir("generated").get().asFile
    workingDir rootDir.parentFile
    commandLine "patchpilot", "symbols", "upload", "--platform", "android",
        "--bundle", "$generated/assets/react/release/index.android.bundle",
        "--map", "$generated/sourcemaps/react/release/index.android.bundle.map",
        "--app-version", android.defaultConfig.versionName
}
afterEvaluate {
    tasks.named("createBundleReleaseJsAndAssets") { finalizedBy(patchpilotUploadSourceMap) }
}
```

The task runs from the project root, where `patchpilot.json` is, and reads `PATCHPILOT_API_URL` and `PATCHPILOT_TOKEN` from the environment in CI. A failed upload fails the build; add `ignoreExitValue true` if you'd rather it didn't.

### iOS

Xcode writes a map only when `SOURCEMAP_FILE` is set. In the "Bundle React Native code and images" build phase, add an export before the existing lines:

```sh
export SOURCEMAP_FILE="$DERIVED_FILE_DIR/main.jsbundle.map"
```

Keep the map outside `$CONFIGURATION_BUILD_DIR`. React Native's script writes Metro's intermediate map there under the same file name and deletes it after composing, so a map in that folder is deleted too.

Then add a Run Script phase after it:

```sh
if [ "$CONFIGURATION" = "Release" ]; then
  patchpilot symbols upload --platform ios \
    --bundle "$CONFIGURATION_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH/main.jsbundle" \
    --map "$DERIVED_FILE_DIR/main.jsbundle.map" \
    --app-version "$MARKETING_VERSION" --dir "$PROJECT_DIR/.."
fi
```

Xcode runs build phases with a short `PATH`, so use the full path to `patchpilot` if it isn't found, and set `PATCHPILOT_API_URL` and `PATCHPILOT_TOKEN` in the CI environment. With user script sandboxing on, list the bundle and the map as the phase's input files.

## Android: Java, Kotlin, native code and obfuscated Dart

Android crashes and ANRs (phase B1) can carry three more kinds of frame. Each needs its own file, uploaded with the same token scope. Unlike a source map, a missing file never delays an error: errors that arrive before the upload stay unreadable, and later ones are read.

### R8 mappings

A minified release build renames classes and methods. Upload R8's mapping for each build, named by the build's `versionCode`, which every session reports:

```sh
patchpilot symbols upload --r8 android/app/build/outputs/mapping/release/mapping.txt --app-build 412 [--app-version 1.4.0]
```

Upload after every release build with a new `versionCode`. Two different builds sharing one `versionCode` (two flavors, say) can't both have their mapping; the first one uploaded wins.

### Native code and Flutter's split debug info

Native frames in tombstones and ANR traces carry the library's GNU build ID. Upload the unstripped library, before stripping, or Flutter's `--split-debug-info` output:

```sh
patchpilot symbols upload --native app/build/intermediates/merged_native_libs/release/out/lib/arm64-v8a/libmyapp.so
patchpilot symbols upload --native build/debug-info/app.android-arm64.symbols --native build/debug-info/app.android-arm.symbols
```

The CLI reads the file on your machine and uploads only a line table: function names, source files and line numbers by address. The library itself never leaves your machine. A file without a GNU build ID (link with `--build-id`, the NDK's default) or without symbols and DWARF is refused before anything is sent.

For a Flutter app built with `--obfuscate --split-debug-info`, the same upload makes Dart stack traces readable again: function, file and line. Type names in error messages stay obfuscated.

## Packages of a build

The issue page lists the packages each event's build was made with. They come from your CI, not from devices: after the lockfiles are final, upload them for the version and build the app reports.

```sh
# Flutter
patchpilot monitor packages --platform android --app-version 4.2.0 --app-build 412 --lockfile pubspec.lock
# React Native on iOS, JavaScript and pods together
patchpilot monitor packages --platform ios --app-version 4.2.0 --app-build 412 --lockfile package-lock.json --lockfile ios/Podfile.lock
```

The CLI reads `pubspec.lock`, `package-lock.json` (npm 7 or later), `yarn.lock` and `Podfile.lock`, and sends only names and versions: up to 2,000 packages, with an API token that has `symbols:write`. Uploading again for the same build replaces the list.
