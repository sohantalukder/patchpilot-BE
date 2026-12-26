# ADR-0003: Identity provider, sessions and the staff boundary

Status: Accepted 2026-12-23 (P0 gate). Production IdP choice needs founder decision (paid service).
Date: 2026-12-23

## Context

Customers and staff must never share a session, issuer, cookie, role table or API. Staff accounts are the highest-value target: a staff compromise must not let anyone sign content, publish patches or read customer secrets.

## Decision

1. Identity comes from an external OIDC provider using authorization code flow with PKCE, `state` and `nonce`, exact redirect URIs, and full ID token validation (issuer, audience, expiry, signature, allowed `alg`) through `github.com/coreos/go-oidc/v3`. Users are keyed by `(issuer, sub)`, never by email.
2. Two separate realms or tenants at the IdP: `customer` and `staff`, each with its own client. `customer-api` trusts only the customer issuer and audience. `admin-api` trusts only the staff issuer and audience. A token or session from one is rejected by the other, and P2 tests this both ways.
3. After login the Go API issues an opaque random session token (at least 256 bits from `crypto/rand`) in a host-only `__Host-` cookie with `Secure`, `HttpOnly`, `SameSite=Lax` for customers and `SameSite=Strict` for staff. Only a SHA-256 hash of the token is stored. Sessions rotate on login and privilege change and have idle and absolute expiry; staff limits are shorter. Customer sessions and staff sessions live in different tables (`sessions`, `staff.sessions`).
4. Every state-changing request needs CSRF protection and an `Origin` check. GET has no side effects. No bearer tokens in localStorage or URLs. P2.1 meets this for Connect RPC with an exact Origin check, the required `Connect-Protocol-Version` header and `SameSite=Lax`; a synchronizer token is added if a form-encoded endpoint is ever introduced (`docs/security/p2-1-customer-signin.md`).
5. Staff MFA must be phishing-resistant (WebAuthn/passkeys), enforced at the IdP. `admin-api` also checks the `amr`/`acr` claims and refuses staff sessions without them. Privileged staff commands need step-up re-authentication (`max_age` plus `acr_values`). P2.2 implements the `acr` check: admin-api requires `OIDC_REQUIRED_ACR`, requests it as `acr_values` and refuses any other `acr`. Locally the staff realm maps `mfa` to password plus TOTP; TOTP is not phishing resistant, so the production IdP must issue a distinct ACR only for WebAuthn/passkey sign-ins and admin-api must require that value (`docs/security/p2-2-staff-signin.md`).
6. Staff access is network-gated (identity-aware proxy or VPN) on top of the above. Staff roles: support, billing, operations, security, staff-admin. No first-user-admin bootstrap; the first staff-admin is created by an audited offline procedure documented in P2.
7. Staff cannot impersonate customers. Support access uses a support grant: customer consent, purpose, scope, expiry, approval, audit, immediate revoke.
8. CLI: device authorization or PKCE loopback login if the chosen IdP supports it; tokens in the OS keychain. CI uses workload OIDC or scoped, expiring, hashed API tokens shown once. P2.4 implements the API tokens (`ppat_` prefix, organization-bound, scoped, 1–365 days, SHA-256 only, revocable); workload OIDC is not implemented yet (`docs/security/p2-4-tokens-audit-limits.md`).
9. Local development uses a Keycloak container with two realms (customer, staff), pinned in P1. It runs only in the local compose profile and its seeded users are rejected by a startup check outside `APP_ENV=development`.

## Amendment 2026-12-26: a staff-admin holds every role

Founder decision: a staff-admin should see and do everything in the staff console. A staff-admin therefore holds all five roles as real grants, not as a bypass in the permission checks:

- Granting staff-admin through admin-api also grants support, billing, operations and security in the same transaction. Each new grant is a `staff_role.grant` audit event.
- Migration 00025 backfills the admins that already exist (`request_id` `migration-00025`), and the first-admin script (`docs/ops/staff-bootstrap.sql`) grants all five.
- Every page and action still checks for its own role. Another staff-admin can revoke any single role, and nobody can change their own roles.

The cost is weaker separation of duties: one staff-admin session can now reach support tickets, request logs and crashes, holds and finance. Staff MFA and step-up re-authentication (item 5) and the staff audit log are what limit that risk.

## Amendment 2026-12-26 (P12): session control and customer MFA for risky actions

From the P12 ASVS review (`docs/security/asvs-checklist.md`):

1. **Ending sessions.** A person can end all their own sessions (Sign out everywhere, both dashboards). A staff-admin can end another staff member's sessions (`admin.v1.Staff/EndStaffSessions`, step-up, audited, never on oneself). customer-api accepts OIDC Back-Channel Logout 1.0 at `POST /v1/auth/backchannel-logout`, so disabling a customer at the IdP ends their PatchPilot sessions at once. admin-api has no public route, so staff offboarding uses the staff kill switch plus role removal.
2. **Sign-in is bound to the browser.** The login state is also put in a short-lived, host-only, SameSite=Lax cookie (`<session cookie>_login`), and the callback is refused unless they match. A new sign-in or step-up ends the session the browser already held.
3. **Customer two-factor, and required for risky actions** (founder decisions). A customer turns two-factor on in Settings, Security: the console starts a sign-in with `twoFactorSetup=true`, which asks the IdP for the step-up ACR (`OIDC_STEPUP_ACR`, locally `mfa`). The IdP reuses the live sign-in, asks only for a code, and runs its own authenticator setup first when the person has none, so the returned ID token already proves the new factor (`acr`). An IdP that needs its own parameter for setup gets it from `OIDC_2FA_SETUP_PARAMS`. Turning it on asks for no password again (founder decision 2026-12-26): someone at an unlocked, signed-in browser could add their own authenticator. That is a recorded deviation from ASVS V7.5.1, accepted because the console session is short and every other sensitive change still needs a fresh sign-in. PatchPilot stores no factor secret. Each sign-in records whether it proved a second factor, from the ID token `amr` (RFC 8176: `otp`, `mfa`, `hwk`, `swk`, `sc`, `fpt`, `face`) or an `acr` equal to the optional `OIDC_STEPUP_ACR`. Settings shows that as On or Off, "as of your last sign-in"; changing or removing the factor happens on the IdP's page (`OIDC_ACCOUNT_SECURITY_URL`). With `OIDC_STEPUP_REQUIRE_2FA=true`, a session records its `auth_time` only when its sign-in proved a second factor. Every step-up check (approving deployments and store actions, support grants, exports) needs a recent `auth_time`, so all of them need two-factor; the console then offers "Turn it on" in place of "sign in again". Ordinary sign-in still follows the IdP's policy. customer-api refuses to start without `OIDC_STEPUP_REQUIRE_2FA=true` outside development and test.
3a. **Account details stay at the IdP** (founder request 2026-12-26). Settings, Account shows the name, username (`preferred_username`, migration 00029) and verified email from the latest sign-in, and Edit profile, Change email and Change password start a sign-in with `account=profile|email|password`, which adds the IdP's own parameters (`OIDC_PROFILE_PARAMS`, `OIDC_EMAIL_PARAMS`, `OIDC_PASSWORD_PARAMS`; locally Keycloak `kc_action=UPDATE_PROFILE`, `UPDATE_EMAIL`, `UPDATE_PASSWORD`). PatchPilot never handles a password. A new email is used only after the IdP confirms it by email (only verified emails are kept). Forgot password is on the IdP's sign-in page. The IdP may ask for the current password before a password change, which ASVS V6.2.3 expects. Locally, Keycloak sends mail to Mailpit with a PatchPilot email theme.
3b. **A second step on every customer sign-in** (founder decision 2026-12-26). A sign-in that proved a second factor at the IdP (authenticator app: `amr` or the step-up `acr`) goes straight in. Any other sign-in becomes a pending sign-in (`auth.pending_logins`, migration 00030, 15 minutes) and PatchPilot emails a 6-digit code to the verified address. The session is created only when the code is entered at `/sign-in/verify`. Codes come from `crypto/rand`, expire in 10 minutes and are stored only as SHA-256 bound to the pending sign-in's 256-bit token. Five wrong codes end the attempt; up to three resends, 30 seconds apart. The pending cookie is host-only and the verify and resend calls require the app's Origin. Sends, failures and successes are audited. Mail goes over SMTP with TLS (`SMTP_URL`, `MAIL_FROM`), through the egress proxy on port 465 in the deploy unit. customer-api refuses to start without `EMAIL_CODE_REQUIRED=true` and a mail server outside development and test. A session confirmed by email code counts as two-factor for step-up actions. Staff already need IdP MFA on every sign-in and are unchanged. This makes PatchPilot own one authentication step, a deliberate change from "the IdP owns factors", chosen so the rule holds with any production IdP.
3c. **Sign-up.** The sign-in card offers Create an account, a sign-in with OIDC `prompt=create` that opens the IdP's registration form. The IdP verifies the email before the account can sign in; the first sign-in then gets an emailed code like any other.
4. **Algorithms are pinned.** ID tokens and logout tokens are accepted only with RS256, PS256 or ES256.
5. **Concurrent sessions.** There is no cap on how many sessions one person holds; each is listed in the database and can be ended singly, all at once or from the IdP. Session lifetimes stay as above (customer 30 min idle, 12 h absolute; staff 15 min, 8 h), which matches NIST SP 800-63B AAL2 re-authentication (12 h, 30 min idle) for customers and is shorter for staff.

### Production IdP acceptance criteria

The production IdP owns passwords, factors and recovery, so it must provide:

- Passwords: at least 8 characters (15 recommended), up to at least 64, no composition rules and no forced rotation, checked against a breached-password list and a context list (PatchPilot, patchpilot, product and role names), paste allowed, no truncation.
- Brute force: temporary lockout or throttling per account and per address, never a permanent lockout that lets anyone lock a user out.
- MFA: TOTP or passkeys for customers that the person can set up from an authorization request (setup parameters) and that is reported in the ID token `amr`; phishing-resistant passkeys for staff with their own `acr`. No SMS or voice codes for staff.
- Recovery: password reset that never bypasses MFA; MFA loss handled by identity proofing at the level used at enrolment, never by secret questions.
- Sessions: an IdP session no longer than PatchPilot's absolute session, OIDC Back-Channel Logout for the customer client, RP-initiated logout support.
- Protocol: authorization code with PKCE S256 only, exact redirect URIs, authorization codes valid at most 1 minute and single use, signed ID tokens (RS256, PS256 or ES256), separate tenants or realms for customers and staff, consent skipped for these first-party clients.

## Open decision (founder)

Production IdP. Candidates to compare in P2 on cost, data residency, passkey support, separate-tenant support and device flow: a managed service (Auth0, WorkOS, Zitadel Cloud, Clerk, AWS Cognito) or self-hosted Keycloak (no license cost, but we then run and patch an identity system). No account is created until approved.

## Consequences

- Keycloak locally and a different managed IdP in production means discovery-driven code only; no vendor-specific APIs in the auth path.
- Opaque server sessions need a database lookup per request; acceptable at expected volume and it gives instant revocation.
