# ADR-0028: Data schemas, revisions and data deployments

Status: Proposed 2026-12-26, for the P10 gate review. P10 slice 2 builds the storage, customer APIs, delivery check and CLI for the data protocol of ADR-0027. Migration `00023_data.sql`.
Date: 2026-12-26

## Context

ADR-0027 fixed the formats: a data manifest signed with content keys and a data deployment step signed with deployment keys. The server now has to store schemas and revisions, build the exact bytes the customer signs, run data deployments through the same approvals, holds and webhooks as code deployments, and answer devices. The founder decided that the customer's CLI signs data (PatchPilot never holds a key) and that data is not billed in P10.

## Decision

1. **Schemas are immutable.** `data_schemas` holds one row per (app, name, major) with its key definitions: type (`bool`, `int`, `double`, `string`, `json`), default, optional `min`/`max` (int, double), `enum` (int, string), `maxLength` (string, in UTF-8 bytes, at most 4,096) and a description. Customer roles have no UPDATE or DELETE on the table. Changing a schema means creating a new major, which is also what devices use to decide whether they understand the data. Adding an optional key without a new major is left for later (see Consequences).
2. **Feature flags live in the revision.** They are rows of the signed manifest, never a live table, so what a device runs is always a signed snapshot.
3. **Revisions copy the update signing flow (ADR-0014).** `data_revisions` stores a draft with the server-assigned UUID, a number per app (people see "Revision #3"), the exact manifest bytes built by `signing.BuildDataManifest`, and later the envelope, root version and signer key IDs. A draft is built from plain JSON values: the server checks each against its key definition (type, range, enum, length), fills missing keys with their defaults, refuses unknown keys, then runs the slice-1 parser over the built bytes, which also checks flags and resource paths. Signing verifies a threshold of the latest root's content keys (`signing.VerifyData`) over exactly the stored bytes. A signed revision never changes (trigger). REST and RPC address revisions by number.
4. **Resources reuse the artifact pipeline (ADR-0013).** A resource is an `artifacts` row with kind `data_resource` and a declared `content_type` from the slice-1 allowlist, at most 10 MiB. The CLI refuses executable extensions before uploading; the draft refuses them again through the manifest rules. The worker's verify job checks length and SHA-256 as for any artifact, then checks that the bytes are what the declared type says (PNG, JPEG and WebP signatures; UTF-8 JSON that parses; UTF-8 text; SVG text whose root element is `svg`, with no `script` or `foreignObject` element), before the artifact can be verified. Delivery presigns the verified, content-addressed object.
5. **Data deployments are deployments.** `deployment_targets` gains `track` (`code` | `data`) and a nullable `schema_id`; `runtime_id` becomes nullable. A code target is unique on (app, platform, runtime, channel), a data target on (app, platform, schema, channel), and a check ties each track to its key. `deployments` gain `schema_id` and `revision_id`, with a check that exactly one of `update_id` and `revision_id` is set (and the matching target key). `deployment_steps` carry the target key (`runtime_id` or `schema_id`) as they already did; the content is on the deployment. Every target query matches the key with `IS NOT DISTINCT FROM`, so a data step never advances, locks or reads a code target and the other way round. The generation guard trigger covers both tracks.
6. **Same endpoints, one more field.** `POST /v1/apps/{appId}/deployments` takes either `updateId` or `revisionNumber`; the steps, signature, pause and resume endpoints and the console's Deployments RPCs work for both tracks. A data step is a `datadeploy.v1` document built by `signing.BuildDataDeployment` and verified on publish by `signing.VerifyDataDeployment` against the latest root's deployment keys and channel scope. Approvals on protected channels, the two-person rule, pause and resume, withdraw, staff holds (ADR-0021), the audit log and webhooks (ADR-0026) are the code paths they were. One active deployment per target applies per track. Guardrails stay code-only: data sends no device events.
7. **Delivery.** `POST /v1/data/check` on delivery-api follows `/v1/check` (ADR-0015 §7): channel, latest published step of the data target, step expiry, root expiry, generation, withdrawal, paused, bucket, then the signed revision with 15-minute resource URLs. It has the same rate limits (sharing `/v1/check`'s per-address and per-installation buckets), `Cache-Control: no-store` and 503 `temporarily_unavailable` on any error. pp_delivery_api reads a few columns of `data_schemas` and `data_revisions` and nothing else new.
8. **Permissions.** `data.read` for every role, `data.write` for owners, admins and developers. Token scopes `data:read` and `data:write`. Deployments keep `deployments.manage`, `deployments.approve` and `deployments:write`. Writes audit `data.schema.create`, `data.revision.create`, `data.revision.sign` (refusals as `failure`) and `data.resource.intent`/`data.resource.complete`.
9. **Not metered.** The ADR-0019 ledger counts `update_healthy` events of code updates. Data deployments create no ledger rows and skip the activation quota check. Billing for data stays an open founder decision.

## Options not taken

- **Separate `data_targets`, `data_deployments` and `data_steps` tables.** Approvals, holds and webhooks would need a second copy each. Nullable columns with checks keep one state machine.
- **Editable schemas until first signed use.** More endpoints and a trigger, for a case a new major already covers.
- **Typed proto messages for values and flags.** `google.protobuf.Struct` loses int64 precision; the console and CLI send JSON text that the server parses strictly.

## Consequences

- Adding a key means a new major, so devices built for the old major stop getting new data until their store build moves. A minor-version scheme (additive keys only) is the obvious follow-up if this gets in the way.
- Identical bytes are one artifact per app: content already uploaded as an update asset can't also be a data resource (the intent answers 409).
- The staff support view lists data deployments by revision number, so staff can hold them.
- Removing a resource and exporting schemas and revisions in the organization export are not built yet.
