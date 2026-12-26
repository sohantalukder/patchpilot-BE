# ADR-0031: Store release adapters for Google Play and App Store Connect

Status: Proposed 2026-12-26, for the P10.1 gate review. Slice 1 builds the store clients (`internal/storeapi`); slices 2 to 6 build the backend model, CLI, console, SDK update prompts and demos on top of them.
Date: 2026-12-26

## Context

Customers already ship over-the-air updates and signed data through PatchPilot, but the store build itself still goes through Play Console or App Store Connect by hand. IMPLEMENTATION_PLAN.md §P10 step 4 and §6.6 ask for store release management through the official store APIs only, with scoped credentials. The founder chose (2026-12-26) to run store changes from the customer's CLI or CI first, with the option of saving a key in PatchPilot so the console can show live status and run rollout actions.

Both stores already have release controls of their own: Play's staged rollouts and its review, Apple's review and its 7-day phased release. PatchPilot sits next to them and can't stand in for them. A customer who holds a store key can do anything that key allows in the store's own console, whatever PatchPilot thinks.

## Decision

1. **Official APIs only.** Google Play goes through the Play Developer API v3 with Google's Go client (`google.golang.org/api/androidpublisher/v3`, v0.319.0) and a service account (`golang.org/x/oauth2/google`). App Store Connect goes through its REST API with our own small client on the standard library. The Go libraries for it that exist are GPL, and the API is plain JSON:API over HTTPS. Nothing scrapes a console, drives a browser, uses Transporter or `altool`, or calls an undocumented endpoint. Each client is a package with no dependency on PatchPilot's database, configuration or domain code, so the CLI and the worker use the same code.
2. **Credentials: CLI first, stored only by choice.**
   - By default the key stays with the customer. The CLI reads it from a file or the environment, calls the store directly and reports the result to PatchPilot. PatchPilot never sees the key, the `.aab` or the `.ipa`.
   - A customer can also save the key in PatchPilot (slice 2). It is sealed with AES-256-GCM under a key derived from `STORE_CREDENTIAL_KEY` and bound to its row, the same scheme as webhook secrets (ADR-0026 §4). Only a hint is ever shown again: the service account email, or the key ID and issuer. The worker opens it only to run a status sync or an action someone allowed, and never uploads a binary.
   - The clients check the credential before any call. A Play key must be a JSON file of `type` `service_account` with a client email and an RSA private key. An Apple key needs an issuer ID, a key ID and a `.p8` file holding a PKCS#8 P-256 private key. Apple's individual keys (no issuer) are not supported.
3. **Approval for production.** A connection's production steps (promotion to the Play production track, a rollout change there, an App Store review submission, phased release changes) need a second member's approval when `production_approval` is on. This reuses the deployment approval rules (ADR-0015): a canonical request and its digest, requester and approver must differ, step-up within 10 minutes, and a 7-day expiry.
   - **With a stored key, PatchPilot enforces it.** The worker runs the step only after the approval is recorded, so a member without approval can't make the change through PatchPilot.
   - **In CLI-only mode, PatchPilot can only ask.** The CLI asks the API whether the step needs approval and stops until it has one. The customer still holds the key, and anyone with it can make the same change in Play Console, App Store Connect or their own script. In this mode the approval is a team convention that PatchPilot records and the CLI respects. The store doesn't enforce it. The docs and the console say this in those words.
4. **Never cancel a review in progress.** Every Play commit sets `changesInReviewBehavior=ERROR_IF_IN_REVIEW`. Play's default, `CANCEL_IN_REVIEW_AND_SUBMIT`, would withdraw changes already in review and resubmit everything. When Play refuses, the client returns "a review is in progress in Play Console: wait for it to finish, then try again" and deletes the edit. On iOS the client reuses an open (`READY_FOR_REVIEW`) review submission and never cancels or edits one that is waiting for review or in review.
5. **Play edits.** One edit per operation: insert, change, commit with the flag above. A read-only operation deletes its edit. Play allows one open edit per account and any commit ends the other open edits, so an edit that another change ended while we used it is retried once from the start, then reported as a conflict. On any failure the client tries to delete the edit, so it doesn't hold up the customer's other tools until it expires.
6. **Play releases.** One call, `SetRelease(pkg, track, release)`, covers upload assignment, promotion, rollout share, halt, resume and complete. The release is written into the track the way Play Console does it:
   - a release with the same version codes is replaced;
   - drafts stay;
   - the completed release stays and keeps serving everyone outside the rollout, until the new release completes;
   - any other staged release is replaced;
   - a draft changes nothing else on the track.

   The client checks Play's rules before any call. `userFraction` must be above 0 and below 1, and only with `inProgress` or `halted`. The in-app update priority must be 0 to 5 and can only be set while the release is new (draft). Later calls keep the priority it already has.
7. **App Store Connect.** The client signs a fresh ES256 token for each call (header `alg` ES256, `kid`, `typ` JWT; claims `iss`, `iat`, `exp` 15 minutes later, `aud` `appstoreconnect-v1`). Apple's limit is 20 minutes. It covers:
   - finding an app by bundle ID;
   - build upload through the Build Uploads API (reserve, send each part Apple asks for, commit with the file's SHA-256), then polling the upload and the build's `processingState` with backoff;
   - adding a build to a TestFlight group;
   - creating or reusing a version and attaching a build;
   - review submission;
   - phased release start, pause, resume and complete;
   - status reads.

   iOS stops at "submitted for review". Release after approval stays with the customer's App Store Connect settings or the phased release.
8. **Limits on every call.** Each API call has a timeout (one minute for metadata, ten minutes for one upload chunk or part). A 429 from Apple is retried at most three times, waiting for `Retry-After` up to 20 seconds. Production code talks only to Google's and Apple's hosts. Tests can point a client elsewhere only with `WithTestServer`, which the fake servers in `internal/storeapi/storetest` use. Upload part URLs from Apple must be `https`, and the API token is never sent to them.
9. **Clear errors.** Store errors map to messages a customer can act on, for example "app not found in Play Console: create it and upload the first build by hand", "the service account is not allowed to do this in Play Console: check its app permissions", or Apple's processing errors with their codes. No error carries the key, an access token, a JWT or a presigned URL.
10. **Not in P10.1:** store listings and metadata, screenshots, pricing, creating Play apps, Android device exclusion, replies to App Store review, macOS, tvOS and visionOS, and forced-update gates.

## Options not taken

- **Store the key by default and run everything from the worker.** Approval would then always be enforced, but PatchPilot would hold every customer's publishing keys and receive their binaries. The founder chose CLI first.
- **fastlane or Transporter from the CLI.** Both are mature, but they add a Ruby or Java runtime to the CLI. Transporter is macOS and Linux only, and both hide which API calls are made.
- **A third-party App Store Connect Go library.** The maintained ones are GPL.
- **Let Play cancel a review to push a rollout change.** It is faster, but it can silently pull a submission someone else made in Play Console.

## Consequences

- In CLI-only mode, an approval protects only against honest mistakes by people using the CLI. Customers who need it enforced have to store the key and keep it out of members' hands.
- The App Store client follows Apple's documented request shapes, but only fakes have tested it so far. Some field shapes (marked in the security note) need the slice 6 smoke test against a real account.
- A status sync on Play opens and deletes an edit. A sync that runs while someone else's tool has an edit open can end their edit. Slice 2 documents this risk and keeps syncs infrequent.
- Two more SDK-sized dependencies (`google.golang.org/api` with `cloud.google.com/go/auth`, gax-go, gRPC and OpenTelemetry) land in the module. Only `internal/storeapi/play` imports them.

## Verification

`go test -race ./internal/storeapi/...` runs both clients against the fakes: a resumable AAB upload in chunks, a retried edit conflict, a refusal while a review is in progress (and proof that no review was cancelled), the rollout path draft → inProgress 0.1 → 0.5 → halted → inProgress → completed, priority rules, an unknown package, an IPA upload in parts with the checksum commit, a failed and an invalid build, JWT claims verified with the public key, 429 retries and credential parsing. Security analysis: `docs/security/p10-1-store-adapters.md`.
