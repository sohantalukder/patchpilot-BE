# P2.2 design and security note: staff sign-in

Scope: staff login to admin-api through the staff realm, with a second factor the API checks itself, plus staff sessions, logout and the staff `SessionService` RPC. It also covers proof that customer and staff sessions never cross. Staff roles, support grants and step-up for privileged commands come later (P2.3, P9). This note applies ADR-0003 and ADR-0010 and reuses the P2.1 flow (`docs/security/p2-1-customer-signin.md`) wherever this note does not say otherwise.

## What is shared and what is not

- **Shared code:**
  - `internal/domain/identity` (login flows, sessions, OIDC);
  - `internal/transport/websession` (redirect handlers, cookie, RPC guard).
- **Kept separate:** the IdP realm and client, the database schema and its single granted role, the store package, the cookie, the app origin, the proto package and the binary.
  - admin-api links `internal/store/staffstore` and never `authstore`; customer-api links only `authstore`. `internal/archtest` enforces both, and delivery-api links neither.

## Differences from customer sign-in

| | Customer (P2.1) | Staff (P2.2) |
|---|---|---|
| IdP realm and client | `patchpilot-customer` / `patchpilot-customer-api` | `patchpilot-staff` / `patchpilot-admin-api` |
| Tables | `auth.*`, role `pp_customer_api` only | `staff.*`, role `pp_admin_api` only |
| Second factor | not required | required: the authorization request carries `acr_values`, and the ID token's `acr` must equal `OIDC_REQUIRED_ACR` or the callback answers 400 and no session is created |
| Cookie | `__Host-pp_session`, `SameSite=Lax` | `__Host-pp_staff_session`, `SameSite=Strict` |
| Login flow / idle / absolute | 10 min / 30 min / 12 h | 5 min / 15 min / 8 h (the staff realm's SSO limits) |
| RPC contract | `patchpilot.customer.v1.SessionService` | `patchpilot.admin.v1.SessionService` |
| Startup | `OIDC_REQUIRED_ACR` optional | `OIDC_REQUIRED_ACR` mandatory, so admin-api will not start without an MFA requirement |

`SameSite=Strict` has one visible effect. The first page load after the IdP redirect is a cross-site navigation, so the browser does not send the staff cookie on it. The staff dashboard reads the session through same-origin RPC calls, which do carry it.

## Local IdP: how MFA is proven

The local staff realm (`infra/docker/keycloak/patchpilot-staff-realm.json`) uses Keycloak's level-of-authentication step-up flow, `staff browser`:

- **Level 1** is the password form. **Level 2** is the OTP form.
- The realm maps ACR `pwd` to level 1 and `mfa` to level 2. The client's minimum and default ACR are `mfa`, so a password-only sign-in can't finish for this client.
- The ID token's `acr` is `mfa` only after both steps, which was observed against Keycloak 26.8.4.
- OTP codes are single use (`otpPolicyCodeReusable: false`), and brute-force protection stays on.

The seeded user `dev-staff` has a TOTP secret containing `local-dev-only`, so integration tests can sign in. The realm is local only and is never used outside `APP_ENV=development`/`test`.

**TOTP is not phishing resistant.** ADR-0003 requires WebAuthn or passkeys for staff. The production IdP is still a founder decision. Whatever it is, it must issue a distinct ACR value only for phishing-resistant sign-ins, and production admin-api must set `OIDC_REQUIRED_ACR` to that value. The local realm proves that admin-api enforces the claim; it doesn't prove which factor stands behind it in production.

## Controls and where they are tested

| Threat | Control | Test |
|---|---|---|
| Staff signs in with a password only | `acr_values` requested; ID token `acr` must equal the required value | unit: missing, `pwd`, non-string and look-alike `acr` rejected; integration: a server requiring an ACR the realm never issues refuses a real Keycloak sign-in with 400 and sets no cookie |
| admin-api deployed without an MFA requirement | `LoadStaffOIDC` refuses an empty `OIDC_REQUIRED_ACR`; the binary exits | unit; live binary check |
| Customer session used on admin-api (or the reverse) | different cookie names, different schemas and stores, so a token from one surface is not found by the other | integration: each surface's token is refused by the other, under its own cookie name and renamed to the other's |
| Customer app calls staff RPCs (CSRF) | exact staff `Origin`, required Connect header, `SameSite=Strict` | integration: no Origin, customer origin and foreign origin refused |
| Cross-role DB access | `staff` schema usage and table grants only for `pp_admin_api`; column-level `UPDATE` only | integration: customer, delivery and worker roles can't read `staff.*`; admin role can't delete sessions or rewrite identities |
| Long-lived staff sessions | 15 min idle / 8 h absolute, database clock | integration reads the stored expiry limits |
| Replay, state, PKCE, nonce, open redirect, token storage | same code as P2.1 | P2.1 tests plus the staff end-to-end test |

## Not in this slice

- **Later P2 slices:**
  - staff roles and the audited first staff-admin procedure (ADR-0003 item 6, P2.3);
  - rate limits and audit events for staff login and logout (P2.4);
  - the staff dashboard sign-in screen (P2.5).
- **P9:** step-up re-authentication for privileged staff commands (`max_age` with `acr_values`).
- **Infrastructure:** network gating of the staff ingress.
