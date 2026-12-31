# PatchPilot sample: bare React Native 0.89

A React Native 0.89.1 app (New Architecture, Hermes, no Expo) wired to the PatchPilot SDK. Release builds start the verified update the SDK picks, or the embedded bundle. The screen shows which bundle runs, the channel and generation, what waits for a restart and anything set aside. `release.ts` holds the label each update changes, so a device shows which JavaScript it runs.

The SDK's own README (`sdk/react-native/README.md`) explains the integration. This file is the local walkthrough.

## What it needs

- The local stack: `make dev migrate`, then `make run-customer`, `make run-delivery` and `make run-worker` in the repository root.
- An app registered in the dashboard and an API token with `apps:read`, `releases:write`, `artifacts:write`, `roots:write`, `updates:write` and `deployments:write`. In CI, set `PATCHPILOT_API_URL` and `PATCHPILOT_TOKEN`; locally, `patchpilot login` works too.
- `npm install` (the SDK is installed as a packed copy, see `.npmrc`) and `cd ios && pod install`.

## Once

```sh
PP=../../bin/patchpilot           # make build
$PP init --app <slug>             # writes patchpilot.json; commit it
mkdir -p .keys && chmod 700 .keys # git-ignored; test keys only
$PP keys generate --out .keys/root.pem
$PP keys generate --out .keys/content.pem
$PP keys generate --out .keys/deployment.pem
$PP root create --version 1 --root-key .keys/root.pem.pub --content-key .keys/content.pem.pub \
  --deployment-key .keys/deployment.pem.pub --out .keys/root-v1.json
$PP sign --type root --key .keys/root.pem --in .keys/root-v1.json --out .keys/root-v1.signed.json
$PP root push .keys/root-v1.signed.json
```

## Each store build

```sh
$PP embed --platform android --delivery-url http://127.0.0.1:8082 --channel staging
cd android && ./gradlew assembleRelease && adb install -r app/build/outputs/apk/release/app-release.apk
adb reverse tcp:8082 tcp:8082 && adb reverse tcp:58333 tcp:58333   # delivery API and local object store

$PP embed --platform ios --delivery-url http://127.0.0.1:8082 --channel staging
cd ios && xcodebuild -workspace PatchPilotSample.xcworkspace -scheme PatchPilotSample \
  -configuration Release -sdk iphonesimulator -derivedDataPath build/sim
```

Register the build too, so the dashboard lists it: `$PP release register --platform android --version 1.0 --build 1`.

## Each update

Change `release.ts` (or any JavaScript or image), then:

```sh
$PP bundle --platform android
$PP update create --platform android --bundle build/patchpilot/android/bundle/index.android.bundle \
  --assets build/patchpilot/android/assets --key .keys/content.pem
$PP deploy create --update <update id> --channel staging --max-percent 100
$PP deploy step <deployment id> --percent 100 --key .keys/deployment.pem
```

The app checks at launch and when you tap "Check for update". Close and reopen it to start the update. To see the fallback, make `release.ts` throw: the update crashes twice, then the app goes back to the last good bundle and says why. `deploy step <id> --withdraw` sends the app back to its store bundle.

## Monitoring

The app also starts `@sohantalukder/patchpilot-react-native-monitor` at the top of `index.js` (with `sendDebug: true`, so debug builds send too). The "Monitoring" card has a consent switch, "Send test error" and "Capture an error", which sends a handled `Error` with a `TypeError` cause, and "Throw an uncaught error": in a release build it ends the app, and the error, already on disk, goes out on the next launch. Records wait on the device until consent is granted. Write the embedded file per platform with the ingest API's address (`make run-ingest`, port 8084); the Android build reads it from `patchpilot/android/` as an asset, and the iOS target bundles `patchpilot/ios/PatchPilotMonitor.embedded.json`, so write the iOS file before an iOS build:

```sh
$PP monitor embed --platform android --ingest-url http://127.0.0.1:8084 --channel staging
cd android && ./gradlew installDebug && adb reverse tcp:8084 tcp:8084
$PP monitor embed --platform ios --ingest-url http://127.0.0.1:8084 --channel staging
```

Publish the Kotlin core to Maven Local first: `cd sdk/kotlin && ANDROID_HOME=~/Library/Android/sdk ./gradlew :patchpilot-monitor:publishToMavenLocal`.

## Files that stay out of git

`.keys/` (signing keys), `build/` (update output) and the `patchpilot/*/*.embedded.json` files (written per build, with local URLs here). `android/app/src/main/res/xml/network_security_config.xml` allows plain http to the device's own loopback for this local setup; a production app removes that domain config.
