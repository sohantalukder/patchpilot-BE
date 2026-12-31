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
