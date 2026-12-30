# ADR-0007: Billing, usage metering and telemetry privacy

Status: Accepted 2026-12-23 (P0 gate). Payment provider needs founder decision before P8.
Date: 2026-12-23

## Decision

1. Billing goes through a small provider adapter (checkout, portal, get subscription and invoice, verify webhook, reconcile). Paddle is the first candidate in sandbox only. Paddle's API country list includes Bangladesh as a country it sells to; that says nothing about seller onboarding or payouts for a Bangladesh-based business, which must be confirmed with Paddle before P8. The backend never handles card numbers or CVV.
2. Webhooks: verify the signature over the raw body with the provider's SDK, enforce a timestamp tolerance, store the provider event ID with a unique constraint, process asynchronously and idempotently, reconcile out-of-order events against the provider API. Browser checkout success is never trusted.
3. Entitlements come from verified provider state plus versioned immutable plans. Plan edits create a new version; existing subscriptions keep their terms.
4. Metered unit: one healthy activation per unique `(org, app, installation, update)` for the lifetime of that update, enforced by a unique key in `usage_ledger`. Retries, checks and failed activations are never billed. Counts are installations, not people (reinstall changes the ID).
5. A lapsed subscription stops new non-critical publishing after a grace period. It never disables valid content already on devices, verification, offline fallback or emergency rollback.
6. Telemetry privacy: installation ID is random and app-scoped, generated on device. No IMEI, advertising ID, cross-customer device fingerprint, account identifiers, credentials, OTPs or user payloads. Stack traces are scrubbed on device and on server. Events are untrusted input, bounded (initial hypothesis: 100 events and 64 KiB per batch), deduplicated by event UUID, with server receive time as the stored time. Retention follows the plan's tier (7 to 365 days) with a deletion job.
7. No compliance claim (GDPR, SOC 2, ISO 27001) follows from these controls.

## Amendment 2026-12-28: app monitoring (ADR-0036)

Point 6 still describes device events. Monitoring records (ADR-0036) are a separate class: they may hold text the customer's app logged, a user ID the app set, device details and, as per-app options, the client address, a place and screen pictures. Scrubbing on device and server stays. The founder approved this on 2026-12-28.

## Open decision (founder)

Payment provider and merchant-of-record arrangement given the founder's business location. Alternatives if Paddle onboarding fails: Lemon Squeezy (now part of Stripe), FastSpring, or Stripe through an eligible entity. No account is created without approval.

## Amendment 2026-12-30: country of device events (ADR-0017)

Point 6 gains one item: delivery-api derives a country code from each event batch's client address with a local file, and stores the code, never the address. Apps record it unless an owner or admin turns it off. The founder chose on by default on 2026-12-30. Processing the address at ingest is still processing personal data, so the privacy drafts name it; no compliance claim follows.
