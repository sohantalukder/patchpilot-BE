# P2.5 frontend sign-in and onboarding

Scope: the screens in patchpilot-FE that sit on the P2.1–P2.4 APIs. No new backend behaviour, no new trust boundary. ADR-0009 and ADR-0010 apply; the backend controls are in `p2-1-customer-sign-in.md`, `p2-2-staff-sign-in.md`, `p2-3-organizations.md` and `p2-4-*`.

Slices:
- P2.5a customer: sign-in, signed-in identity, sign-out, list and create organizations.
- P2.5b customer: members, roles, invitations (create, list, revoke, accept by link).
- P2.5c customer: API tokens (create once-shown secret, list, revoke).
- P2.5d staff: sign-in with second factor, staff list, grant and revoke staff roles.

## Rules the screens follow

| Concern | Rule | How it is checked |
|---|---|---|
| Authorization | The UI never decides access. Every screen renders what the API returns; a hidden or disabled control is convenience only. | Backend per-route and cross-tenant tests (P2.3). UI tests cover the permission-denied state. |
| Session handling | The session is the host-only `__Host-pp_session` cookie set by the Go API. The frontend never reads, stores or forwards a token (no localStorage, no URL, no `NEXT_PUBLIC_*`). | Code review; transport test asserts `credentials: "same-origin"`. |
| Sign-in | A plain navigation to `/api/v1/auth/login?returnTo=<local path>`. The API validates `returnTo`; the UI only ever passes a fixed local path. | Backend unit tests for `returnTo`; UI test asserts the link. |
| Signed-out detection | Only Connect code `unauthenticated` means signed out. Any other error shows an error state with retry, not the sign-in screen, so an outage is never mistaken for a sign-out. | `isUnauthenticated` unit test; screen test for both cases. |
| Sign-out | `SessionService.Logout`, then the cached query data is dropped so no account data stays on screen. | Screen test. |
| Error text | Shown messages are fixed UI copy or the API's validation message for the field. Raw transport errors (hosts, ports, stack traces) are never rendered. | Screen tests assert generic copy on unknown errors. |
| CSRF | Unchanged: RPC is POST with `Connect-Protocol-Version` and the API checks `Origin`. The UI adds no form posts. | P2.1 integration tests; manual check against the live stack. |
| Secrets shown once | API token secrets (P2.5c) and invitation links (P2.5b) are shown once, kept only in component state, and never cached by the query client. | Screen tests in those slices. |

## Decisions made while building

- **Invitation links** are `/invitations/accept#token=<token>`. The token is in the fragment, so browsers never send it to a server, a proxy log or a `Referer`. The accept page reads it, removes it from the address bar and history with `history.replaceState`, and keeps it in this tab's `sessionStorage` only so it survives the sign-in round trip. It is dropped once accepted or when the API says the caller is already a member. It stays after `failed_precondition`, so someone signed in with the wrong account can switch accounts and retry. The token alone grants nothing: it is single use, expires after 7 days and only works for the invited verified email (P2.3).
- **Joining needs a press.** Opening an invitation link never joins by itself.
- **Secrets shown once** (invitation links, API token secrets) are read from `mutateAsync`, kept in component state, and the mutation is reset with `gcTime: 0`, so the query client never holds them after Done.
- **Staff step-up.** A role change refused with `failed_precondition` shows "Sign in again", which goes to `/api/v1/auth/login?reauth=true`. The UI never offers changes to your own roles, the other case that returns `failed_precondition`.
- **Role-based controls** come from `permissions.ts` (customer) and the caller's staff roles (staff). They mirror `internal/domain/authz` only to decide what to show; every live check below also calls the API directly with the forbidden action and sees it refused.

## Not covered

- Browser end-to-end tests are not in CI. Each slice was checked against the live local stack (Keycloak, both APIs, the Next.js proxies) by a scripted HTTP client that follows the real redirects and posts the IdP forms, including TOTP for staff. Those scripts are not committed, and no real browser rendered the screens: rendering is covered by jsdom tests only.
- Content-Security-Policy still has no `script-src` (shortcut recorded in `@patchpilot/config/next.js`, planned for hardening).
