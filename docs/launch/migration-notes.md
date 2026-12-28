# Migration notes

Last checked: 2026-12-28. What an integrator changes between SDK versions, and the rules the server follows so that SDKs already inside shipped apps keep working. Versions and commits: `CHANGELOG-sdk.md`.

No SDK is published yet, so no customer app runs any of these versions today. The notes apply from the first public release.

## React Native OTA SDK 0.1.0 to 0.2.0

The JavaScript API only gains functions: `checkStoreUpdate`, `startStoreUpdate`, `completeStoreUpdate` and `openStore` (`src/store.ts`). Existing calls are unchanged.

1. Deploy the server first. 0.2.0 adds `osVersion` and `sdkVersion` to each event batch. A server without migration 00038 refuses those batches as unknown fields, and the SDK drops a refused batch, so telemetry from 0.2.0 apps is lost until the server is updated (ADR-0017 amendment, "OS and SDK version").
2. Upgrading the SDK changes native code, so the app gets a new native runtime. Run `patchpilot embed` again and ship a store build. Updates built for the old runtime do not reach the new build; publish updates for the new runtime as well while both are installed.
3. On Android the SDK now depends on `com.google.android.play:app-update:2.1.0`, which lives on Google's Maven repository. React Native apps already list `google()` in their repositories.
4. If telemetry is on (`patchpilot embed --telemetry`), the app now sends the OS version (major.minor) and the SDK version. Update the app's own privacy notice and store privacy answers if they list what is sent.

## Data SDKs before their first release

These changes happened before 0.1.0 was published. They matter only to someone who built against a local copy.

- The Maven group moved from `dev.patchpilot` to `io.github.sohantalukder` (`b0faa29`). Change the dependency coordinates.
- The Kotlin SDK reports `data_available` where it used to report `updated` (`898d015`), matching Swift.
- Neither SDK follows redirects. A check URL behind a redirect fails instead of following it.

## Flutter plugin and React Native data SDK after the native SDKs are published

Both wrap the Kotlin and Swift SDKs. Today they need local copies of them. Once those are published (`docs/sdk/publishing.md`):

- Flutter: the plugin stops reading the Kotlin SDK from Maven Local and pulls the Swift package from its own repository instead of a path. Remove any `publishToMavenLocal` step from the app's build scripts.
- React Native data: remove `mavenLocal()` and the `pod 'PatchPilotData', :path => ...` line from the app's Podfile.

## Dashboard RPC package

`@sohantalukder/patchpilot-rpc` serves the PatchPilot frontends only. RPC contracts change in this repository; the frontend bumps the package version. It is not a public API and has no compatibility promise for anyone else.

## Rules for the server and the protocols

Shipped apps keep an SDK version for years, and PatchPilot cannot update it. The plan requires backward compatible contracts for distributed SDKs (IMPLEMENTATION_PLAN.md §15). These rules follow from that and from how the code parses input today.

1. Deploy the server before any SDK that sends something new. Device-to-server fields are added as optional, so older SDKs keep working. The delivery API decodes strictly and refuses unknown fields, which is why the order matters.
2. The server never removes or changes the meaning of a field, status or endpoint that a released SDK uses under `/v1`. A breaking change gets a new path or a new protocol number, served next to v1 for as long as v1 SDKs report in.
3. Signed documents (roots, manifests, deployment steps, data revisions) are parsed strictly on the device: unknown fields, duplicate keys and trailing data are refused (`docs/spec/update-protocol-v1.md`). A new field in a signed document therefore needs a new `manifestVersion`, `deploymentVersion` or `dataVersion`, and devices on the old SDK must keep receiving the old version. How the server would tell old devices from new ones is TBD: the check request carries `protocol 1` today, and no v2 negotiation is designed.
4. Answers that are not signed (`no_update`, `temporarily_unavailable`, errors, timeouts) never change what a device runs. A new status that an old SDK does not know must also leave it running what it has. `store_update_available` is reserved and not sent.
5. The trust root is embedded in the store build. A new root must be signed by the old root's threshold. A lost root needs a new store release (`docs/ops/key-rotation.md`).
6. Each React Native minor version needs a new SDK release, tested on both platforms. The CLI refuses React Native versions the SDK does not support.
7. Record each contract change in the matching ADR amendment and in `CHANGELOG-sdk.md`, with the deploy order.
