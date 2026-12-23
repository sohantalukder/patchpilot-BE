# P2.4 design and security note: API tokens, sign-in audit, rate limits and step-up

Scope:
- scoped API tokens for the CLI and CI, with one REST read that uses them;
- audit events for sign-in and sign-out;
- Valkey rate limits that fail closed;
- the step-up foundation for privileged staff actions.

This note applies ADR-0003 (item 8 on CI tokens), ADR-0004, ADR-0006 (item 6) and ADR-0010.

## API tokens

- **Issuing:** owners and admins create tokens in the dashboard (`ApiTokenService`). A token belongs to one organization and has explicit scopes. Today the only scope is `org:read`; release scopes come with P3.
- **Lifetime:** every token has a 1 to 365 day lifetime. The database also refuses expiry beyond 366 days.
- **Secret:** `ppat_` plus 256 random bits, returned once. The `ppat_` prefix lets secret scanners spot leaked tokens. Only the SHA-256 and a 13-character display prefix are stored.
- **Use:** `Authorization: Bearer ppat_...` on REST only. The token is not a dashboard session, and a session cookie is not a token.
- **Lookup:** before authentication the token's organization is unknown. The server sets `app.api_token_hash` (hex SHA-256 of the presented value), which makes exactly that one token row readable through RLS. Unknown, revoked and expired tokens all answer 401 with `WWW-Authenticate: Bearer`, without saying which case applies.
- **Organization access:** a token reaches only its own organization. Any other organization ID answers 404, like a nonexistent one, and the scope is checked before data is read.
- **Usage tracking:** `last_used_at` updates at most once a minute.
- **Audit:** creating and revoking a token are audited with the acting identity. Responses carry `Cache-Control: no-store`.

## Sign-in audit

- Customer sign-in, sign-out and rejected sign-ins go to `auth.events`. Staff events go to `staff.audit_events`.
- Each event holds only the identity ID, action, outcome and request ID. A rejected sign-in has no identity.
- Both tables are append only for the runtime roles.
- If an event can't be written, sign-in fails and no cookie is set.

## Rate limits

`internal/platform/ratelimit` counts fixed windows in Valkey (go-redis v9.24.1). Keys are SHA-256 truncated, so client addresses and identities aren't stored in Valkey.

| Surface | What | Key | Limit |
|---|---|---|---|
| customer-api | `/v1/auth/*` | client address | 20 per minute |
| customer-api | `/v1/organizations/*` (API tokens) | client address | 120 per minute |
| customer-api | every RPC | identity, after the session check | 300 per minute |
| admin-api | `/v1/auth/*` | client address | 10 per minute |
| admin-api | every RPC | staff identity | 120 per minute |

- **Over the limit:** REST answers 429 with `Retry-After`; RPC answers `RESOURCE_EXHAUSTED`.
- **Valkey unavailable:** REST answers 503 and RPC `UNAVAILABLE`. Requests are refused, never allowed (ADR-0006). Health and readiness aren't limited, and readiness doesn't depend on Valkey.
- **Client address:** the direct peer, unless that peer is in `TRUSTED_PROXIES`. Only then is `X-Forwarded-For` read, taking the rightmost entry that isn't itself a trusted proxy. A client can't pick its own key.
  - When the dashboards' server-side `/api` proxy is deployed, its address must be in `TRUSTED_PROXIES`; otherwise every browser shares one key.
- **Configuration:** `VALKEY_URL` is required for customer-api and admin-api. Outside development it must be `rediss://` with no placeholder password.

## Step-up foundation

- **Recording auth time:** sessions now store the ID token's `auth_time` (`auth.sessions.auth_time`, `staff.sessions.auth_time`).
- **Forcing a fresh login:** staff login accepts `reauth=true`, which sends `max_age=0` and `prompt=login`, so the IdP must authenticate again even with a live IdP session.
- **Where it applies:** granting or revoking a staff role needs an authentication less than 10 minutes old. If it's older or unknown, the answer is `FAILED_PRECONDITION` and the attempt is audited. The client then signs in again with `reauth=true`.
  - If the IdP ignores `max_age`, `auth_time` stays old and the check keeps failing, which is the safe direction.
- **Not yet:** customer approvals with an immutable digest and a distinct approver are part of deployments (P5), not this slice.

## Tests

- `tests/integration/api_token_test.go`, `ratelimit_test.go`, `signin_events_test.go`;
- unit tests for client-address parsing, the HTTP limiter middleware, Valkey config, `reauth` and `auth_time`;
- the customer contract test now covers the token endpoint's 401.

Mutation checks are listed in `docs/PROGRESS.md`.
