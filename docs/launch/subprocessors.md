# Subprocessors (draft)

DRAFT for legal review. Not legal advice. Not in force.

Last checked: 2026-12-28. The list comes from the egress allowlist (`infra/deploy/egress-allowlist.txt`), `infra/deploy/production.env.example` and the ADRs named below. No production account exists for any of them yet. Contract terms, data processing agreements and data locations are TBD for every row.

## Chosen

| Provider | What it does for PatchPilot | Data it receives | Status | Source |
|---|---|---|---|---|
| Paddle | Merchant of record: checkout, subscriptions, invoices, tax, customer billing portal | Billing contact and payment details entered on Paddle's own pages (PatchPilot never handles card numbers); the organization ID in `custom_data`; plan and price IDs | Sandbox only. Seller eligibility and payouts for a Bangladesh-based business not confirmed (risk R6) | ADR-0007, ADR-0019 |
| Resend | Sends email over SMTPS: sign-in codes and alert emails | Recipient email address, organization name, the email body (code, or alert event with app and deployment details) | Founder's choice 2026-12-26. No account, API key or verified sending domain yet | ADR-0026 amendment, ADR-0003 3b |

## Chosen per ADR, account not created

| Provider | What it does | Data it receives | Status | Source |
|---|---|---|---|---|
| Cloudflare R2 | Object storage for uploaded artifacts (update bundles, resource files) and ticket attachments | Customer-uploaded files, stored under the organization ID | No account; local development uses SeaweedFS | ADR-0006, ADR-0013 |

## Not chosen yet

| Role | Data it will receive | Status |
|---|---|---|
| Production identity provider (customer and staff realms) | Name, email, username, password or passkey, second factor | TBD. Founder decision open (ADR-0003). Local development uses Keycloak |
| Host for the single deployment unit (database, logs, everything in `docs/security/data-classification.md`) | All data PatchPilot stores | TBD (ADR-0011). Any Ubuntu VM provider |
| Backup bucket in another account or provider | Age-encrypted database dumps; artifacts unencrypted, relying on the bucket's own encryption | TBD (ADR-0032) |
| DNS and certificate authority | Host names; no personal data | TBD. The edge (Caddy) gets certificates over ACME; the CA is not configured explicitly |
| Log store outside the application database | Logs | Not planned yet (risk R16) |

## Services that act for the customer

These are not PatchPilot's subprocessors in the usual sense: the customer chooses them and gives PatchPilot their own credentials. Listed so the privacy notice can explain them.

| Service | When PatchPilot calls it | Data sent |
|---|---|---|
| Google Play Developer API (`androidpublisher.googleapis.com`, `oauth2.googleapis.com`) | Only when a customer saves a Play service account key in the console: status syncs and approved rollout actions from the worker | The customer's key (to get a token), package name, track and release details |
| App Store Connect API (`api.appstoreconnect.apple.com`) | Same, with an App Store Connect key | The customer's key (as a signed JWT), app and build identifiers |
| Customer webhook endpoints | When a customer adds one | Signed alert events for that organization |

The CLI uploads builds to Google and Apple directly from the customer's machine or CI. PatchPilot never receives the .aab or .ipa (ADR-0031).

## Not used

No analytics, advertising, session replay or error tracking service is used. Logs and crashes stay in PatchPilot's own database (ADR-0022). The public site loads no third-party scripts (Content-Security-Policy in `src/config/next.js` of patchpilot-FE).
