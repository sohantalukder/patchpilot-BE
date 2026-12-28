# Contact requests: security note

ADR-0033. A public, unauthenticated form that stores personal data and makes PatchPilot send email. Migration 00040.

## Threats and controls

- **Spam and flooding.** Five requests an hour per client address, three a day per email address, 16 KiB bodies, strict JSON, a honeypot field. Nothing reaches staff until the sender opens a link sent to the address, and unconfirmed rows are deleted after 72 hours. The limiter fails closed (`503`).
- **Using PatchPilot to mail someone else.** The confirmation email is the only mail an anonymous caller can trigger. It goes to the address typed, at most three times a day per address, and carries no form text except the sender's name, HTML-escaped. The subject is fixed text.
- **Finding out who has written to us.** Accepted, over-the-email-limit and honeypot requests all answer the same `202` with the same body.
- **Cross-site form posts.** A browser request with an `Origin` other than the public site is refused (`403`). The site's own route forwards the browser's `Origin`.
- **Guessing or replaying a confirmation link.** 256-bit random tokens, only the SHA-256 stored, 30 minutes, single use: the confirm function clears the hash in the same `UPDATE` that checks it. Every failure redirects to the same expired page.
- **Token in job arguments or logs.** The worker creates the token at send time, so no River job, log line or API response ever holds it. The confirm URL's query string is redacted in the request log by the existing `token` rule.
- **Customer-api reading the inbox.** customer-api has `INSERT` on listed columns of `contact_requests` only, under a policy that forces `state = 'pending'` and no token. It has no `SELECT`, `UPDATE` or `DELETE`, and nothing on `contact_replies`. Confirming goes through `contact_confirm(bytea)`.
- **Staff without the support role reading requests.** The API refuses and audits it, and the database answers no rows: admin-api's read policy calls `staff_is_support()` and also hides `pending` rows.
- **admin-api writing outside its functions.** No `INSERT`, `UPDATE` or `DELETE` on either table. Mark read, reply and close are `SECURITY DEFINER` functions that re-check the support role and write `staff.audit_events` in the same statement. The reply function queues exactly one job kind, `contact_reply_email`, with the reply's ID; admin-api has no grant on River's tables.
- **Header injection in mail.** Recipients are parsed with `net/mail` and refused if they contain a line break; `CONTACT_REPLY_TO` is parsed at start-up; subjects are fixed text.
- **Client addresses.** Stored only as HMAC-SHA256 under `CONTACT_IP_HASH_KEY`, never shown to staff, cleared after 30 days. Valkey keys are hashed too.
- **Personal data in logs.** Emails, names and messages are not written to service logs, and the request log records only the size of a `POST /v1/contact` body. Mail server errors keep the reply code, not the text, which can quote the address.

## Evidence

See `docs/PROGRESS.md` once recorded. Integration tests: `tests/integration/contact_test.go` (`TestContact*`).

## Limits

- No CAPTCHA. If the limits and the honeypot are not enough, the next step is a proof-of-work or a third-party challenge, which needs a founder decision.
- Rate limits are per client address as the edge reports it; many addresses (a botnet) can still send 3 confirmation emails a day to each target address.
- The confirmation link goes to customer-api's public host (`api.`), which then redirects to the site.
- Follow-up mail from the person goes to `CONTACT_REPLY_TO` (or `MAIL_FROM` when unset), outside PatchPilot.
- The 202 answer from `POST /v1/contact` is still stored in the request log; it holds no personal data.
