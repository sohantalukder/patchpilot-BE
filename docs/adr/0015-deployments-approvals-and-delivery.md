# ADR-0015: Deployments, approvals and the delivery check (P5)

Status: Proposed 2026-12-25, for the P5 gate review. Implements the deployment parts of ADR-0005 and the formats in `docs/spec/update-protocol-v1.md`.
Date: 2026-12-25

## Context

P4 gave each app a trust root and signed content. P5 decides which signed content runs where: on which runtime and channel, for what share of installations, and in which order. The founder decided on 2026-12-25: deployment metadata is signed by the customer's own deployment key through the CLI (no key held by PatchPilot), and on protected channels one approval covers a rollout envelope. Nothing here makes a device usable; that is P6.

## Decision

1. **Target and generation.** A target is (app, platform, runtime, channel). Each target has one counter. Every signed deployment document carries the next generation, and the server publishes a document only when its generation is exactly the target's current generation plus one, in the same transaction that advances the counter (row lock). Generations are 64-bit and never reused. Rollback and withdraw are new, higher generations, never an edit.
2. **Deployments and states.** A deployment puts one signed update on one target, up to an approved maximum rollout (basis points, 1 to 10,000). States: `awaiting_approval` → `approved` (or `rejected`) → `active` ↔ `paused` → `superseded` or `withdrawn`. On unprotected channels a deployment starts `approved`. MVP: one active deployment per target; publishing the first step of a new deployment supersedes the previous one.
3. **Approvals bind a digest.** Creating a deployment fixes an approval request: org, app, platform, runtime, channel, update ID, content digest, maximum basis points, rollout seed, policy version, requester. Its SHA-256 over canonical JSON is the approval digest, stored and included in every signed step. On protected channels an approver (owner, admin or approver role) must be a different person from the requester (for a CLI request, the token's creator), must have signed in within the last 10 minutes (step-up, as for staff in P2.4), and approves exactly that digest. An approval stays usable for 7 days. Only signed-in members approve; API tokens can't.
4. **Steps.** A step is the next signed document for an active or approved deployment: `activate` at some basis points (up to the approved maximum), or `withdraw`. The server prepares the step's exact payload (generation, validity window of 90 days, approval digest, content digest, seed) and keeps one prepared step per target; the customer signs it with a deployment key (`patchpilot deploy sign`). The server publishes it when the signature verifies against the latest root's deployment role, the root names the channel, the payload is byte-for-byte the prepared one, and the generation is still next. Published steps never change. Re-signing the same rollout before expiry is just another step; it needs no approval.
5. **Pause and resume** change no signed document. A paused deployment is not offered to installations that don't have it yet (the check answers `no_update`); nothing is undone on devices. Resume re-checks that the latest step hasn't expired and the root is valid.
6. **Rollback** is a new deployment of an older signed update on the same target. It goes through approval like any deployment. Its data schema must still read data written by the current content: `new.dataSchema.to >= current.dataSchema.to`.
7. **Delivery check** (`POST /v1/check` on delivery-api, public). The device sends org, app, platform, runtime, channel, installation ID, its highest accepted generation and its root version. In order: target known, protocol supported, a published step exists and is unexpired, the root is unexpired, deployment not paused, the installation's bucket is under the step's basis points (bucket function in the spec), and the step's generation is above the device's. The answer is `update_available` (deployment and content envelopes, newer roots, and a 15-minute download URL per artifact), `withdrawn` (the signed withdraw), `no_update`, or `temporarily_unavailable` (503). Only the signed documents carry authority; the device verifies them (P6). Responses are `Cache-Control: no-store`; nothing is cached across tenants. `store_update_available` waits for store minimum versions (later).
8. **Delivery access.** delivery-api connects as `pp_delivery_api`, which can only read published steps, deployment state, signed updates, roots and runtimes, always inside the tenant context of the request's organization ID. Its storage credential can only presign reads of verified objects. Rate limits per installation and per client address use Valkey, and fall back to a smaller in-process limit when Valkey is down (ADR-0006), because refusing every device during a cache outage is worse than serving a little more.
9. **Staff can't publish.** The staff API has no deployment routes and can't link the tenancy code (import test), and the signing keys are the customer's.

## Consequences

- Every rollout step needs a CLI run with the deployment key. A delegated service key (ADR-0005 option) stays possible later as a separate decision.
- Emergency rollback on a protected channel needs an approval; withdraw does not (it only stops content and returns devices to the embedded bundle).
- Anyone who knows an app's org and app IDs can call the check and download its signed content, as with other OTA services. Content is integrity-protected, not secret; the docs say so.

## Amendment 2026-12-25: owners choose approval per channel; updates are numbered

Founder decision after a solo developer could not ship to production. Migration 00013:
- Two-person approval is now a per-channel setting. `production` starts with it on; an owner (only owners, a sign-in within 10 minutes, audited as `channel.approval`) may turn it off or on for any channel with `Apps/SetChannelApproval`. With it off, a deployment starts `approved` like on staging. Deployments already waiting keep waiting. The rule from ADR-0012 that `production` must be protected is dropped; rolling the migration back turns protection on again for every production channel.
- What doesn't change: every rollout step is still signed with the customer's deployment key and verified against the app's root, so turning approval off removes the second person, not the signature.
- Updates carry a number per app and platform (`Update #12`), assigned under a per-app lock and backfilled in creation order; deployments expose their update's number. The console shows numbers, not IDs.
