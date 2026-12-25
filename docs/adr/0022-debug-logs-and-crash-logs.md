# ADR-0022: Debug logs and crash logs (P9.10)

Status: Proposed 2026-12-25, for the P9 gate review.
Date: 2026-12-25

## Context

The founder wants every log line, every API request and response, and every crash from PatchPilot's own services and web apps kept for later debugging (founder, 2026-12-25; stored in our own Postgres, not a third party). Until now each binary logged JSON to stdout only, the access log held method, path, status and timing, a handler panic was logged without a stack, and the web apps reported nothing.

## Decision

1. **Three tables in an `ops` schema**, not tenant tables: `ops.request_logs` (one row per HTTP request: service, request ID, method, path, redacted query, status, timing, actor, organization when known, allowlisted request headers, request and response bodies), `ops.app_logs` (every slog record at the configured level) and `ops.crashes` (server and worker panics with stacks, browser and Next server errors). Runtime roles may only `INSERT`; admin-api may also `SELECT` for staff.
2. **Capture never slows or breaks a request.** Records go to a bounded in-process queue that a background writer inserts in batches (every second or 500 rows). When the queue is full a record is dropped and counted; drops are reported on stderr. The queue is flushed on shutdown.
3. **Bodies are kept in full up to 64 KiB each** (requests are already capped at 1 MiB); longer ones are cut and flagged. Binary bodies (protobuf, uploads) are stored as `[binary N bytes]`.
4. **Redaction is not optional.** Headers are stored only from an allowlist, so `Cookie`, `Set-Cookie`, `Authorization` and `Paddle-Signature` never are. JSON bodies are walked recursively and values replaced for keys containing token, secret, password, signature, private_key, api_key, cookie, session or otp. Secret-shaped values are masked anywhere in a body or query: API tokens (`ppat_`), Paddle keys (`pdl_`), PEM blocks and JWTs. Card data never reaches PatchPilot (Paddle is the seller).
5. **`DEBUG_CAPTURE` per service:** `full` (bodies) or `metadata` (no bodies). Default `full`, except delivery-api in production, which defaults to `metadata` because device checks are the highest-volume path.
6. **Crashes:** the HTTP recoverer stores the panic with its stack; River's panic handler does the same for jobs (River still retries). The web apps report window errors, unhandled rejections, error-boundary catches and Next server render errors to `POST /v1/client-errors` on their own origin (customer and staff through their `/api` proxy; the public site through a small server-side route that forwards to customer-api). That endpoint needs no sign-in, checks the Origin, is rate limited and caps a report at 32 KiB.
7. **Staff read them**: security and operations, in the staff console (Logs, Crashes); each read is audited.
8. **Retention:** a worker job deletes request and app logs after 14 days and crashes after 90.

## Consequences

- Developers can follow one request ID from a customer's error message through the request, its body, its log lines and any crash.
- The tables hold personal data (emails in bodies, IP-free). Access is limited to two staff roles, audited, and kept 14 days.
- Postgres carries the write load. If volume grows, the writer moves to a separate database or partitioned tables without changing callers.
