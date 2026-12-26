# P10.1 security note: store release adapters

Scope: ADR-0031 and the store clients `internal/storeapi/play` and `internal/storeapi/appstore`, plus the fakes in `internal/storeapi/storetest` (slice 1); saved keys, approvals, the worker jobs and `/v1/store/check` (slice 2, the last section). Slice 3 adds the CLI and extends this note. Nothing here has run against a real Play or App Store Connect account yet; that is the slice 6 smoke test. This note is not a review or a penetration test.

## What is at stake

A Play service account key or an App Store Connect API key can publish a build to every user of an app. Whoever holds one can push a malicious build to production, halt a rollout or pull an app from review. Keeping the key away from people and systems that don't need it is the main control, and PatchPilot can only do that for keys it holds.

## Credentials

- **CLI-only mode (default).** The key stays on the customer's machine or CI. The CLI reads it from a file or the environment, never writes it to PatchPilot's config and never prints it (slice 3). PatchPilot's servers never receive it.
- **Stored mode (optional, slice 2).** The key is sealed with AES-256-GCM under a key derived from `STORE_CREDENTIAL_KEY` with its own HKDF label, bound to the connection row, and only a hint is shown afterwards: the service account email, or the key ID and issuer. Without `STORE_CREDENTIAL_KEY`, storing is off and CLI-only mode still works.
- **Checked before use.** `play.New` accepts only JSON with `type` `service_account`, a `client_email` and a PEM RSA private key. Anything else is `ErrBadCredential` before any network call, for example an OAuth client file, an `authorized_user` file or an EC key. `appstore.New` needs an issuer ID, a key ID and a PKCS#8 P-256 `.p8` (`internal/signing.ParsePrivateKeyPEM`). The error messages name the problem and never quote the file.
- **Pinned token endpoint.** A Play key file names its own `token_uri`. The client ignores it and always sends the signed assertion to `https://oauth2.googleapis.com/token`, so a doctored key file can't make the worker post a signed assertion to another host.
- **Apple tokens are short-lived.** A fresh ES256 JWT is signed for every call and expires after 15 minutes (Apple allows 20). No token is cached, logged or returned.

## Least privilege

Customers should create a key that can do only what they use. The public docs (slice 4) will carry these instructions.

- **Google Play.** Create a service account in a Google Cloud project with no IAM roles; access is granted in Play Console only. In Play Console, invite it under Users and permissions and give it app-level permissions on the apps it publishes:
  - "View app information" (read only) for status;
  - "Release apps to testing tracks" for uploads to internal, closed and open testing;
  - "Release to production, exclude devices, and use Play App Signing" only if it should promote to production.

  Leave out account-level permissions, financial data, store listing, policy and user management. The permission names are as Google showed them on 2026-12-26 and may change.
- **App Store Connect.** Use a team key, not an individual key. Apple's roles are coarse. Uploading builds and managing TestFlight groups needs at least the Developer role. Creating versions, submitting for review and managing phased release needs App Manager. Admin is never needed. Uncertain: we haven't confirmed Apple's exact role matrix for the Build Uploads API against a real account; the slice 6 smoke test will settle it, and this note will be corrected then.

## Approvals and what they guarantee

- **With a stored key**, PatchPilot runs a production step only after a second member approves it (requester and approver differ, step-up within 10 minutes, a digest over the canonical request, 7-day expiry; ADR-0015 rules). Members can't get the key back from PatchPilot.
- **In CLI-only mode**, the CLI asks the API whether a production step needs approval and stops until it has one. The customer holds the key, so anyone with it can skip PatchPilot entirely and make the change in Play Console, App Store Connect or a script. PatchPilot can record, remind and report in this mode, but it can't prevent anything. The console and docs say so.
- **Reporting is not a lock.** What PatchPilot shows is what its CLI reported or what a sync read. A change made in the store's own console appears only after the next sync (stored mode) and never in CLI-only mode.

## Reviews and concurrent edits

- **A review in progress is never cancelled.** Every Play commit uses `changesInReviewBehavior=ERROR_IF_IN_REVIEW`. Play's default is to cancel the changes in review and resubmit. The refusal becomes `ErrReviewInProgress`, and the edit is deleted. Uncertain: Google documents the behaviour but not an error code, so the client recognises the refusal by the word "review" in a 4xx message. The fake uses the message we expect; the smoke test must confirm the real one. On iOS the client reuses an open submission and never cancels one that is waiting for review or in review.
- **One edit per operation, retried once.** Play allows one open edit per account, and any commit ends every other open edit. If our edit is ended mid-operation, the client starts over once with a new edit, then gives up with `ErrEditConflict`. The whole operation runs again on the retry: an upload is uploaded again, and a release change is recomputed from the track as it is then, so a retry never writes stale track state. Uncertain: Google doesn't document an error code for an ended edit; the client treats HTTP 409, an error reason starting with `edit`, or a message mentioning an edit being deleted, expired, no longer valid or in conflict as one.
- **Edits are cleaned up.** Every failure path and every read-only operation deletes its edit, best effort, with its own timeout even after the caller's context ended. An edit we fail to delete expires on its own.
- **Replay.** A Play commit is not idempotent in general, but each one says what the track should look like, not what to add to it. Repeating "inProgress at 0.5" leaves the same state. Repeating an upload creates a new version code; Play refuses a version code it already has. Apple build uploads are keyed by version and build number, which Apple refuses to reuse.

## Tracks and names

Play's documented track names are `production`, `beta`, `alpha` and `internal`, plus custom closed tracks. Uncertain: some Play documentation calls the internal track `qa`. The CLI and worker must read track names from `tracks.list` (`play.Client.Tracks`) rather than hard-code them; the fake uses `internal`.

## Redaction and logs

- Neither client logs anything. Google's client gets a discarding logger, so `GOOGLE_SDK_GO_LOGGING_LEVEL` can't turn on its request logging in our processes.
- Errors carry the store's message, the HTTP status and Apple's error code, never the key, an access token, a JWT or a presigned URL. Apple's upload part errors drop the URL (its query is a short-lived credential) and keep only the host. Google's OAuth errors are reduced to their error code.
- Apple upload parts are sent to the presigned URL without the API token, which the fake checks (`PartsCarriedToken`).
- Request logs: PEM blocks and JWTs were already masked, and a JSON body's `private_key` field is redacted by its name. Slice 2 also masks a private key PEM block that a truncated body cut off before its END line, including JSON-escaped `\n`. The `ConnectStore` RPC keeps its request body out of the log entirely, because the proto JSON carries the key in base64, which no pattern recognises.

## Egress

- Production clients talk only to `androidpublisher.googleapis.com` (API and `/upload/` paths), `oauth2.googleapis.com` and `api.appstoreconnect.apple.com`. Base URLs change only through `WithTestServer`, which only tests use.
- Apple upload parts go to whatever presigned `https` URLs Apple returns, so the CLI needs open egress to Apple's upload storage. The worker never uploads, so the worker's egress allowlist (slice 2) adds only the three API hosts.
- Certificate validation is Go's default everywhere. Upload operation URLs that aren't `https`, have no host, or fall outside the file's byte range are refused.

## Availability and limits

Every call has a timeout: one minute for metadata calls, ten minutes for one upload chunk or part, and one hour for waiting on Apple's processing when the caller set no deadline. Apple 429s are retried at most three times, waiting `Retry-After` (capped at 20 seconds) or a short backoff. Play's resumable upload retries 5xx and 429 per chunk inside Google's client. Apple answers are read up to 8 MiB.

## Uncertain API facts to confirm in the slice 6 smoke test

- App Store Connect Build Uploads: the shape of `buildUploads.attributes.state` (`state` with `errors[]` of `code` and `description`), the `build` relationship on a completed upload, and `sourceFileChecksums` as `{"file": {"hash", "algorithm": "SHA_256"}}`. The client follows our reading of Apple's documentation; only the fake has answered it.
- The Play error text for a review in progress and for an ended edit (above).
- Whether Play answers an unknown package with 404 "Package not found" (mapped to "app not found in Play Console: create it and upload the first build by hand"), or with 403 when the service account can't see the app. A 403 maps to the permission error, which tells the customer to check the app's permissions.
- Apple's role requirements (above).

## Tests (slice 1)

`go test -race ./internal/storeapi/...`:

- **Play** (`play/*_test.go`): a 9 MiB bundle in three resumable chunks with progress, and a small one in one multipart request. An ended edit is retried once, and a second conflict gives up. A review in progress is refused with no review cancelled and no edit left open. The rollout path draft → inProgress 0.1 → 0.5 → halted → inProgress → completed keeps the old completed release until the new one completes. Priority rules and the other release rules are refused before any call. An unknown package gives the "create it by hand" error, and an unknown track deletes its edit. Credential parsing covers a non-JSON file, the wrong `type`, a missing email, a broken key and an EC key, and no error quotes the key.
- **App Store Connect** (`appstore/*_test.go`): an IPA in four presigned parts with no token on the parts, followed by a checksum commit, polling and `FindBuild`. Processing failures are reported: a FAILED upload with Apple's code and an INVALID build. The JWT header and claims are verified with the public key and refused with another key. 429 retries succeed, and the client gives up after four tries. Exact bundle ID matching, the TestFlight group, version create and reuse, attach, submit, reuse of an open submission, phased release start, pause, resume and complete, and a refusal to move a completed phased release. Non-https part URLs are refused. Credential parsing covers missing IDs, non-PEM input, the wrong PEM type and an RSA key file.

## Slice 2: saved keys, approvals and the worker

- **A saved key is write-only.** customer-api can write `store_connections.credential_sealed` but has no SELECT on it (tested), and no RPC or REST response carries it, only the hint. The `ConnectStore` request body is never logged. The worker can SELECT the sealed key but not the hint, and the delivery API can't read the table at all. The sealed value is bound to its row ID and to its own HKDF label under `STORE_CREDENTIAL_KEY`. A copy pasted into another row doesn't open: the worker records `failing` with "the saved key can't be read on this server; connect it again" (tested). Use a different `STORE_CREDENTIAL_KEY` from `WEBHOOK_SECRET_KEY`. Changing it makes every saved key unreadable.
- **Checked before saving, offline.** customer-api parses the key with the slice 1 constructors. A bad key is refused with a message that never quotes it, and nothing is stored. The worker then proves access with one read-only call.
- **What a member with `store.manage` can do with a saved key.** Through PatchPilot they can queue any Play track change or iOS phased release or review step; nothing else. A production step needs a second member with `store.approve`, signed in within 10 minutes, naming the exact digest, while the owner's rule is on (the default). They can't read the key back or make the worker upload a build. An owner can turn the rule off for a platform; that is audited (`store_connection.approval`).
- **Run at most once.** `store_execute` moves an action from approved to executing before any store call and never retries a store call. If the worker dies mid-call, the next attempt marks the action failed with "outcome unknown", and a sync shows what the store did. A request expires 7 days after creation; a rejected, expired or used request can't run (tested for CLI claims and approvals).
- **CLI-only mode is advisory.** The check, approval and claim flow records who asked and who approved, but the customer holds the key and can skip it (ADR-0031 §3). Any token with `store:write` in the organization can claim an approved CLI request.
- **Messages kept from the store** (`last_error`, an action's result) come from the store clients' errors, which never hold keys or tokens. They are masked with the log redaction patterns anyway and clipped to 300 characters. A CLI's finish message is treated the same way.
- **Syncing can end another tool's Play edit** (ADR-0031 amendment §7). Syncs run every 30 minutes per saved key and on demand.
- **Egress.** The worker reaches `androidpublisher.googleapis.com`, `oauth2.googleapis.com` and `api.appstoreconnect.apple.com` through the egress proxy's allowlist (`infra/deploy/egress-allowlist.txt`) via `HTTPS_PROXY`. It never needs Apple's upload storage hosts.
- **`/v1/store/check` is advice, not authority.** It names a version, never a URL or store ID, so a forged or replayed answer can at worst show a wrong "update available" prompt. The app opens its own store page.
- **Tests** (`make integration`, `tests/integration/store_*_test.go`): RLS on the three tables across organizations and per-role column grants; role and scope refusals audited; the key absent from responses, the request log and the sealed bytes; a copied sealed key refused; the approval flow (self-approval, wrong digest, stale sign-in, single use, rejection, expiry, rule off, iOS always production); the worker's verify, sync and execute against the fake stores, with audit events and `store.*` webhooks; `/v1/store/check` answers; a Flutter, native and Kotlin Multiplatform app each used.

## Slice 3: the CLI (`patchpilot store …`)

- **Where the key comes from.** `--key` or `PATCHPILOT_PLAY_KEY_FILE` for Play; `--key`, `--key-id` and `--issuer-id`, or `PATCHPILOT_ASC_KEY_FILE`, `PATCHPILOT_ASC_KEY_ID` and `PATCHPILOT_ASC_ISSUER_ID` for Apple. The CLI reads the file (8 KiB at most) only to open a store client and never writes it to its config, prints it or sends it to PatchPilot. Errors name the path, not the contents. The unit tests scan every output and every request to the stub API for the PEM header and a piece of the key body.
- **Saving a key stays in the console.** `ConnectStore` and `DisconnectStore` are console RPCs for a signed-in member with `store.connect`; there is no REST endpoint for API tokens, so a CI token can't store or remove a key. `patchpilot store connect|disconnect` prints where to do it and exits 1.
- **Approvals from the CLI.** Before a production step the CLI calls `actions/check`. When approval is needed it prints the request ID, the digest and the expiry, and exits 3. With `--request <id>` it reads the request, checks that the canonical request hashes to the digest and names exactly the change this command would make (app, platform, op, track, version codes, share, priority, version, build, phased), and refuses a mismatch before claiming. It claims with the digest, runs the store call, and always finishes the request: `failed` with the store's message when the call fails. A request is never claimed when the store state needed to build the change (the staged Play release, the App Store version or build) can't be read first.
- **Still advisory.** All of this holds only for people using the CLI. Anyone with the key can make the same change in Play Console, App Store Connect or a script (ADR-0031 §3).
- **Reporting never undoes a store change.** After a store change the CLI reports it; if PatchPilot doesn't take the report, the CLI prints a warning and still exits 0.
- **Uploads.** Uploads go only to testing tracks (`--track production` is refused; production goes through `promote`) and to TestFlight. The `.aab` and `.ipa` go straight to Google and Apple; PatchPilot never receives them.
- **Not done.** The CLI does not read the version from the `.ipa`'s `Info.plist` (Xcode writes it as a binary plist, which needs a parser the standard library lacks), so `--version` and `--build` are required. The Android version name isn't read from the bundle either; `--version` records it, and the version code is used without it.
- **Tests.** `go test ./internal/cli -run TestStore` (fake stores and a stub API) and `TestStoreWholeFlowThroughTheCLI` in `make integration` (the real CLI against the customer API and the fake stores, with a second member approving every production step through `DecideStoreAction`).

## Slice 6: real-store smoke test runbook (not run yet)

Slice 6 tested everything against the fake stores only. The founder hasn't provided Play or App Store Connect credentials, so no call has gone to Google or Apple, and the items under "Uncertain API facts" above are still open. Until this runbook has been run, the real-store smoke test is not done; never report it as passed.

### What the founder prepares

Play:
- A Play Console app for a test package (for example `dev.patchpilot.smoketest`), with its first `.aab` uploaded by hand. Play's API can't create an app or take its first upload.
- A Google Cloud service account linked to the developer account, with access to that one app and only "Release apps to testing tracks", plus "Release to production…" if the promote step runs too. Download its JSON key once.
- Two more `.aab` builds of the same package with higher version codes, signed with the upload key.

App Store Connect:
- An app record with a bundle ID, and a TestFlight internal group (for example `Smoke`).
- A team API key with the App Manager role. Note the key ID and issuer ID, and download the `.p8` once.
- An `.ipa` exported for App Store Connect with a version and build that haven't been uploaded yet.

PatchPilot:
- A PatchPilot app whose platforms use the same package and bundle ID, linked with `patchpilot init --app <slug>`, and an API token with `apps:read` and `store:write`.
- A second member who can approve store requests in the console, unless production approval is turned off for the test.

### Where the keys go

The keys never go into chat, the repository, shell history or a ticket. Keep the files outside the repository with mode 600, and pass them through the environment from the Keychain. For example, store each value once with `security add-generic-password -s patchpilot-smoke -a <name> -w` (with no value after `-w`, it prompts) and read it back in the shell that runs the test:

```sh
export PATCHPILOT_API_URL=http://127.0.0.1:8080
export PATCHPILOT_TOKEN="$(security find-generic-password -s patchpilot-smoke -a api-token -w)"
export PATCHPILOT_PLAY_KEY_FILE=~/.patchpilot-smoke/play-service-account.json
export PATCHPILOT_ASC_KEY_FILE=~/.patchpilot-smoke/AuthKey.p8
export PATCHPILOT_ASC_KEY_ID="$(security find-generic-password -s patchpilot-smoke -a asc-key-id -w)"
export PATCHPILOT_ASC_ISSUER_ID="$(security find-generic-password -s patchpilot-smoke -a asc-issuer-id -w)"
```

Delete the key files and revoke the service account key and the API key when the test is over, unless they are kept on purpose for the next one.

### Commands

From the linked project directory, with `make build`'s `bin/patchpilot`:

```sh
PP=bin/patchpilot
$PP store status                                       # the store answers, and the key works

# Play: upload to internal testing, then read it back.
$PP store upload --platform android --file app-v2.aab --track internal --version 1.0.1
$PP store status --platform android

# Play production (optional): a staged rollout needs an approval first.
$PP store promote --platform android --to production --version-code <code> --rollout 10 --priority 2
#   exit 3 prints a request ID; approve it in the console, then:
$PP store promote --platform android --to production --version-code <code> --rollout 10 --priority 2 --request <id>
$PP store rollout --platform android --pause      # each production step asks for approval the same way
$PP store rollout --platform android --resume

# App Store Connect: upload to TestFlight, then read it back.
$PP store upload --platform ios --file App.ipa --version 1.0.1 --build 2 --testflight-group Smoke
$PP store status --platform ios
```

`submit` sends a build to App Review. Leave it out unless the founder wants a review of the test app.

### What to record

- Each command's exit code and output, with key IDs shortened. Grep the output for `PRIVATE KEY` and for the service account's key ID; neither may appear.
- The Store page and the audit log in the console after each step, and the webhook deliveries if a webhook is set up.
- For each item under "Uncertain API facts":
  - Build Uploads: the real `buildUploads` response shape (`state`, `errors[]`, the `build` relationship), which `upload --platform ios` waits on.
  - Play's error message when a review is in progress. Submit a production change by hand in Play Console first, then run `store rollout`.
  - Play's error for an ended edit. Open and commit an edit in Play Console while an upload runs.
  - What Play answers for an unknown package: run `store status` against a package the service account can't see.
  - Whether App Manager is enough for every step, and whether Developer is enough for upload and TestFlight.
  - The internal track's name in `tracks.list` (`internal` or `qa`).
- Update this note and ADR-0031 where the real answers differ from the fake.
