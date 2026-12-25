# REST API conventions v1 (draft)

Status: Draft. The contracts are `api/customer.v1.yaml`, `api/admin.v1.yaml` and `api/delivery.v1.yaml` (OpenAPI 3.1.0, health operations only so far), linted by Redocly `recommended-strict`; this file sets the rules they follow. Use one-value `enum` instead of `const`, because oapi-codegen v2.9.0 generates `const` as an untyped `any`. `events.v1.yaml` is added with the first event operation (P7). Endpoint inventory is plan section 4.

## Surfaces and security schemes

| Document | Host | Auth | Notes |
|---|---|---|---|
| `api/customer.v1.yaml` | api.example.com, app.example.com/api via proxy | customer session cookie + CSRF header; scoped API token (`Authorization: Bearer pp_...`) for CLI/CI | tenant-bound |
| `api/admin.v1.yaml` | private staff ingress | staff session cookie + CSRF header, step-up for privileged ops | never reachable with customer credentials |
| `api/delivery.v1.yaml` | updates.example.com | public app ID; optional installation credential | read-only eligibility and metadata |
| `api/events.v1.yaml` | events.example.com | public app ID + installation ID, rate limited | telemetry only |

No document references another's paths. P1 adds health endpoints (`/healthz` liveness, `/readyz` readiness) that reveal no internals.

## Rules

- Paths under `/v1`. IDs are opaque UUIDv7 strings. Times RFC 3339 UTC.
- Request bodies: `additionalProperties: false`, explicit `maxLength`, `maxItems`, numeric bounds. Server caps body size per route (default 1 MiB, lower where possible) with `http.MaxBytesReader`.
- Successes (ADR-0018): every 2xx JSON body on the customer API is `{"data": <resource>, "meta": {"requestId": "..."}}`; 204 has no body. The delivery API keeps its own bodies (device protocol).
- Status codes: 200 read or change, 201 created, 202 accepted for later work, 204 nothing to return, 400 invalid input, 401 no or bad credentials, 403 not allowed, 404 missing or not yours, 409 conflict or stale state, 413 too large, 415 wrong media type, 429 rate limited, 503 a dependency is down.
- Errors: RFC 9457 `application/problem+json` with `type`, `title`, `status`, `code`, `detail`, `requestId`. Never SQL, stack traces, tokens, or whether another tenant's resource exists (cross-tenant lookups return 404). Dashboard RPC errors carry the same problem as a `common.v1.Problem` detail inside Connect's error body.
- Pagination: cursor-based, `limit` default 25, max 100, stable sort on indexed columns, allowlisted filters.
- Concurrency: state changes take `If-Match` with the resource's ETag or version; mismatch returns 412.
- Idempotency: create, publish, rollback and billing operations require `Idempotency-Key`. The key is bound to actor, tenant, route and body hash; same key with a different body returns 409. Stored durably with the result.
- Rate limits return 429 with `Retry-After`.
- Authenticated responses send `Cache-Control: no-store`.
