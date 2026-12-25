# P6 security and test note: React Native SDK

Scope: the bare React Native SDK (`sdk/react-native`), the build-time runtime registration (`POST /v1/apps/{appId}/runtimes`), the CLI `embed` and `bundle` commands, and the sample app. Design: ADR-0016. The protocol itself (ADR-0005, ADR-0014, ADR-0015) is unchanged and still awaits its independent review; until then no customer app may turn updates on.

## Threats and controls

| Threat | Control | Evidence |
|---|---|---|
| Attacker-controlled bundle runs on a device | Content and deployment envelopes must verify against the root embedded in the store build (threshold of content keys, threshold of deployment keys scoped to the channel); every file's length and SHA-256 must match the signed manifest before staging and again before each start | Vectors in Kotlin and Swift; engine scenarios (wrong signer, altered download, tampered file); Android device: only signed updates ran |
| Server or storage compromise serves other content | The server holds no keys; a presigned URL proves nothing and every byte is hashed against the signed manifest while streaming, capped at the signed size | Engine scenario "altered download is refused"; device run with the object store unreachable staged nothing |
| Replay of an old deployment or rollback to old content | Generation must be above the stored one; the device persists it with the staged update | Vectors "replayed" and "older generation"; engine scenario "replayed generation is refused" |
| Content for other native code | Target (app, platform, runtime, channel) checked in the deployment and the manifest; the runtime ID comes from the store build's embedded file | Device: update built for another runtime was never offered |
| Broken update bricks the app | Native code picks the bundle before React; a candidate that starts twice without `markHealthy` is quarantined; the embedded bundle never changes | Android device and iOS simulator: crashing update ran twice, then the last good update ran with the reason shown |
| Malicious JSON (duplicate keys, unknown fields, huge numbers, deep nesting, path traversal) | Own strict readers in Kotlin and Swift; schema allowlists; path rules (relative, NFC compared as bytes, no `..`, unique ignoring case) | All 13 parse-layer vectors pass in both SDKs |
| Tampered state file | Update IDs must be UUIDs and paths pass the path rules before any file access; the stored root chain is re-verified from the embedded root on every load; an unreadable state resets to the embedded bundle | Engine scenarios; code review |
| Downgrade to plain http or redirect to another host | https only, plain http only to the device's own loopback; redirects are not followed on either platform | Engine scenario "plain http download outside loopback is refused" |
| Partial or interrupted download activates | Files go to a temp folder, are fsynced and hashed, and the folder is renamed into place only after every file passes; the state is written temp-fsync-rename under a file lock | Device run with the object store unreachable; temp folder cleaned in engine scenarios |
| Store upgrade runs an old downloaded bundle over a newer store bundle | The binary identity (runtime, embedded file digest, version code and install time on Android; version, build and executable on iOS) drops downloaded updates when it changes | Android device: reinstall ran the store bundle at generation 0 |
| Build embeds a URL or root devices would refuse | `embed` applies the SDK's URL rule, checks the root's self-signature and app, and refuses a root expiring within 30 days | `TestCheckDeliveryURL`, `TestSelfSignedAcceptsLaterVersionsOnlyWithOwnRootKeys` |
| Runtime registration abused across tenants or without scope | Same token scope (`releases:write`), tenant context and RLS as release registration; the server computes the fingerprint | `TestRuntimeRegisteredAtBuildTimeIsReusedByTheRelease` (403 without scope, 404 for another tenant, 400 for JSC, audited) |

## Known limits

- Health detection: an update that renders its first screen and breaks after the 5-second window stays. A swipe-away counts as a start. No telemetry yet (P7).
- File tampering on a device was tested in the engine scenarios, not on a phone: a release build's private storage can't be modified without root.
- iOS was proven on the simulator. A physical iPhone needs a personal Apple team (the only teams on the build machine belong to companies) and https the phone trusts.
- The installation ID is random and app-scoped, but it is stable, so the delivery API can count checks per installation. It is not tied to an account or a device identifier.
- `markHealthy` is the app's promise. An app that never calls it quarantines every update after two starts, which is safe but useless.
- The sample's network security config allows cleartext to loopback for local testing only.
