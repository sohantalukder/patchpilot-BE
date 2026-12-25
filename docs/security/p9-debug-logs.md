# P9.10 security note: debug logs and crash logs

Scope: ADR-0022, migration 00018, `internal/platform/opslog`, the HTTP capture middleware and recoverer, River's panic handler, `POST /v1/client-errors`, `admin.v1.Debug`.

## Threats and controls

- **Secrets in logs.** Headers are kept only from an allowlist (never Cookie, Set-Cookie, Authorization, Paddle-Signature). JSON bodies are walked: scalar values under secret-sounding keys are masked; objects under them are walked into. Token, Paddle key, PEM and JWT shapes are masked anywhere, including query strings, log messages, error attributes and web error reports. Gzip bodies are inflated before redaction; anything binary is kept as its size only.
- **Personal data at rest.** Bodies hold emails and names. Only security and operations staff read them, each read is audited in `staff.audit_events`, and the worker deletes request and app logs after 14 days, crashes after 90.
- **Runtime roles reading logs.** customer-api, delivery-api and the worker may only insert (the worker may also delete for retention); only admin-api selects.
- **Capture hurting availability.** Records go through a bounded queue to a background batch writer; a full queue drops and counts records instead of blocking; capture is skipped for health probes and docs.
- **Abuse of the report endpoint.** No sign-in, so: Origin must be the app's own when present, 32 KiB cap, unknown fields refused, 30 reports a minute per client address, query strings stripped from URLs.

## Evidence (2026-12-25)

- Unit: `internal/platform/opslog` (redaction, nested objects, truncation, binary, query, fingerprint; sink batching, drop-without-block, flush on stop, nil sink; slog tee) and `internal/transport/clienterrors` (origin, size, fields, enums, masking), with `-race`.
- `make integration` (whole suite, every customer, staff and delivery test server now capturing): new `TestRequestsLogsAndCrashesAreKeptRedacted`.

## Limits

- Postgres carries the log volume; heavy production traffic may need partitioned tables or a separate database.
- A body over 64 KiB is cut; a cut JSON body is masked by value only.
