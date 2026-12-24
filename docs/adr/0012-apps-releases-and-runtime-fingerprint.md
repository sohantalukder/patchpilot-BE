# ADR-0012: Apps, releases and the runtime fingerprint

Status: Accepted (P3, 2026-12-24)

## Context

P3 registers customers' apps and their store builds, so that later phases can decide which over-the-air update a build may run. A build may only receive JavaScript compiled for exactly its native runtime. ADR-0008 fixed the target line (React Native 0.89.x, New Architecture, Hermes V1) and listed the fingerprint inputs in outline. This ADR makes them exact.

## Model

Tenant tables (ADR-0004: `org_id` on every row, `UNIQUE (org_id, id)`, forced RLS). Children reference parents with composite keys that include `org_id`, so a row can never point into another organization.

| Table | Meaning | Mutable |
|---|---|---|
| `apps` | One product: name, a slug unique in the org (used by the CLI), framework `react_native_bare` | name only |
| `app_platforms` | The app on `android` (package name) or `ios` (bundle ID) | no |
| `channels` | Where updates go: `production` (protected) and `staging` are created with the app | no (P3) |
| `runtimes` | A registered native runtime: platform, fingerprint and its canonical inputs | never |
| `releases` | A store build: platform, version, build number, and the runtime it was built with | never |

A release references its runtime through `(org_id, app_id, platform, runtime_id)`, so a release can't claim a runtime of another app, another platform or another organization. The database enforces this, not only the service.

The production channel is protected: it can't be deleted or renamed, and from P5 a deployment to it needs approval.

## Runtime fingerprint

The CLI collects the inputs from the project at build time. The server never trusts a client-sent hash: it validates the inputs against the schema below, recomputes the fingerprint and stores both.

Inputs, version 1 (`schema: 1`). Every field is required unless marked optional.

| Field | Source | Rule |
|---|---|---|
| `platform` | CLI flag | `android` or `ios` |
| `framework` | `node_modules/react-native/package.json` | `react-native` |
| `frameworkVersion` | same | must be in the supported line, `0.89.x` |
| `engine` | build config | `hermes` (JSC is unsupported) |
| `engineVersion` | `node_modules/hermes-compiler/package.json` | non-empty |
| `newArchitecture` | RN ≥ 0.82 is New Architecture only | `true` |
| `nativeModules` | every dependency that ships native code (`android/` or `*.podspec`) | sorted `name@version` list |
| `nativeLockDigest` | Android: Gradle build files, `gradle.properties`, version catalogs and Gradle lockfiles. iOS: `Podfile.lock` | SHA-256 hex over the files, each as `path\0bytes\0`, in path order |
| `nativeSourceDigest` | Android: `android/app/src/**`. iOS: `ios/**` except `Pods/`, `build/`, `*.xcworkspace/xcuserdata` | SHA-256 hex, same framing |
| `buildVariant` | CLI flag | Android build type or flavor+type, iOS configuration; 1–64 of `[A-Za-z0-9_-]` |
| `abis` | Android `reactNativeArchitectures` in `gradle.properties` (default the four RN ABIs); empty for iOS | sorted list |
| `sdkProtocol` | the PatchPilot SDK protocol | `1` |

Canonical bytes: a JSON object with keys in byte order, no insignificant whitespace, strings in UTF-8 without escapes beyond JSON's required ones, integers in decimal and booleans as `true`/`false`. Fingerprint: `rn1-` followed by the lowercase hex SHA-256 of the canonical bytes. One Go package (`internal/fingerprint`) implements this, and both the server and the CLI use it.

Any change to native source, native dependencies, the React Native or Hermes version, the build variant or the ABI set gives a new fingerprint, so an existing release can't receive bundles built for it. A JavaScript-only change keeps the fingerprint. The digests are safeguards, not proof that a change is safe (plan §6.1); P4 adds server-side artifact checks.

## Unsupported projects

The CLI refuses, and the server's input validation rejects:

- Expo projects: `expo` or `expo-updates` in dependencies, or an `expo` key in `app.json`. Expo's update protocol is out of scope (ADR-0001).
- React Native outside the supported line, JSC, or the old architecture.
- Any `framework` other than `react-native`.

## API surfaces

- Dashboard (Connect RPC, ADR-0010): `AppService` for creating apps and reading platforms, channels, runtimes and releases.
- CLI and CI (REST, API token): `GET /v1/token`, `GET /v1/apps`, `GET /v1/apps/{appId}`, `GET` and `POST /v1/apps/{appId}/releases`, `GET /v1/apps/{appId}/runtimes`. Registering a release registers its runtime in the same transaction, and registering the same runtime again is idempotent.

New API token scopes: `apps:read` and `releases:write`. New member permissions: `apps.read` (every role) and `apps.manage` (owner, admin). In P3 only API tokens register releases (the CLI); members read them in the dashboard.

## Consequences

- A release and its runtime are permanent records; a mistaken build gets a new release, not an edit.
- Native-change detection is only as complete as the listed inputs. Native code outside `android/app/src` and `ios/` (for example a local native module in the JS tree) is covered only through `nativeModules`; that limit is documented and tested.
