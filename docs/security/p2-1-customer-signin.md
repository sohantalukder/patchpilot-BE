# P2.1 design and security note: customer sign-in

Scope: customer login through OIDC, server-side sessions, logout, and the first authenticated RPC (`SessionService.GetMe`). Organizations, roles, staff login, API tokens and rate limits are later P2 slices. This note applies ADR-0003 and ADR-0010.

## Flow

1. The browser opens `GET /api/v1/auth/login?returnTo=/path` on the customer app. Next.js proxies it to customer-api `GET /v1/auth/login`.
2. customer-api creates a login flow and sends the browser to the IdP (`302`):
   - random 256-bit `state` (only its SHA-256 is stored), nonce, and PKCE S256 verifier;
   - a sanitized `returnTo`;
   - the flow expires after 10 minutes.
3. The IdP redirects to `/api/v1/auth/callback?code&state`. customer-api:
   - looks up the flow by `state` hash and deletes it in the same statement (single use; replay fails);
   - exchanges the code with the PKCE verifier and the confidential client secret;
   - verifies the ID token (issuer, audience, expiry, signature, nonce) with go-oidc;
   - upserts the identity by `(issuer, subject)`, never by email;
   - creates a session.
4. The session token is 256 random bits, sent only as cookie `__Host-pp_session`:
   - `Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`, no `Domain`;
   - the database stores only its SHA-256.
   - Sessions expire after 30 minutes idle and 12 hours absolute; idle expiry slides at most once a minute.
5. RPC calls (`SessionService`) authenticate from the cookie in a Connect interceptor. `Logout` revokes the session row and clears the cookie.

## Controls and where they are tested

| Threat | Control | Test |
|---|---|---|
| Login CSRF / mix-up | per-flow `state` stored server-side, single use, 10 min expiry; nonce checked in ID token | integration: unknown, replayed and expired state rejected |
| Code interception | PKCE S256 (IdP also enforces it, P1 slice 4a) | E2E against Keycloak |
| Token forgery | go-oidc verifies signature, issuer, audience, expiry; nonce compared | E2E; unit test with wrong nonce |
| Open redirect | `returnTo` must be a local absolute path (`/x`), not `//host`, no backslashes or control characters; otherwise `/` | unit tests |
| Session theft from DB | only SHA-256 of tokens stored | integration reads the row |
| Session fixation | new random token on every login; no token accepted from the URL | E2E |
| CSRF on RPC | every RPC is POST with `Connect-Protocol-Version` (a non-simple header, so cross-site requests need a CORS preflight, which we never grant), `Origin` must equal the app's public origin, cookie is `SameSite=Lax` | integration: wrong or missing Origin refused |
| Stale or revoked session | idle and absolute expiry, `revoked_at`, checked on every request | integration |
| Account linking by email | identity key is `(issuer, subject)` | schema unique constraint |
| IdP outage | provider discovery is lazy and retried; login returns 503, the API stays ready | unit |
| Cross-role DB access | auth tables live in schema `auth`, granted only to `pp_customer_api` | integration |

CSRF tokens: the plan asks for a CSRF token plus an Origin check on state-changing requests. In this design the only state-changing browser requests are Connect RPC POSTs with a required custom header and an exact Origin check, and the login callback is protected by `state` and PKCE. There are no HTML form posts. That meets OWASP's custom-request-header defence. A synchronizer token will be added if any form-encoded or simple-request endpoint is introduced.

## Not in this slice

Rate limiting on login and the callback (P2.4), staff realm and MFA claim checks (P2.2), memberships and roles (P2.3), audit events for login and logout (P2.4), and the frontend login button (P2.5, after the npm token). A cleanup job for expired login flows and sessions comes with River; until then, each new login deletes expired flows.
