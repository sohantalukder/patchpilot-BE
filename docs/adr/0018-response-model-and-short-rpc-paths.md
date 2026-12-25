# ADR-0018: One response model and shorter RPC paths

Status: Accepted 2026-12-25 (founder decision). Amends ADR-0010 (package naming and response shape); Connect RPC stays for the dashboards.
Date: 2026-12-25

## Context

The founder found the dashboard API hard to work with: paths such as `/patchpilot.customer.v1.AnalyticsService/GetAppUsage` are long, success bodies differ per method, and errors come in two shapes (Connect's `{code, message}` on RPC, RFC 9457 problems on REST). An unknown RPC method even answered with plain text. On 2026-12-25 the founder chose to keep Connect RPC, shorten its paths, and give every dashboard RPC and CLI REST response one model. The device delivery API keeps its protocol.

## Decision

1. **Shorter RPC paths.** Proto packages drop the `patchpilot.` prefix (`customer.v1`, `admin.v1`, `common.v1`) and services drop the `Service` suffix. Services that would share a name with a message in their package take the plural resource name: `Session`, `Organizations`, `ApiTokens`, `Apps`, `Deployments`, `Analytics` for customers; `Session`, `Staff`, `Operations` for staff; `Status` in common. A path is `/customer.v1.Analytics/GetAppUsage`, `/customer.v1.Apps/ListApps`, `/admin.v1.Operations/GetPlatformUsage`, `/common.v1.Status/GetStatus`. Files move to `proto/{customer,admin,common}/v1/`. buf's `SERVICE_SUFFIX` rule is turned off for this.
2. **Success: `{data, meta}`.** Every RPC response message has exactly two fields, `data` (the payload message, named `<Method>Data`) and `meta` (`common.v1.Meta`: `request_id`). Every 2xx JSON body on the customer REST API (the CLI's) is `{"data": ..., "meta": {"requestId": ...}}`. A server interceptor and the REST writer fill `meta`; handlers only build `data`. 204 responses have no body.
3. **Errors: RFC 9457 everywhere.** REST errors stay `application/problem+json` with `type, title, status, code, detail, requestId`. Connect's error body format is fixed by the protocol, so an RPC error keeps `{code, message}` and carries the same problem as a typed detail (`common.v1.Problem`). The frontend reads that one shape through a helper.
4. **Status codes follow the outcome.** REST: 200 read or change, 201 created, 202 accepted for later work, 204 nothing to return, 400 invalid input, 401 no or bad credentials, 403 not allowed, 404 missing or not yours, 409 conflict or stale state, 413 too large, 415 wrong media type, 422 not used (400 covers validation), 429 rate limited, 503 dependency down. RPC: Connect maps each error code to its HTTP status (`unauthenticated` 401, `permission_denied` 403, `not_found` 404, `invalid_argument` and `failed_precondition` 400, `already_exists` and `aborted` 409, `resource_exhausted` 429, `unavailable` 503, `internal` 500); a successful call is always 200, which the Connect protocol requires. Unknown RPC methods answer a 404 problem.
5. **Out of scope.** The delivery API (`/v1/check`, `/v1/events`) keeps its bodies and status codes; changing them needs a new device protocol version. Health probes, `/openapi.yaml` and `/docs` keep their bodies.

## Consequences

- Every dashboard RPC, the TypeScript RPC package (0.8.0), the customer REST contract, the CLI and its generated client change together. Clients built against 0.7.0 or earlier break; nothing is published yet.
- Responses carry a request ID that support can match to server logs.
- The Caddy edge and ingress map route the new RPC prefixes.
