# Local Keycloak realms (development only)

Two realms with separate issuers, clients and users, as ADR-0003 requires: `patchpilot-customer` and `patchpilot-staff`. Compose imports them on every start and keeps no Keycloak data volume, so edits here take effect on `make down dev`.

| Realm | Client | Redirect URI | Dev user / password |
|---|---|---|---|
| `patchpilot-customer` | `patchpilot-customer-api` | `http://127.0.0.1:3000/api/v1/auth/callback` | `dev-customer` / `dev-customer-local-dev-only` |
| `patchpilot-staff` | `patchpilot-admin-api` | `http://127.0.0.1:3001/api/v1/auth/callback` | `dev-staff` / `dev-staff-local-dev-only`, plus a one-time code from `make dev-staff-otp` (seeded HMAC-SHA256 TOTP) |

Both clients are confidential, require PKCE S256, allow only the authorization code flow (no password grant, no implicit flow), and accept exactly one redirect URI. Brute-force protection is on. Staff sessions are shorter (15 min idle, 8 h max).

Every secret and password here contains `local-dev-only`; the Go config refuses such values outside development and test. Production uses a separately provisioned IdP (decision pending, ADR-0003) with no seeded users. Keycloak admin console: http://127.0.0.1:58080 (admin / `keycloak-admin-local-dev-only`).
