# P9.6 security note: signed outbound webhook alerts

Scope: ADR-0026, migration 00021, `internal/domain/webhooks`, `customer.v1.Webhooks`, the worker's `webhook_dispatch` and `webhook_retention` jobs, quota alerts after rollups, `WEBHOOK_SECRET_KEY`, `WEBHOOK_PROXY_URL`, the customer Settings Webhooks section and the public `/docs/webhooks` page.

## Threats and controls

- **SSRF: a customer points an endpoint at our network or a cloud metadata service.** The URL must be `https` on port 443 with a public host. IP literals in any non-public range are refused on create and before each send, including IPv4-mapped IPv6, NAT64, 6to4 and Teredo forms. Host names ending in a number (decimal, hex, octal and short dotted addresses some resolvers accept) and internal suffixes are refused. In the deployed unit the worker sends only through the proxy's webhook port, which resolves the name itself and refuses private ranges (ADR-0024). Without the proxy, the dialer checks the resolved address at connect time, so DNS rebinding after the URL check is refused too. Redirects are never followed, so a public endpoint can't bounce the worker to an internal one.
- **A response used to read internal data or exhaust the worker.** One attempt has a 10-second timeout, 16 KiB of response headers at most, and only the first 256 bytes of the body are read and kept; the rest is never read. Twenty deliveries are sent at a time on their own queue with one dispatcher.
- **Forged or replayed alerts reach a customer.** Each request carries an HMAC-SHA256 over the timestamp and body with the endpoint's own secret. The docs tell receivers to compare in constant time, refuse timestamps more than 5 minutes off, and deduplicate on the event ID.
- **Secrets leak from the database or logs.** Secrets are generated server-side, shown once, and stored sealed with AES-256-GCM under a key derived from `WEBHOOK_SECRET_KEY`, bound to the endpoint ID. The test searches the table for the secret. The create and rotate responses are not kept in `ops.request_logs`, and the log redaction masks `ppwh_` values anywhere. The list returns an 11-character hint only.
- **Another tenant's endpoints or deliveries.** Every RPC goes through the member gate with the new `webhooks.manage` (owners, admins); tables have forced RLS by `org_id`. Another organization's endpoint or delivery is NotFound for create, rotate, delete, deliveries, test and redeliver. The worker reads across tenants only through narrow policies: SELECT on endpoint URL and sealed secret, SELECT on events, the delivery state columns.
- **Webhooks used to learn things the receiver shouldn't.** Payloads carry IDs, app name and slug, channel, platform, update number, deployment state, guardrail settings and quota numbers of the organization that owns the endpoint. No signed documents, member names or emails, staff names or hold reasons.
- **An event lost or invented.** Deployment events are written by a trigger in the same transaction as the audit row of the change, so a committed change always has its event and a rolled-back one has none. The trigger only maps successful actions from a fixed list.
- **Loopback allowed in production by mistake.** `WEBHOOK_TEST_ALLOW_LOOPBACK` is refused at startup unless `APP_ENV=test`, and even then allows only loopback, not private ranges or other ports.

## Evidence (2026-12-25)

- Migration 00021 up, down, up (`make integration`).
- `go test ./internal/domain/webhooks ./internal/platform/config ./internal/platform/opslog` (part of `make test`): guard, client, signature, sealing, config and redaction tests.
- `make integration` (whole suite): `TestAlertWebhooks`.
- `make lint`, `make proto-lint`, `make deploy-config`.

## Limits

- No check that the customer owns the URL (no challenge request). An endpoint can be pointed at any public HTTPS server; that server receives the organization's alert payloads only.
- Delivery is at least once and unordered within a batch.
- Rotating `WEBHOOK_SECRET_KEY` has no re-seal tool; changing it breaks every endpoint until its secret is rotated.
- The proxy and the URL check run at different times: the proxy's own DNS-cache gap (ADR-0024 limits) still applies.
- Email and Slack-formatted alerts are not built (provider decision).
- Not run against a real public receiver or through the egress proxy; the proxy's webhook port was checked in slice 8.
