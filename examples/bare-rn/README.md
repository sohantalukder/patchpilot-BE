# Bare React Native: registering store builds

This is the release integration skeleton from P3. It shows where `patchpilot` fits into a bare React Native app's release pipeline. It does not deliver over-the-air updates: those need the SDK (P6) and signed artifacts (P4).

What it needs:

- React Native 0.89.x with the New Architecture and Hermes (ADR-0008). Expo projects are refused.
- An app registered in the dashboard (Organizations → your org → Apps → Register app). Note its slug.
- An API token with the `apps:read` and `releases:write` scopes (Organizations → your org → API tokens).

## Once per project

```sh
patchpilot login --api-url https://api.example.com   # paste the token when asked
cd my-app
patchpilot init --app my-app                         # writes patchpilot.json; commit it
patchpilot doctor                                    # checks token, link and both fingerprints
```

`patchpilot.json` holds only the app ID and slug, never a token.

## Every store build

Register the build right after you build the binary you upload to the store, from the same checkout, after `npm install` and `pod install`:

```sh
patchpilot release register --platform android --version 1.4.0 --build 42
patchpilot release register --platform ios --version 1.4.0 --build 42
```

The CLI reads the project and sends the runtime inputs: the React Native and Hermes versions, native modules, Gradle and Pods lockfiles, native source, build variant and ABIs (ADR-0012). The server computes the fingerprint. Builds with the same native runtime share a runtime; a native change gives a new one, so the build can never receive JavaScript compiled for different native code.

## In CI

CI uses environment variables instead of `login`. Store the token as a secret.

```yaml
# .github/workflows/release.yml (excerpt)
- name: Register the Android build with PatchPilot
  env:
    PATCHPILOT_API_URL: https://api.example.com
    PATCHPILOT_TOKEN: ${{ secrets.PATCHPILOT_TOKEN }}
  run: patchpilot release register --platform android --version "$VERSION" --build "$GITHUB_RUN_NUMBER"
```

`patchpilot status` shows the app, its channels (production is protected) and the latest releases.
