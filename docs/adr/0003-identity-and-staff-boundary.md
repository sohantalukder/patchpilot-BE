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

## Open decision (founder)

Production IdP. Candidates to compare in P2 on cost, data residency, passkey support, separate-tenant support and device flow: a managed service (Auth0, WorkOS, Zitadel Cloud, Clerk, AWS Cognito) or self-hosted Keycloak (no license cost, but we then run and patch an identity system). No account is created until approved.

## Consequences

- Keycloak locally and a different managed IdP in production means discovery-driven code only; no vendor-specific APIs in the auth path.
- Opaque server sessions need a database lookup per request; acceptable at expected volume and it gives instant revocation.
