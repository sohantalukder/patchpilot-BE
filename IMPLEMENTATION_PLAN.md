# PatchPilot — Universal mobile OTA & release management SaaS
## Claude Code implementation specification
Revision 1.0 | 23 December 2026 | Working product name

Read with CLAUDE.md. This is a plan, not an existing implementation, security certification or store approval. Pricing and performance values are hypotheses. No software can be guaranteed unhackable.

## 1. Product objective and scope

Create a developer-first multi-tenant SaaS with organizations, applications, runtimes, releases, patches, rollouts, approval workflows, metrics, remote configuration, feature flags, subscriptions, and a separate staff administration system. Customers must integrate the SDK into a distributed app build first. Do not retrofit arbitrary installed apps, recreate another product's proprietary interface, or use unlicensed source/assets.

| Platform | Initial capability | Later capability | Unsupported on public stores |
|---|---|---|---|
| Bare React Native Android/iOS | Signed JS/Hermes bundle and assets | Asset deltas; multiple tested runtime versions | New native code/modules, permissions, native ABI changes |
| Flutter | Signed resources/content/config/flags, telemetry | Dart code OTA only after engine/compiler research and security/policy approval | Native plugins, incompatible engine changes |
| KMP | Shared config/flags/resources, telemetry | Declarative UI with approved renderer; store orchestration | Arbitrary compiled Kotlin/native logic replacement |
| Native Android | App-consumed assets/config/flags and release status | Official Play In-App Updates | External APK/DEX/JAR/.so self-updates |
| Native iOS | App-consumed assets/config/flags and release status | App Store Connect operations | Downloaded Mach-O/framework/native executable replacement |
| Expo | OUT OF SCOPE | Reassess after launch | No Expo dependency or protocol |

Store policy gate: Apple App Review Guidelines 2.5.2 and Developer Program License Agreement conditionally restrict downloaded code. Google Play restricts external self-updates and executable downloads, with conditional interpreter/VM exceptions. Interpretation is not automatic policy compliance. Require allowlisted artifact types, version compatibility, explicit customer policy attestation and independent technical/policy review before novel runtime production use. Never market review bypass, private APIs or unrestricted executable updates.

MVP: bare RN Android/iOS on ONE pinned, physically tested RN/Hermes/architecture line; choose exact versions in P0/P1. Signed full compatible bundle and changed assets, next-launch activation, tenant management, runtimes/releases, staging and production, approvals, rollouts, local fallback and server rollback, diagnostics and billing. Include limited signed data/config. Deliver independent staff portal. Flutter engine R&D is not a dependency of the RN MVP. Add KMP/native/Flutter data SDKs after core delivery works.

Out of MVP: Kubernetes, custom IdP, bespoke crypto, arbitrary hosted builds, AI deployment, experiments, broad Flutter engine compatibility, unrestricted server-driven logic.

## 2. Architecture, stack and topology

### 2.1 Technology decisions
| Component | Decision |
|---|---|
| Main backend | Go; net/http + chi; supported current Go version, latest security patch |
| Contracts | REST/OpenAPI 3.x, oapi-codegen if compatible, generated TS clients |
| SQL | PostgreSQL, pgx, sqlc, Goose migrations; parameterized queries |
| Jobs | River/Postgres + transactional outbox; at-least-once, idempotent processing |
| Cache | Redis; rate limits and bounded TTL cache, never source of billing/security truth |
| Artifacts/CDN | Cloudflare R2 private storage + controlled edge delivery |
| Crypto | Standard Go crypto, KMS or reviewed crypto libraries, customer-controlled signing |
| Identity | Managed OIDC provider with separate staff/customer realms or issuers; local development IdP |
| Customer UI | Separate Next.js, strict TypeScript, Tailwind, shadcn/ui, TanStack Query, Recharts |
| Staff UI | Independent Next.js app, same UI principles, different auth and API |
| CLI | Go + Cobra; scoped device/PKCE login if supported, OS credential store |
| SDKs | Bare RN TS/Kotlin/Swift, Flutter Dart/plugin, KMP Kotlin, native Kotlin/Swift |
| Observability | OpenTelemetry, Prometheus/Grafana; error monitoring with PII scrubbing |
| Analytics | Postgres aggregates initially, ClickHouse after measured need |
| Infra | Docker, Terraform, managed private DB/Redis, KMS, CI via GitHub Actions OIDC |
| Payments | Provider interface; Paddle sandbox subject to onboarding/payout confirmation |

Pin versions, verify licenses and APIs. Go is chosen for concurrency, simple deployment and maintainability—not as a guarantee of speed or security. Use a modular Go monolith with shared reviewed domain packages, separate process binaries and least-privileged deployment identities. Avoid premature independent microservices and distributed transactions.

### 2.2 Physical surfaces and trust boundaries
| Surface | Example host | Identity | Privileges |
|---|---|---|---|
| Public website/docs | www.example.com / docs.example.com | public | public content |
| Customer dashboard | app.example.com | customer OIDC, app-scoped cookie | REST only, same-origin proxy |
| Customer API/CLI | api.example.com | customer session/scoped service token | tenant-bound management |
| Admin dashboard | admin.example.com | staff-only OIDC, hardware-backed/passkey MFA | separate access proxy |
| Admin API | private staff ingress | separate staff issuer/audience/session | narrow staff operations only |
| Delivery API | updates.example.com | public app ID + scoped install credential if needed | check/download metadata; no management |
| Event API | events.example.com | rate-limited app-scoped identity | telemetry only |
| Artifact edge | cdn.example.com | scoped short-lived capability or reviewed immutable public policy | byte delivery only |
| Worker | private | workload identity | scoped jobs, DB/storage permissions |
| Database/Redis/KMS | private endpoints | separate workload roles, TLS | never reachable by frontends |

Staff access via identity-aware proxy/VPN or equivalent. Separate sessions, cookies, audiences, realms, API deployment identities, role tables and logs. No shared admin password, first-user-admin behavior, broad persistent database role or hidden staff role in customer token. Staff cannot silently impersonate, access private keys, modify customer content or publish unauthorized patches. Support grant: customer consent, purpose, scope, expiry, approval and audit.

### 2.3 Repository

    patchpilot/
      CLAUDE.md
      IMPLEMENTATION_PLAN.md
      README.md
      go.mod, go.sum
      cmd/
        customer-api/main.go
        admin-api/main.go
        delivery-api/main.go
        worker/main.go
        cli/main.go
        migrate/main.go
      internal/
        platform/{config,db,httpx,authn,authz,crypto,storage,queue,observability}/
        domain/{identity,organization,application,runtime,release,artifact,
                update,deployment,approval,telemetry,config,flags,billing,audit,support}/
        transport/{customer,admin,delivery,webhook}/
        jobs/
      db/{migrations,queries}/
      api/{customer.v1.yaml,admin.v1.yaml,delivery.v1.yaml,events.v1.yaml}/
      apps/{customer-dashboard,admin-dashboard,marketing,docs}/
      packages/{customer-api-client,admin-api-client,design-tokens}/
      sdks/{react-native,flutter,kmp,android,ios}/
      adapters/{react-native,flutter-data,native}/
      examples/{rn-bare,flutter,kmp,android,ios}/
      tests/{integration,contract,security,load,protocol}/
      infra/{docker,terraform,monitoring}/
      docs/{adr,security,runbooks,PROGRESS.md}/
      .github/workflows/

Independent app package manifests, environment schema, builds, CI and images. Share design tokens only; do not import admin routes/client in customer bundle. Engine/compiler forks live separately. Transport parses/validates requests and calls domain service; service enforces invariants; repos implement scoped SQL; workers call validated domain logic. Do not write generic CRUD that bypasses business rules. Explicit deadlines and transaction interfaces.

### 2.4 REST conventions
- /v1 API versions, documented deprecation; UUID/ULID opaque ids are not authorization. UTC ISO 8601 times; safe response DTOs. Strict body schema, bounded sizes/depth, allowed MIME and fields.
- RFC 9457 error response with safe type, title, status, code, detail and requestId; 400,401,403,404,409,412,422,429,5xx. Never return SQL, stack, token or other-tenant existence.
- Cursor pagination stable sorted indexes; default 25/max 100, allowlisted filter/sort. ETag/If-Match or version field on state changes.
- Idempotency-Key for create/publish/rollback/billing; bind actor, tenant, route and body hash; same key/different body conflicts. Durable dedup and transaction+audit+outbox. Lock/optimistic concurrency for state transitions.
- Same-origin reverse proxy for browsers. Cookie-host isolation, no broad CORS, no secrets in NEXT_PUBLIC. Authenticated data never public CDN cache. Bounded private health/metrics; public liveness/readiness reveal no sensitive internals.

## 3. Database specification

Tenant-scoped IDs; all tenant-owned rows have org_id, composite FKs and explicit constraints. E.g. update (org_id, release_id) references release (org_id,id). Enable/force RLS where appropriate. Runtime non-owner NOSUPERUSER NOBYPASSRLS roles, distinct migration owner. Transaction-local tenant context derived from verified membership, never client header alone; pool cleanup and worker-tenant tests. Separate staff/global records. Money integer smallest-currency unit and currency; bytes/counters bigint; UTC timestamptz.

| Tables | Essential fields/invariants |
|---|---|
| identities,sessions | unique issuer/sub; hash random session, expiry/revoke; distinct staff sessions |
| organizations,memberships,invitations | user, role, status, single-use hashed invite expiry; final owner protected |
| staff_identities,staff_roles,support_grants | separate principals; purpose, approval, expiry |
| apps,app_platforms | tenant, framework, platform, package/bundle id |
| environments,channels | unique per app, protected production policy |
| runtimes | toolchain, platform, native fingerprint, capabilities, protocol; immutable registered definition |
| releases | app/platform/version/build/runtime, embedded digest, commit, status |
| signing_keys | public key/cert, algorithm, role, fingerprint, validity, revocation metadata |
| artifact_uploads | expected hash/size, byte/file quotas, staging object, uploader, expiry |
| artifacts,artifact_refs | verified digest, size, format, immutable object, retention references |
| updates,update_artifacts | release/runtime, immutable signed manifest bytes, artifact links, state |
| deployments,deployment_history | channel, content, generation, rules, rollout bps, approval digest, state, version/reason |
| approvals | exact artifact/target/rules/policy/request digest, distinct approver, expiry |
| installations | app-scoped random id, platform/runtime/channel, optional credential hash, consent, last_seen |
| update_events | unique event UUID, install/update/deployment, validated event, server/client times, retention |
| daily_metrics | tenant/app/update/runtime/date counts/latency buckets; exact vs approximate documented |
| remote_configs,config_versions | typed schema, signed immutable data revisions, environment |
| feature_flags,flag_versions | typed defaults, rules, signed immutable revisions |
| plans,plan_entitlements | immutable version, prices, limits, features, retention |
| subscriptions,invoices,payment_events | provider ids, verified state and period, unique webhook id |
| usage_ledger | unique verified-as-reasonable activation key, tenant, period, quantity, corrections |
| api_tokens,service_accounts | scopes, hash, prefix, expiry, last_used, revoked |
| audit_events | append-only actor, action, target, outcome, reason, time, request id; redacted metadata |
| outbox,jobs,webhook_deliveries | message id, state, attempts, lease, dedup |
| integrations | encrypted credentials ref, scoped configuration |
| security_incidents | staff scope, severity, timeline, evidence references |

Indexes: org + timestamp, runtime/platform, app/channel/generation/status, tenant/digest, event dedup, subscription provider ids, usage org/period. Partition events after measured need; retention and hold checks before deletion. No DB-level owner access from apps.

States:
- Release: draft → validated → registered → retired. Registered runtime immutable.
- Artifact: pending → uploaded → verifying → verified/rejected/expired. Verified immutable.
- Update: draft → validated → signed → eligible; rejected/withdrawn. Modify content by new update.
- Deployment: draft → awaiting approval → approved → rolling_out/active → paused/resumed/superseded/withdrawn. Rollback is NEW higher-generation authorized deployment of previous compatible content.
- Subscription: trial/active/past_due/grace/suspended/canceled from verified provider state. Existing valid client update stays functional.

## 4. REST API inventory

Relative paths under /v1; each surfaces its own OpenAPI document/security schemes. Generate schemas and clients; no cross-surface route registration.

### 4.1 Customer REST API
| Method | Endpoint | Purpose |
|---|---|---|
| GET | /me | profile/memberships |
| GET/POST | /organizations | list/create |
| GET/PATCH | /organizations/{orgId} | tenant settings |
| GET/POST | /organizations/{orgId}/members, /invitations | members/invite |
| PATCH/DELETE | /organizations/{orgId}/members/{id} | roles/removal, final-owner rule |
| GET/POST | /organizations/{orgId}/apps | list/create apps |
| GET/PATCH | /apps/{appId} | authorized app details |
| GET/POST | /apps/{appId}/channels | environments/channels |
| GET/POST | /apps/{appId}/runtimes | register fingerprint |
| GET/POST | /apps/{appId}/releases | register release |
| GET | /releases/{id} | details |
| POST | /apps/{appId}/artifacts/uploads | scoped temporary upload intent |
| POST | /artifacts/uploads/{id}/complete | verify asynchronously |
| GET | /artifacts/{id} | metadata only/authorized access |
| GET/POST | /apps/{appId}/updates | list/create draft |
| GET | /updates/{id} | metadata |
| POST | /updates/{id}/validate | compatibility and policy |
| POST | /updates/{id}/signatures | verify local customer signature |
| GET/POST | /apps/{appId}/deployments | list/create deployment |
| POST | /deployments/{id}/approval-requests | specific immutable approval request |
| POST | /approval-requests/{id}/decisions | separate approver + MFA |
| POST | /deployments/{id}/publish | scoped publish, approved only |
| POST | /deployments/{id}/rollout | change percentage, version/policy gate |
| POST | /deployments/{id}/pause | stop new eligibility |
| POST | /deployments/{id}/resume | revalidate policy |
| POST | /deployments/{id}/withdraw | signed revocation; online clients |
| POST | /deployments/{id}/rollback | new higher-generation safe target |
| GET | /apps/{appId}/analytics/{summary,adoption,health,errors,performance} | aggregates |
| GET | /apps/{appId}/installations | privacy-safe diagnostics |
| GET/POST | /apps/{appId}/configs, /flags | definitions |
| POST | /configs/{id}/versions, /flags/{id}/versions | new validated revision |
| POST | /config-versions/{id}/publish, /flag-versions/{id}/publish | signed policy-approved data |
| GET/POST/DELETE | /organizations/{orgId}/service-accounts, /tokens | scoped creation/revoke |
| GET/POST | /apps/{appId}/signing-keys | public keys only; step-up |
| POST | /signing-keys/{id}/revoke | approved emergency policy |
| GET | /organizations/{orgId}/audit-events | safe bounded audit |
| GET | /organizations/{orgId}/billing/{plan,usage,subscription,invoices} | billing role |
| POST | /organizations/{orgId}/billing/checkout | provider checkout |
| POST | /organizations/{orgId}/billing/portal | provider management |
| GET/POST/DELETE | /organizations/{orgId}/integrations | scoped settings |

Login/callback/logout/session are surface-specific OIDC flows using validated library, not bespoke credentials.

### 4.2 Private staff admin REST API
| Method | Endpoint | Purpose |
|---|---|---|
| GET | /staff/me | staff identity/permissions |
| GET | /overview | aggregate metrics |
| GET | /organizations | minimal customer directory |
| GET | /organizations/{id} | safe summary/status/plan |
| GET | /organizations/{id}/usage | aggregate usage |
| POST | /organizations/{id}/suspend, /restore | permitted role, reason, approval, audit |
| GET | /subscriptions, /billing/reconciliation | finance-only |
| GET/POST | /plans, /plans/{id}/versions | immutable version, no retroactive changes |
| GET | /support/tickets | redacted, support role |
| POST | /support/grants | customer consent + expiry + specific scope |
| POST | /support/grants/{id}/revoke | immediate revoke |
| GET | /operations/{jobs,delivery,storage} | operations role, safe diagnostics |
| POST | /operations/jobs/{id}/retry | approved idempotent job; no arbitrary execution |
| GET/POST | /security/incidents | limited incident access |
| POST | /security/incidents/{id}/containment | dual control; stop future delivery, no content signing |
| GET | /audit-events | security role, bounded exports |
| GET/POST | /staff/members, /staff/role-requests | separate staff administration, dual control |

No staff raw SQL/shell, private signing key, customer content modification, token minting as customer, unaudited impersonation or global forced update. Emergency containment cannot erase known-good offline releases. Admin API is not reachable with customer identity.

### 4.3 Delivery and event REST API
| Method | Endpoint | Purpose |
|---|---|---|
| POST | /installations/register | optional bounded app-scoped anonymous enrollment |
| POST | /updates/check | compatibility + eligibility; signed target or no update |
| GET | /updates/{id}/metadata | signed immutable metadata |
| POST | /artifacts/{id}/download-ticket | scoped expiring capability if private delivery |
| GET | /configs/current, /flags/current | signed version/ETag |
| POST | /events/batch | bounded, deduplicated, schema-valid telemetry |

Binary embeds public app ID and trusted public keys, never privileged secret. Anonymous install info untrusted; optional attestation reduces abuse, not replacement for signing/authorization. Cache key covers tenant/app/platform/runtime/channel/generation/cohort rules; do not shared-cache user-specific eligibility. Webhook separate ingress verifies raw-body signature and replay window before parse, unique provider event id. Provider calls reconcile asynchronously.

## 5. Security threat model and encryption

Assets: customer/staff identity, update content and deployment metadata, trusted roots, tokens, source/artifacts, usage/billing, customer integration secrets, telemetry and service availability.
Threats: malicious tenant/developer, stolen customer/staff/CI credential, malicious upload, compromised CDN/DB/worker/dependency/key, downgrade/replay/freeze, cross-tenant BOLA, abuse, SSRF, XSS/CSRF, billing fraud and resource exhaustion. Declare rooted/jailbroken device and delivered-content confidentiality limitations. Map threat → boundary → control → regression evidence → residual risk in docs/security/threat-model.md. OWASP ASVS 5.0 L2 baseline with additional privileged/supply-chain controls; track applicable requirements. Independent security review, pentest and remediation before public production. No compliance claim by checklist.

### 5.1 Authentication and authorization
- Mature external OIDC IdP, code + PKCE, state/nonce, exact redirects, issuer+audience+expiry+signature+alg validation, official libraries. Separate staff and customer realms/clients. Identify by issuer/sub, not mutable email. Verify membership and role at service boundary; revoke when role changes.
- Browser opaque session random token in host-only Secure HttpOnly SameSite cookie; hash stored session, rotate on login/privilege change, revoke/logout, idle/absolute expiry. CSRF token and Origin check for mutation, no side effects on GET. No bearer tokens in localStorage/URL. Staff session shorter, step-up MFA (phishing-resistant) for privileged commands.
- CLI OS keychain; narrow scoped expiring CI tokens or workload OIDC, one-time reveal, hashed random secret stored. Scope app/environment/action; never a production global org secret.
- Managed IdP handles password. If local passwords later approved, slow salted Argon2id per OWASP; do not encrypt passwords reversibly, and secure recovery tokens and brute-force protection.
- Deny-by-default actor/action/tenant/resource/environment policy; service+repo checks; RLS defense-in-depth; check nested objects, list/export and races. No frontend hide-button authorization.
- Customer roles owner/admin/developer/QA/release manager/approver/viewer/billing. Production approval by distinct authorized actor and exact hash; material changes invalidate unless within explicitly signed bounds. Staff roles support/billing/operations/security/staff admin; break-glass rare offline controlled dual approval, short expiry, audited.
- Rate limit IP, actor, tenant/app and endpoint cost. Limit global resource budget. Authorization failure or policy source unavailable fails closed for writes. Delivery may use previously validated bounded cached state per signed validity.

### 5.2 Encryption, hashing, key handling
| Data | Control |
|---|---|
| Browser/API/CDN/service/DB traffic | TLS min 1.2 prefer 1.3; verify cert, HTTPS/HSTS when safe, TLS to origin/DB |
| Database, object store, cache persistence, disk/backups | encryption at rest, separate env key/account, encrypted copies |
| Necessary third-party OAuth credentials/integration tokens | KMS envelope encryption, data key + AES-256-GCM or approved AEAD; unique nonce, authenticated tenant/record/purpose/schema context; ciphertext + wrapped key/version |
| Password (only if later approved) | salted Argon2id, never decryptable |
| Random bearer/API/session tokens | high entropy, hash/keyed digest, expiry, revoke, constant-time comparisons where applicable |
| Artifacts | SHA-256 + authenticated signed manifest; encryption in transit/at rest; not secret after installed |
| Customer artifact signing key | stays with customer CI/KMS/keychain; server public key only |
| Deployment metadata signer | separately scoped managed key, audited policy gate; no ability to replace customer trust root |
| Secrets | managed secret store + workload identity; no secrets in source, image, logs or mobile |

No custom algorithms/nonce construction. Document AEAD and canonical signature serialization, use reviewed libraries and KMS SDK. Authenticity != confidentiality. Separate encryption, metadata-signing, trust-root keys; separate staging/prod. Rotation/versioning, revocation/recovery and key access logs. Rewrap/reencrypt encrypted records as needed and test readability. Minimize sensitive fields; reviewed keyed lookup index only when necessary. Do not store credentials in config/flags. Encryption does not compensate for stolen authorized access.

### 5.3 OTA supply chain — two independent authorization layers

Use mature update-security design modeled on TUF (prefer vetted implementation; review suitability). Do not invent cryptography.

1. Store binary embeds app-specific public trust root, platform, release/runtime fingerprint, protocol version, embedded known-good bundle.
2. Immutable content manifest binds app, release, runtime, platform, artifact digests/lengths/format, schema compatibility and key role/id. Define exact deterministic canonical bytes and reject duplicate/ambiguous keys. Customer signs locally or KMS; never submit private key to SaaS.
3. Server independently validates signature/key role/chain/validity, hash/length, artifact type and compatibility during staged publish. Signed content is not proof it is safe.
4. Production deployment authorization separately binds content digest, target app/runtime/channel, signed monotonically increasing generation, rules/seed, time window, policy/revocation version, approval request digest. Customer-controlled CI approval/signing or explicitly bounded per-app deployment delegation. Service signer only signs authorized scoped metadata. No global signer replacing trust root. Promotion of same bytes still needs target approval.
5. Mobile independently verifies root/role/signature/freshness/target, generation and artifact hash/size BEFORE activation. CDN or TLS trust alone insufficient.
6. Persist highest accepted generation durably per app/runtime/channel; no downgrade/replay. Authorized rollback uses NEW higher-generation metadata referencing older compatible bytes. Track quarantined/withdrawn update. Offline last-known-good works; revocation not instantaneous offline. Require fresh trusted metadata to activate newly downloaded content; design bounded clock/freshness handling and tests.
7. Rotate delegated keys only under trusted root authorization. Compromised embedded trust anchor may require new store release. Root/key recovery/rotation/expiry/incident drill. Preserve previous safe artifacts under retention.
8. Allowlist format per framework/capability. Reject executable APK/IPA/DEX/native libs, arbitrary scripts disguised as assets, path traversal, symlinks, duplicate entries, oversized or compressed-expansion archives. Validate files and total length; isolated scanning; never execute uploaded code on SaaS.

### 5.4 Platform and application controls
- sqlc parameters, strict DTOs, safe pagination, body/field/time limits, cancellation, no shell interpolation. Allowlisted outbound HTTP, block private/link-local/metadata destinations, redirects/rebinding, timeouts/egress restrictions. Webhook abuse tests.
- CSP, React escaping, approved sanitized rich content, frame-ancestors, nosniff, referrer policy; CSRF, XSS, session fixation, clickjacking review; no untrusted HTML or frontend secrets.
- Upload scoped temporary object+expiry; budget check before intent; enforce size post-upload, stream hash with byte limit, archive validation; finalize verified immutable object only after integrity. Separate staging/verified bucket roles; deny listing/public writes; tenant-scoped dedup first (cross-tenant dedup leakage).
- Endpoint+global rate limits, quotas, bounded queue/goroutines/batches, cap retries, fair tenant budgets, circuit breakers. Redis outage cannot grant privilege.
- Private DB/Redis/KMS, no public inbound, TLS and scoped workloads, non-root containers, no docker.sock/host mounts, minimal caps, readonly FS where appropriate, egress limits. Staging/test isolated from production.
- Audit append-only events independent retention storage; no secrets/request payload. Track staff login/role/keys/support, publish/approval/rollback, billing, suspend/retry, denial. Hash chaining aids tamper evidence but not proof of honest compromised writer.
- Backup encrypted PITR and independent copy; restore drill. Proposed RPO 15m, RTO 4h subject to proof. Document purge/retention/legal hold.
- CI secret scan, govulncheck, dependency scanning, race/fuzz, SBOM, container scan, signed provenance, pinned action references, branch review. Critical/high security risks require fix or documented approved exception before release.
- Telemetry: random app-scoped id, minimized consent-aware data, no IMEI/device fingerprint across customers, app password/mPIN/OTP, account numbers or full user payload. Scrub stack/logs client and server. Retention/delete procedures; do not claim GDPR/SOC2/ISO compliance automatically.

## 6. OTA protocol, delivery and rollout behavior

### 6.1 Release registration and compatibility fingerprint

Capture an immutable build-time runtime fingerprint derived from framework, framework/engine/Hermes version, native module lockfiles, Gradle/CocoaPods/SPM config, relevant build flavors/flags, native architecture/ABI, SDK bridge version, and approved embedded bundle/assets hash. Define reproducible canonical input format. Version and build number alone are insufficient. A release is platform-specific. Build with pinned toolchain in customer CI, register release and embed app ID/runtime ID/trust roots/channel and initial bundle. A mismatch or unknown runtime must yield no patch, not "closest version".

The CLI must fail closed when native source, dependency, entitlement, native resources or runtime contract changes incompatibly. Compiler/lockfile fingerprints are useful safeguards, not a substitute for policy review and device integration tests. Record exact build toolchain, source commit and flags, but do not upload source or secrets unnecessarily.

### 6.2 Request and response contract (illustrative)

POST /v1/updates/check

    {
      "appId": "app_example",
      "platform": "android",
      "framework": "react-native",
      "runtimeId": "runtime_example",
      "releaseId": "release_example",
      "channel": "production",
      "currentUpdateId": "embedded",
      "highestGeneration": 16,
      "installationId": "random-app-scoped-id",
      "sdkProtocolVersion": 1,
      "capabilities": ["rn_bundle", "asset_manifest"],
      "configVersion": 3
    }

Success (illustrative structure, signatures omitted placeholders, not deployable):

    {
      "status": "update_available",
      "content": {
        "manifestVersion": 1,
        "appId": "app_example",
        "releaseId": "release_example",
        "runtimeId": "runtime_example",
        "platform": "android",
        "format": "rn-hermes-bundle-v1",
        "updateId": "update_008",
        "dataSchema": {"from": 3, "to": 3},
        "artifacts": [
          {"path":"main.bundle","digest":"<sha256>","sizeBytes":430080}
        ],
        "keyId": "customer_content_key"
      },
      "contentSignature": "<signature over canonical bytes>",
      "deployment": {
        "channel":"production",
        "generation":17,
        "contentDigest":"<manifest digest>",
        "rolloutBasisPoints":500,
        "rolloutSeed":"immutable-rollout-seed",
        "notBefore":"2026-12-23T00:00:00Z",
        "expiresAt":"2026-12-24T00:00:00Z",
        "policyVersion":1,
        "approvalDigest":"<approved request digest>",
        "keyId":"delegated_deployment_key"
      },
      "deploymentSignature":"<authorized signature>",
      "download": {"ticket":"<short-lived artifact capability>"}
    }

Production schema must include exact signed target context in both content and deployment. Define allowed formats, max lengths/counts, crypto algorithm roles, freshness, revocation/key metadata, signature encoding, canonical bytes, response examples, version negotiation. Download capability is not trust proof and must expire; signed content cannot depend on mutable URL. Distinct statuses: no_update, update_available, withdrawn, store_update_available, temporarily_unavailable. Unauthorized client cannot use unverified status text as trusted rollback/directive; security-relevant directives signed and target-bound. Treat server/config error as no new activation; keep working version. Do not embed account email/secret.

### 6.3 Rollout rules and promotion

Eligibility order: app/tenant valid → platform/framework/runtime/release → channel and supported protocol → signed active deployment and policy → time/target/rules → deterministic rollout bucket → quota/admission if applicable. No tracking flag circumventing privacy. Use stable random app-scoped installation ID; bucket = deterministic SHA-256 of length-delimited app, channel, rollout seed, install ID; map to 0..9999 with documented unbiased method or negligible acceptable bias justified. Compare with rollout basis points 0–10000. Same seed keeps cohorts when expanding; new generation changes metadata, not seed for same rollout. Explicitly define behavior for multiple deployments; MVP one eligible active deployment per app/platform/runtime/channel. Channel selection explicit SDK config and signed authorization; QA access via separate enrollment, no client bypass.

Start production at 1–5%, then 10%, 25%, 50%, 100% gated by health and human approval policy. Pause prevents new targets, does not undo a running patch; withdraw creates higher-generation signed revocation; rollback specifically authorizes older content with higher generation and compatible schema. Offline clients cannot be forcibly updated/rolled back; report eventual coverage. Staging promotion references same content hash instead of rebuild. Approval rules bind exact target and authorized rollout envelope. Store minimum-version notices distinct from OTA activation. Never disrupt active transactions; avoid forced network loading.

### 6.4 SDK lifecycle and failure recovery

SDK state: embedded → checking → available → downloading → staged → pending activation → running unconfirmed → healthy or failed/quarantined → compatible fallback. State persisted atomically; cross-process lock single download/update. Download resumable only if verified chunk/ETag/metadata; temp file bounded disk, verify signature then complete hash/length and supported format, atomic rename; never launch partial. Keep at least embedded + current last-known-good + staged candidate subject to storage quotas. Never delete sole good bundle. SDK checks asynchronously with timeout, retry jitter/backoff; offline launch must work. Apply on safe next launch, not mid-login/payment/form. Pre-activation verify metadata freshness and compatible runtime/data. Confirm healthy only after app readiness signal plus defined stability window; native boot watchdog tracks interrupted startup conservatively (swipe-away is not reliable evidence of crash). Record attempt counter before load, mark healthy after criteria; repeated genuine failures quarantine exact update and fall back, avoiding boot loop. If schema migration is irreversible, do not auto-revert blindly: safe-mode/forward fix when necessary. Never claim perfect detection.
- On startup no network: use verified embedded/cached good version per offline policy.
- On interrupted download: cleanup/retry without changing active pointer.
- On corrupt/signature failure: fail closed, quarantine, report safe error.
- On insufficient storage: retain good version; report; don't erase user's app data.
- On revoke: authorized rollback or safe embedded/forward path compatible with schema; no unsigned imperative directives.
- On concurrent startup, background/suspended app and app upgrade: serialized update pointer; store binary runtime changes invalidate incompatible cached candidate.
- Metrics: check, offered, download_started, download_completed, verification_failed, activation_started, activation_healthy, activation_failed, fallback, local_quarantine, startup_duration, event timestamp; unique event ID, capped batches, random jitter, retry offline queue size/retention, consent and scrubbing.

### 6.5 React Native (no Expo) implementation

Research actual supported RN version, Android Kotlin host and iOS Swift/Obj-C++ host integration documented for that version/new architecture. Keep embedded bundle default and choose verified bundle path before React instance creation; use supported version-specific React Native host/bundle source interfaces; do not assert a hook exists across every RN version. Define adapter interface and integration sample for bare RN. Validate native RN bridge/Hermes compiler match exactly (debug vs release, engine/version, platform, ABI, native graph). Build via official RN/Metro production tooling and matched Hermes compiler; capture bundle and assets manifest, resolve images/resources through supported resolver; validate release build offline. New architecture/bridgeless support only if tested. Native side owns immutable embedded fallback, pointer persistence, verification, startup recovery before JS; JS module exposes check/download/status/reportHealthy APIs. No Expo libraries or protocol. Do not fetch/eval arbitrary remote scripts or invent untested runtime APIs. Start one OS as vertical slice then other; gate production on both release builds and real device tests. Ship npm package with precise support matrix and migration guide.

### 6.6 Flutter, KMP and native work

First data capability SDKs: signed JSON/content, app-owned downloadable resource resolution, typed flags, caching defaults, telemetry. KMP commonMain for protocol/data; platform-specific crypto/storage/HTTP through reviewed libs or platform APIs. Native Android use supported Play Core update flows for store binaries; iOS notify/link to official store, use sanctioned App Store Connect operations. Server-driven UI only allowlisted declarative schemas with preinstalled known components/actions, bounded node count/depth, no arbitrary scripting, protected local actions. Do not change intended app features contrary to store policies.

Flutter full Dart code path research separately: understand AOT pipeline and engine/runtime, permissive dependency licensing and provenance, build reproducibility, embedded fallback, compatibility matrix, iOS supported interpreted execution model, Android Play policy, crash/recovery and performance. Examine appropriately licensed public components after per-file audit; no assumption hosted/proprietary code is available. Requires C++/Dart VM/compiler expertise, security review and demonstrated policy viability. If blocked, deliver Flutter data SDK honestly, keep code OTA capability disabled. No replacement native machine code or unsupported dynamic loader. Support exact Flutter versions only after physical release tests and benchmark on low-end devices. Engine maintenance/security patch cadence, signing chain and long-term compiler support are separate budget.

### 6.7 CLI commands and configuration (proposed)

    patchpilot login
    patchpilot init
    patchpilot doctor
    patchpilot release register --platform android --runtime <id>
    patchpilot update create --release <id> --bundle <path> --assets <manifest>
    patchpilot update sign --id <id> --key-ref <local-or-kms-ref>
    patchpilot deploy create --update <id> --channel staging
    patchpilot deploy request-approval --id <id>
    patchpilot deploy publish --id <id>
    patchpilot deploy rollout --id <id> --percent 10
    patchpilot deploy pause --id <id>
    patchpilot deploy rollback --id <id> --to <compatible-update>
    patchpilot status --app <id>

CLI must use REST, exit nonzero on blocked/rejected calls, provide --json with no secrets, --dry-run for planned changes, masked logs, retry idempotent writes only. No hardcoded endpoints/secrets; environment-specific config. Proposed patchpilot.yaml: app_id, framework, platform mapping, channels, runtime inputs, background check mode, telemetry opt-in and signing public metadata/key reference (not raw key). CLI never prints private keys or confirms success before verified server result. Provide GitHub Actions examples using workload identity, branch environment approval, least privilege and no secrets in fork PR jobs.

## 7. Customer dashboard specification (independent Next.js app)

Design an original, professional developer console: responsive, accessible, dark/light themes, keyboard nav, consistent status badges, searchable tables, visible role/organization and environment, empty/loading/error states, no filler. Every action calls authenticated Go REST API and handles errors. No hardcoded metric values beyond isolated demo/storybook.

| Route | Required capabilities / UI |
|---|---|
| /login,/onboarding | OIDC, create/join org, create first app, framework-specific quickstart |
| /org/[org]/overview | app count, recent releases, active deployments, adoption, health, quota; timeframe/filter |
| /org/[org]/apps | list/filter by framework/platform/status; create app wizard |
| /org/[org]/apps/[id] | platform tabs, app settings, IDs, integration instructions, current release |
| /apps/[id]/runtimes | fingerprints and compatible releases |
| /apps/[id]/releases | version/build/platform/runtime/created/publisher/status; detail, notes, git link |
| /apps/[id]/updates | filters, immutable hash, format/size, validation/signature, author, release; compare detail |
| /apps/[id]/deployments | channel/percentage/state/approver/schedule; draft, approve, publish, pause, resume, withdraw, rollback |
| /apps/[id]/analytics | time/OS/platform/runtime/release/channel/patch filters; download funnel, activation, adoption, crash-free sessions, rollback, latency |
| /apps/[id]/installations | pseudonymous install diagnostics, last check/status/runtime/errors; sensitive data redacted |
| /apps/[id]/issues | grouped typed errors, recent counts, affected release/update, safe stack if enabled |
| /apps/[id]/config | schema/type editor, defaults, revisions, diff, staging, publish/rollback |
| /apps/[id]/flags | flags, typed defaults, deterministic rollout segments, versions and approvals |
| /apps/[id]/integrations | GitHub/actions, webhook/Sentry/store integrations, credential status not secret |
| /org/[org]/team | invites, roles, pending approvals, member lifecycle |
| /org/[org]/security | scoped tokens, public signing keys, MFA requirements, audit/filter |
| /org/[org]/billing | tier, cycle, consumption, projected overage, checkout/portal, invoices, alerts |
| /org/[org]/settings | org info, retention, support, access and deletion request |

Patch detail: content ID, compatibility, build fingerprint, artifact digest/size, signature state, git, author, release/channel, deployment generation, rules, approvals, eligible/offered/download/activation counts, failure/rollback rate, latency, health baseline, timeline, errors and safe operational actions. Distinguish "eligible" from "checked", "downloaded" and "activated". Confirm high-risk actions with clear diff and reason/step-up; disabled UI is convenience, server still enforces authorization. Show data staleness, denominators and minimum sample. Never show signing secrets.

## 8. Separate staff administration dashboard

Different Next.js app/environment/build, own accessible original UI, private staff-only login/identity-aware gateway. Staff permissions per action; no customer session accepted. Data minimization.

| Route | Needed screens |
|---|---|
| /login | staff IdP, phishing-resistant MFA, no public account creation |
| /overview | customer counts, MRR/ARR, trial/active/past due, churn, API/system health, jobs, aggregate usage |
| /organizations | directory/search/status/plan/created; authorized detail with safe app counts and billing |
| /subscriptions | plan/period/status/usage, provider reconciliations, failed payment summary |
| /plans | versioned entitlements/pricing, approval before new versions; preserve existing subscription terms |
| /analytics | aggregate platform usage, activation trends, storage/request cost, errors, retention |
| /operations | delivery latency/error, cache ratio, jobs/dead letters, DB/worker health, status incidents |
| /support | tickets, time-limited customer-consented grants, revoke; redacted logs |
| /security | incident queue, risky login/publish attempts, scoped containment workflow |
| /audit | immutable staff actions, role changes, support access, safe export |
| /staff | identities, roles/requests, dual approval, revoke, last login |
| /settings | operational config, status links and safe feature entitlements (no arbitrary shell/SQL) |

Admin must not access raw customer application content by default, see secrets, reset customer MFA without secure recovery or bypass signing. Suspension stops new publishing/abusive delivery as documented but existing valid offline app remains working. Report admin action result from API; no UI-only change. Every staff mutation records reason, actor, scope, outcome and request id.

## 9. Analytics, health and cost metering

Define events and metrics before dashboards. Batch <=100 events and bounded payload size (initial hypothesis, benchmark); unique event UUID, validate schema/app/runtime, cap per-install rate, received timestamp authoritative for storage, tolerate bounded client clock skew. Deduplicate retries via unique event id. High-volume analytics may sample performance, but never sample the billing ledger without explicit metric policy. Treat event data as untrusted, cannot be proof of real human user or trusted crash. Correlate with known deployment and eligible artifact when possible, enforce one charge per proposed unique key (org/app/install/update) in billing period or one lifetime activation by documented definition; choose UNIQUE org/app/install/update lifetime first, later new policy version only. Never charge multiple retry events; reconcile anomalies. Privacy-aware random install id may change on reinstall; disclose counts are installations not people.

| Metric | Definition |
|---|---|
| Active installations | distinct app-scoped IDs seen within period (not accounts) |
| Eligible | eligible population estimate, label approximate |
| Offered | unique known installs receiving target offer |
| Download success | completed verified download / download attempts or unique starts (label denominator) |
| Activation rate | unique healthy confirmed installs / unique offered cohort |
| Activation success | healthy confirmation / attempted activation |
| Rollback rate | local fallback / attempted activations |
| Crash-free sessions | healthy sessions / observed app sessions, based on opt-in telemetry |
| Update latency | p50/p95 time from validated start to completion, excluding invalid timing |
| Version adoption | last-known reported release/update by active installation and date |
| Bandwidth/storage | provider-observed bytes/requests where available; logical bytes clearly labeled |
| MRR/ARR/churn | normalize current recurring provider contracts, distinguish invoiced/collected/tax/refund |

Go worker computes aggregates from durable events with incremental checkpoints, bounded backfill and idempotency; API reads indexed rollups. Use pagination and timeframe cap. Guardrails: minimum volume and time window (pilot 500 observed sessions; configurable), compare same platform/runtime baseline; stop expansion when failure rate rises above approved threshold, no major-action autonomy without explicit authorization. Low sample → insufficient data, not healthy. Auto-pause is safe default if authorized; auto-rollback requires compatible persisted state and preapproved signed bounded authority. Alerts with Slack/email/webhook signatures, retry caps. Exclude PII and payment credentials. Costs/analytics plan and exact-vs-estimate label.

## 10. Subscription, monetization and payment safeguards

Launch pricing hypotheses (USD/month), validate with actual cost and customer interviews before marketing:
| Tier | Price | Apps | Included healthy OTA activations/month | Seats | Analytics retention |
|---|---:|---:|---:|---:|---|
| Free | 0 | 2 | 5,000 | 1 | 7 days |
| Starter | 9 | 5 | 25,000 | 3 | 30 days |
| Pro | 29 | 20 | 100,000 | 10 | 90 days |
| Business | 99 | 50 | 500,000 | 25 | 365 days |
| Enterprise | custom | custom | custom | custom | negotiated |

Do NOT promise unlimited storage, bandwidth, cloud builds or unit economics yet. Add measured artifact size, monthly storage/transfer/request budgets and fair usage limits before paid launch. Safety essentials (verification, basic rollback, offline fallback) belong to every plan. A Free workspace includes one developer seat plus one restricted approval-only seat for protected production; never weaken two-person approval to accommodate billing limits. Later BYO storage and higher quotas, advanced approval/SSO/reporting. Meter successful unique activation, not retries/checks; telemetry is imperfect, define handling of offline/late/reinstall/abusive events, transparent invoice usage and corrections. Customer can view plan version, current cycle, past usage, exact limits, alerts and cap. Overages opt-in with published rate and spend ceiling; otherwise documented policy stops or queues future noncritical publishing after grace, not execution of valid existing patches or emergency rollback. Retain active and fallback artifacts by policy.

Provider adapter methods create checkout, billing portal, get subscription/invoice, verify webhook, reconcile. Paddle candidate subject to seller approval and payout check in Bangladesh; use sandbox first. Provider stores card info; backend never touches PAN/CVV. Verify exact raw-body webhooks via official SDK, timestamp tolerance, unique event keys; process idempotently with async queue and out-of-order reconciliation. Do not trust browser checkout success or mutable frontend tier. Server entitlements based on verified state, transactional quota/reservation and usage ledger. Handle trial/up/down/cancel, renewal, refunds, grace period, failed payments, duplicate/out-of-order events, invoice access. Plan edits new immutable version; no silent retroactive changes. Refund/finance actions approved/audited with provider access role.

Infrastructure estimate $35–245/month for a small pilot excluding build runners, people, audit, taxes, payment fees and reserves; not quote. R2 has published egress terms but storage, requests, worker/CDN, traffic patterns still cost. Example 17,000 installations × 3 updates × 3 MB = 153 GB transfers before retries; use provider measurements. No paid provisioning until user explicitly approves.

## 11. Infrastructure, deployment and performance

Local: Docker Compose for PostgreSQL/Redis/local S3-compatible storage or isolated R2 test bucket, development IdP, Go binaries and independent frontend processes. .env.example placeholder only; validate config on startup, fail closed production missing required secrets. Test fixtures and local seeded accounts must not exist in prod. Provide Makefile commands make dev, migrate, generate, test, lint, integration, security, build, seed-dev, load (implement and document actual commands; no fake output).

Prod topology: CDN/WAF → separate origins for public website/customer/admin/delivery/events. Private DB/Redis and worker; workload identities and TLS; storage/KMS scoped. Independent app release pipelines and environments. Terraform network/resources with plan review and remote encrypted state RBAC (state can contain secrets). Use single region first + tested backups; only promise multi-region if implemented. Admin ingress private and staff identity-aware. Separate secrets accounts and storage buckets by environment. No persistent prod dev key. Deployment read-only rollout health probes, zero/low-downtime migrations: expand-contract, backwards-compatible workers/SDK APIs, tested rollback of service binary. Database rollback must not destroy customer data. Docker multi-stage minimal non-root with health, resource budgets.

Performance targets as hypotheses: delivery p95 <200 ms under documented region/load and hot-cache hit assumptions, API p95 <300 ms for typical reads, availability target 99.9%, update check non-blocking, successful compatible activation >99% observed. Benchmarks include no-update fast response, signed metadata, burst launch after update, cold/warm cache, DB pool exhaustion, Redis outage, 5 MB download, 100 orgs concurrently, noisy tenant. Choose initial load baseline 100 RPS then model customer traffic (17k apps checking around same time can create bursts); report throughput, p95/p99/error, CPU, RAM, DB/queue. Optimize no-update small payload, CDN immutable asset cache, precomputed authorized deployment, bounded workers, SQL EXPLAIN/query indexes, no N+1, typed DTOs, connection pool deadlines. Do not use performance targets as verified claims until measured.

Observability: request/trace id, endpoint, status, latency, tenant pseudonym where needed, bounded label cardinality; delivery availability/latency, signature error, rate limit, cache hit, queue age, DB saturation, activation/fallback, billing webhook reconciliation and abuse alerts. Sensitive payload never logged. Document SLO/SLI, error budget, on-call and runbooks. Status page public aggregate only. Recovery drills and incident communication. Kill switches stop new unsafe delivery, not invalidate valid embedded releases. Separate dashboard API and delivery availability.

## 12. Verification and security acceptance

Use tests actually executed. Unit tests for policy/state/math/crypto validation; integration for real PostgreSQL/Redis/storage emulators; contract generated REST tests; end-to-end from CLI to API to signed delivery to real SDK; Playwright independent customer/admin frontends; fuzz manifest/archives/event parsers; go test -race; dependency SCA/SAST/SBOM/container and secrets. Set coverage target e.g. 80% business/security-relevant code but do not replace negative-path coverage with number.

Mandatory test matrix:
1. Cross-tenant ID substitution on every CRUD/nested/list/export and worker job; SQL RLS using actual runtime role; invalid tenant/connection reuse.
2. Customer cannot access admin API; staff cannot use customer role, sign content, impersonate or self-approve; expired/revoked role/session/token; MFA/CSRF/Origin; approval digest and race conflict.
3. Invalid signatures, wrong key role/root/key/app/platform/runtime/channel/schema, modified bytes, hash/length, replay/lower generation, expired metadata, key revocation/rotation, authorized higher-generation rollback.
4. Malformed/oversized metadata, archive traversal/expansion/duplicate, unsigned artifact, expired upload capability, cross-tenant ticket, overwrite attempt, SSRF webhook, injection, event flood.
5. Offline launch, interrupted/resumed download, corrupt/partial file, disk full, app kill/crash, concurrent SDK start, bad bundle near startup, successful healthy signal, store upgrade and data migration incompatibility. Actual physical release builds on Android and iOS; CI emulator alone insufficient.
6. Deterministic rollout at 0,1,5,10,50,100%; monotonically growing cohort for same seed; pause vs withdraw; signed prod promotion/expiry and approval invalidation. Verify cache not leaking tenant/cohort.
7. Duplicate/out-of-order provider events, invalid signature, trial/exhausted quota, grace/cancel existing app survival, unique usage event, reconciliation/refund, unauthorized invoice access; no PAN/CVV.
8. Backup restore, KMS rotate/revoke, queue crash/retry, DB/Redis/CDN outage, rate-limit fairness, event retention/deletion, incident containment; log redaction and no secrets.
9. Contract/UI: true loading/error/empty states, route permissions, no mocked success or seeded real dashboard, accessibility, pagination, chart denominator and timezone.
10. License and policy review; independent pentest; no unresolved material high/critical risks at public launch without explicit security acceptance (critical must be fixed). No production claim on failed/untested gate.

Release CI checks: gofmt/go vet/go test ./.../go test -race ./...; govulncheck ./...; staticcheck if installed; Go fuzz bounded in CI and longer scheduled; frontend typecheck/lint/tests/build; migration scratch DB up/down/upgrade and generated contract diff; integration/security test suite; vulnerability/secret scan, SBOM, image scan and signed artifact provenance. Human review required prior to protected deploy. Track exact command outputs and missing services, independently verify package installation/compatibility.

## 13. Ordered implementation milestones (Claude must stop at every gate)

Each milestone can contain several reviewed slices. No calendar promise. Maintain docs/PROGRESS.md with status (NOT STARTED/IN PROGRESS/BLOCKED/VERIFIED), dependencies, acceptance evidence, risks, exact test commands, changed files and next proposed slice. P0 is the only milestone authorized by the first prompt. Later milestones require review. Security controls belonging to each slice must be implemented simultaneously, not deferred to P12.

### P0 — Discovery, architecture, policy and threat model (3–5 working days indicative)
Dependencies: none.
1. Inspect repo/current instructions and inventory existing files. Choose pinned versions based on official support, update compatibility and licenses.
2. Record product scope and capability matrix, non-Expo decision, bare RN first, Flutter gated R&D and native/KMP data-only.
3. ADRs: modular Go backend and independent apps/REST, staff identity boundary, Postgres RLS and scoped DB, artifact signing/deployment trust, storage/queue/analytics, billing and privacy.
4. Diagram data flows and trust boundaries, threat register, security requirements/ASVS mapping, residual risks. Document policy assessment tasks and licensing review.
5. Design initial OpenAPI and immutable manifest specification; identify RN native bundle-loading feasibility and test device availability. Decide IdP and local emulator; reject uncertain claims.
6. Create tracker, risk register, local prerequisites and milestones. Ask user before paid account/provider decisions.
Gate: architecture reviewed, no contradiction in scopes, unresolved risks explicitly identified, no production infrastructure provisioned. Evidence: ADRs, docs/security files, compatibility matrix, tracker, P1 plan.

### P1 — Repository and secure local platform (week 1–2)
Dependency: P0 approved.
1. Initialize Go module, packages and binaries with minimal health and config validation; independent Next.js scaffold/customer/admin + marketing/docs. Separate env schemas and REST clients.
2. Compose postgres/redis/storage/dev IdP; migration role and app roles. Add structured redacted logs/request IDs, deadlines, graceful shutdown.
3. Set up OpenAPI lint/generation and build commands; baseline Go/frontend CI/test, secret/dependency checks. Add local dev fixtures only.
4. Add basic RLS tenant isolation schema tests and per-service ingress configuration. Health probe tests, no default secrets in prod.
Gate: reproducible local startup; four Go binaries/customer+admin apps build separately; DB migration succeeds on clean DB; frontends never directly query DB; CI reports actual checks. No cross-surface routes.

### P2 — Identity, organization, RBAC (week 2–3)
Dependency: P1.
1. Integrate customer OIDC, validated callback, opaque sessions/CSRF, logout/revoke. Staff separate issuer/client + private ingress + MFA policy.
2. Migrate organizations/memberships/invites/staff identities and roles; scoped SQL and RLS. Implement central authorization + role tests.
3. Customer REST me/org/invite/member/settings + real onboarding UI. Staff REST staff/me + staff login with distinct roles. Add API/service tokens only with scoped hash/expiry/revoke.
4. Write audit append events and approval/step-up foundation; ensure no PII payload. Test rate limit and recovery.
Gate: create/join org; two real tenants deny access to each other's nested resources; customer token cannot hit admin; support cannot impersonate; revoked sessions and CSRF tests pass.

### P3 — Applications, releases, compatibility and CLI (week 3–5)
Dependency: P2.
1. Schema apps/platforms/channels/runtimes/releases. Define exact compatibility fingerprint inputs and supported capabilities.
2. REST and customer screens for app registration wizard, runtime, versions and release history; protected production channel.
3. Go CLI login/init/doctor/release register/status; config schema, generated/typed REST client, masked output, tests. Bare RN sample release integration skeleton only, no fake OTA.
4. Add native-change detection adapter tests and reject Expo/unsupported framework code formats.
Gate: register distinct Android/iOS release fingerprints; create two orgs; wrong-runtime or wrong-tenant updates rejected; CLI works against local Go REST; app/release UI real data.

### P4 — Artifact pipeline and signing (week 5–7)
Dependency: P3.
1. Storage interface; bounded staging upload intent and finalize worker; hash/length/archive validation; immutable tenant-scoped object; cleanup/references/quotas.
2. Customer public-key registry, key roles and local CLI signing. Canonical manifest spec, test vectors across Go/Kotlin/Swift; trust root/metadata format reviewed, key rotation documented.
3. REST draft/validate/sign endpoints; update detail UI real artifact status; reject unsupported type and runtime. Worker separate credential and no arbitrary execution.
4. Threat tests: tampering, invalid key/tenant/runtime, upload overwrite, expired ticket, resource limits, zip paths, malicious URL; audit signed operations.
Gate: known signed artifact is verified and immutable; one-byte altered content and invalid/cross-tenant keys fail server/client test vector; no customer private key ever reaches server. Security review prior to SDK activation.

### P5 — Deployments and delivery API (week 7–9)
Dependency: P4.
1. State machine, immutable approval digest, signed deployment metadata, customer/delegated signer constraints and distinct approver. Generation and idempotent transition logic in DB.
2. Create/publish/promote/rollout/pause/resume/withdraw/rollback APIs and real customer UI. Approvals and step-up. No staff publish.
3. Public Go delivery check and ticket/metadata signed docs; strict eligibility, cache dimensions, rate limits. Test monotonic deterministic bucketing.
4. Audit, rollback compatibility and high-generation behavior, stale/expiry/online revoke/offline policy; event generation.
Gate: authorized artifact can be staged, approved and rolled out; unauthorized staff/customer blocked; 0–100% math consistent; wrong runtime/old signed generation rejected; cache isolation and concurrent requests tested. No claim client is usable before P6.

### P6 — Bare React Native SDK, first real OTA (week 9–14+)
Dependency: P4–P5 and verified RN version.
1. Create bare RN sample app with embedded bundle/trust roots. Pin RN/Hermes/toolchain/runtime; build Android and iOS release. Prove documented host/bundle loader integration separately. No Expo.
2. TS public API + native Kotlin/Swift (or required host language) updater, durable install state/verification, staged atomic files, version pointer and embedded fallback.
3. Implement Metro/Hermes artifact generator matching runtime, asset resolver, CLI update create/upload/sign/deploy. Physical Android vertical slice first; then iOS.
4. Connect check/download/apply and healthy callback, quarantine/watchdog, safe rollback; offline and interrupted behavior, safe storage limits. Add diagnostic events.
5. Test new native dependency rejection, compatible JS/asset change, tamper/replay, crash before JS startup, disk/network interruptions, app store binary upgrade; benchmark low-end.
Gate: reproducible compatible signed update changes already-installed bare RN sample on physical Android and iOS release builds; failed patch safely falls back; manifests/signatures independently verified; no native-code replacement; support/policy constraints documented. If blocked, stop and narrow support honestly, do not fake success.

### P7 — Telemetry, analytics and release health (week 12–16)
Dependency: P5–P6 event definitions and real SDK.
1. Ingest bounded/dedup events, privacy/retention, run aggregate worker and checkpoints.
2. Implement delivery health/adoption/funnel/error/latency endpoints; customer overview, update details and chart filters. No fabricated metrics.
3. Guardrails minimum sample and baseline; alerts, consented auto-pause only, approved rollback policy. Admin aggregate operation views.
4. Load test traffic, duplicates, noisy tenant, late events, privacy deletion and recovery.
Gate: real device events reflected correctly, denominator/staleness displayed, no double count, control guardrails can safely stop expansion, staff has aggregate-only access.

### P8 — Billing & usage metering (week 16–18)
Dependency: P2/P7, billing provider sandbox approval.
1. Plans/entitlements versioned, unique ledger, quota and grace model; no billing failed/retried updates. Compare costs and activation definition.
2. Provider adapter with sandbox checkout/portal/webhooks/reconciliation, idempotency/replay. Billing UI and invoices, spend cap alerts. No card data.
3. Staff finance dashboard, pricing version approval and safe reconciliation. Test canceled subscription preserves valid existing update and emergency rollback.
Gate: sandbox subscribe/renew/change/cancel/failed payment/refund cases, validated ledger and no double counting; entitlement enforced server; merchant payout/fees verified before paid launch.

### P9 — Complete independent staff app, customer workflows & integrations (week 18–20)
Dependency: P2–P8.
1. Staff directory/roles/support grants/incident/containment/audit/safe jobs/retry/usage/finance.
2. Customer settings, token/key management, exports, alerts, GitHub integration docs, accessibility and empty/error states.
3. Staff API deployment separate credentials and ingress, no direct DB or user impersonation. Integration egress restrictions.
Gate: Playwright proves forbidden staff/customer routes; staff actions auditable; customer consent grants revoke; operational views accurate; no privileged routes shipped in customer client.

### P10 — Native/KMP/Flutter data SDK and store release integration (months 5–8, conditional)
Dependency: secure protocol + P6 proven.
1. Common typed remote configuration schema, safe defaults, signed revisions, cache TTL, staged config, feature flag rules.
2. Individual Kotlin/Swift and Flutter plugins; KMP common library + target integration. Each uses appropriate crypto/HTTP/storage and verifies shared protocol test vectors.
3. Demo apps, data/resource resolution, safe declarative components only if approved; no executable payload.
4. Official store API adapters for read-only release status first, then explicit approved write operations with secure scoped credentials. Android official in-app updates; Swift update link.
Gate: physical-device signed-data update works on named frameworks/targets; no arbitrary native replacement; unsupported operations reject; reports reflect actual scope. Publish precise SDK/version compatibility.

### P11 — Flutter code-push research (parallel research, months 6–15+)
Dependency: policy/engineering specialist and independent evidence, not MVP.
1. License audit and upstream toolchain study; select supported Flutter/Dart/engine versions, reproducible builds, ABI and fallback design.
2. Prototype compatible execution approach with platform constraints; test interpreter performance, crash handling, asset handling and device compatibility. Keep lab/private; no reviewer bypass.
3. Formal threat model and third-party review of custom runtime, documented store policy assessment. Maintain upstream security patches and test matrix.
4. If feasibility/policy fails, stop; continue supported Flutter data SDK. Only enable code-push feature after actual proven safe capability and proper approval.
Gate: reviewed real release-build evidence, signed compatible patch, offline fallback, benchmark, lockstep engine compatibility and policy assessment. Do not promise general Flutter OTA from package alone.

### P12 — Production hardening, launch and operation
Dependencies: approved P1–P9 for RN MVP; P10/P11 only for advertised features. Security controls throughout—not first added here.
1. Review architecture, ASVS evidence, independent application/API/supply-chain pentest; fix critical/high findings. Audit client upgrade trust and key recovery.
2. Benchmark delivery and API; test real store distribution workflow, security incident, backup restore, KMS rotation, network/DB/Redis/CDN outage, retention.
3. Terraform plan with user approval, private production deployments, logs/alerts/status/limits, runbooks, operational ownership and incident contacts.
4. Review actual prices/merchant and legal terms/privacy/data retention/subprocessor/legal policy. Pilot 3–10 consenting customer apps with small rollouts, measure cost and reliability; gradual availability.
5. Publish SDK versions, changelog, precise support matrix, migration docs, contact/security vulnerability disclosure, SLA only if supported.
Gate: reviewed evidence and human go-live approval; no fake SLA, compliance or all-framework parity. Current known risks and limitations clearly communicated. Keep emergency rollback/containment drill schedule.

## 14. Suggested first 30 days (solo, limited time)

Week 1: P0 only plus approved P1 scaffold if time; technical discovery and risk register, contracts, local compose, service identities, CI. Week 2: finish P1, prove separate auth/customer/staff/tenant RLS. Week 3: P2 organization CRUD and tenant authorization tests; independent onboarding and staff login. Week 4: P3 register app/runtime/release and CLI; define exact signed artifact format and plan P4. Do not claim a finished OTA engine in 30 days.

Small team target: secure bare RN MVP approximately 4–8 months (validation and security workload variable); full multi-framework data SDKs 6–12 months; custom Flutter compiled code path 12–24+ months or not feasible. These are estimates, not commitments. Founder owns product, Go/cloud/dashboard and mobile integration; bring systems engineer for Flutter runtime, native QA and independent security specialist. Dedicated hosted build workers and multi-region infrastructure later only after measured demand; customer CI builds initially.

## 15. Definition of done (per slice and release)

- REST schema, generated clients and actual behavior consistent.
- Persist real data; migrations and scoped query tests, no unauthorized cross-tenant access.
- Auth/permissions/role/approval and error handling tested; no secrets in logs or code.
- UI loads actual API data with proper empty/loading/error/permissions; no demo-only success.
- Unit/integration/negative/security tests, documented run instructions and actual command output.
- Audit/version/idempotency where necessary; backward compatible contracts for distributed SDKs.
- Performance and limits documented; no uncontrolled goroutines, storage or retries.
- Docs support matrix, ADRs, security changes, unresolved risk and milestone tracker updated.
- User review before next milestone and separate go-live permission. No production-ready claim absent real verified evidence.

## 16. Progress template (create docs/PROGRESS.md in P0)

    Milestone: P0
    Status: NOT STARTED
    Owner:
    Approved slice:
    Dependencies:
    Acceptance criteria:
      [ ] ...
    Evidence/commands/results:
    Changed files:
    Security tests:
    Known limitations and unresolved risks:
    Decisions needing founder approval:
    Next proposed slice:

## 17. Differentiation after dependable MVP

Cross-framework visibility, safe key custody, deep patch diagnostics, deterministic targeting, customer storage mode, migration and simple CLI, regional delivery, reliable config/flags, enterprise approval/audit/self-hosted options. Build a real support and reliability program. Avoid generic "better" claims; compare measured integration time, activation success, latency, security and documented scope. Later MCP tools can read status/create draft; same RBAC and approvals for deploy, no privileged shortcuts. AI risk suggestions never autonomously publish arbitrary patches.

## 18. Official reference and security review checklist

Verify current versions and terms before implementation. These references provide starting points, not certification:
- Go security best practices: https://go.dev/doc/security/best-practices
- Go vulnerability tools: https://go.dev/security/vuln/
- OWASP ASVS: https://asvs.owasp.org/
- OWASP API Security: https://owasp.org/API-Security/
- OWASP password storage: https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html
- OWASP cryptographic storage: https://cheatsheetseries.owasp.org/cheatsheets/Cryptographic_Storage_Cheat_Sheet.html
- PostgreSQL RLS: https://www.postgresql.org/docs/current/ddl-rowsecurity.html
- The Update Framework: https://theupdateframework.io/
- OpenAPI: https://spec.openapis.org/oas/latest.html
- React Native: https://reactnative.dev/docs/getting-started
- Hermes: https://reactnative.dev/docs/hermes
- Flutter architecture: https://docs.flutter.dev/resources/architectural-overview
- Shorebird architecture for research, not proprietary replication: https://docs.shorebird.dev/architecture/
- Apple review guidelines: https://developer.apple.com/app-store/review/guidelines/
- Apple developer agreement: https://developer.apple.com/support/terms/apple-developer-program-license-agreement/
- Google Play Device and Network Abuse: https://support.google.com/googleplay/android-developer/answer/16559646
- Play in-app updates: https://developer.android.com/guide/playcore/in-app-updates
- Kotlin/Native: https://kotlinlang.org/docs/native-overview.html
- Cloudflare R2 pricing: https://developers.cloudflare.com/r2/pricing/
- Paddle supported supplier countries: https://www.paddle.com/help/start/intro-to-paddle/which-countries-are-supported-by-paddle

## 19. First Claude Code instruction

Place CLAUDE.md and IMPLEMENTATION_PLAN.md in repository root. Start Claude Code in that repository. Ask:

    Read CLAUDE.md and IMPLEMENTATION_PLAN.md completely.
    Inspect the repository and execute P0 only.
    Write architecture ADRs, compatibility matrix, threat model, security
    verification matrix and docs/PROGRESS.md. Identify technical blockers.
    Do not provision paid or production resources or proceed to P1.
    Return files created, evidence, unresolved decisions, and P1 proposal.

Approve each next slice after reviewing real tests. Keep signing keys and production credentials out of prompts, Git and shared logs.
