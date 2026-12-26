# Local Keycloak realms (development only)

Two realms with separate issuers, clients and users, as ADR-0003 requires: `patchpilot-customer` and `patchpilot-staff`. Compose imports them on every start and keeps no Keycloak data volume, so edits here take effect on `make down dev`.

| Realm | Client | Redirect URI | Dev user / password |
|---|---|---|---|
| `patchpilot-customer` | `patchpilot-customer-api` | `http://127.0.0.1:3000/api/v1/auth/callback` | `dev-customer` / `dev-customer-local-dev-only` (no two-factor), and `dev-customer-2fa` / `dev-customer-2fa-local-dev-only` with an authenticator (seeded HMAC-SHA1 TOTP, secret `patchpilot-customer-totp-local-dev-only`) |
| `patchpilot-staff` | `patchpilot-admin-api` | `http://127.0.0.1:3001/api/v1/auth/callback` | `dev-staff` / `dev-staff-local-dev-only`, plus a one-time code from `make dev-staff-otp` (seeded HMAC-SHA256 TOTP) |

The customer realm asks for a one-time code only from people who have set up an authenticator, and its client puts the factors used in the ID token `amr` (`pwd`, `otp`). Settings, Security, Turn on in the console signs in with `kc_action=CONFIGURE_TOTP`, which shows Keycloak's authenticator setup (SHA-1, so phone apps work). `make run-customer STEPUP_2FA=true` makes approvals need two-factor, as in production.

Account changes: Settings, Account opens Keycloak's own forms (`kc_action=UPDATE_PROFILE`, `UPDATE_EMAIL` with the `update-email` feature, `UPDATE_PASSWORD`). Forgot password is on the sign-in page. Keycloak's mail (password reset, email confirmation) goes to Mailpit, a local mail catcher started by `make dev`: read it at http://127.0.0.1:58025. Emails use the `patchpilot` email theme (`../keycloak-themes/patchpilot/email`); reset links last 30 minutes.

Both clients are confidential, require PKCE S256, allow only the authorization code flow (no password grant, no implicit flow), and accept exactly one redirect URI. Brute-force protection is on. Staff sessions are shorter (15 min idle, 8 h max).

Every secret and password here contains `local-dev-only`; the Go config refuses such values outside development and test. Production uses a separately provisioned IdP (decision pending, ADR-0003) with no seeded users. Keycloak admin console: http://127.0.0.1:58080 (admin / `keycloak-admin-local-dev-only`).

## Login theme

Both realms use a PatchPilot login theme from `../keycloak-themes` (mounted read-only into the container): `patchpilot` for customers and `patchpilot-staff`, which adds a teal "Staff only" marker. It keeps Keycloak's `keycloak.v2` templates and only restyles them. `start-dev` doesn't cache themes, so CSS edits show on reload, while realm changes still need `make down dev`. The theme exists for local development only; production uses its own IdP.

The dev users have fixed IDs in the realm files, so the OIDC subject stays the same across restarts and the API keeps recognising the same person (and their organizations and staff roles). Without a fixed ID, every re-import would create a new identity.
