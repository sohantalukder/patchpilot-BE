# ADR-0033: Contact requests from people without an account

Status: Accepted (founder decision, 2026-12-28: verified form and a staff inbox with email replies)
Date: 2026-12-28

## Context

Support tickets (ADR-0023) need a signed-in member of an organization. People who are not customers yet (a sales question, a security report, someone locked out of sign-up) had no way to reach PatchPilot except an email address, if one was published. A public form invites spam and abuse: it costs nothing to submit, and anything it stores is personal data from someone who never agreed to our terms.

## Decision

1. **A form on the public site, verified by email.** `POST /v1/contact` on customer-api takes a name, an email address, a topic (`sales`, `support`, `security` or `other`) and a message of up to 5,000 characters. It stores a `pending` request and the worker emails a confirmation link. Staff never see a request until the link is opened. An unconfirmed request is deleted after 72 hours.
2. **Same answer every time.** A request that is accepted, that trips the per-address limit, or that fills the honeypot field gets the same `202` and the same body, so the form never says whether an address has written before. Only a malformed request (`400`), another origin (`403`), the per-client limit (`429`) and a switched-off feature (`503`) answer differently.
3. **Abuse limits.** Five requests an hour per client address and three a day per email address (keyed by the address's SHA-256), both in Valkey through `ratelimit.Rule`, failing closed. Bodies are capped at 16 KiB and decoded strictly (unknown fields refused). A browser request must carry the public site's origin; server-side callers (the site's own route) send none. A hidden `website` field must stay empty.
4. **The confirmation token.** The worker creates it when it sends the email, so the token never sits in a job's arguments: 32 random bytes, base64url in the link, only the SHA-256 stored, valid for 30 minutes and once. `GET /v1/contact/confirm?token=` calls a `SECURITY DEFINER` function that checks the hash, the expiry and the `pending` state and clears the hash in one statement, then redirects (`303`) to the site's `/contact/confirmed`, or to `/contact/confirmed?status=expired` for any token that doesn't work. A retried email gets a new token and the old link stops working.
5. **Not tenant data.** `contact_requests` and `contact_replies` have no organization. Both have forced row-level security and column grants per role:
   - customer-api may insert `pending` rows (its own `id`, the form fields and the client address hash) and confirm through `contact_confirm(token_hash)`. It cannot read a row back.
   - admin-api reads confirmed requests and their replies only while the staff identity in `app.staff_id` holds the support role (`staff_is_support()`, ADR-0023). It never reads the token hash or the address hash. It writes only through three `SECURITY DEFINER` functions (mark read, reply, close), each of which re-checks the support role and writes the `staff.audit_events` row in the same statement.
   - the worker reads what its emails need, sets the token, marks replies sent and runs retention.
6. **Staff inbox.** `admin.v1.ContactRequests`: `ListContactRequests` (newest first, cursor pages, state filter, search on email and name), `GetContactRequest` (marks it read), `ReplyContactRequest` and `CloseContactRequest`. A reply sets the request to `answered`; closing ends it. A closed request takes no more replies.
7. **Replies by email.** The reply function also queues a `contact_reply_email` River job for the reply's ID, by inserting that one job kind directly into `river.river_job`. admin-api holds no grant on River's tables, so it cannot queue any other job. The worker sends the reply text from `MAIL_FROM`, with `Reply-To` set to `CONTACT_REPLY_TO` when configured, and records `sent_at`. River retries a failed send up to five times. The person's answer comes back to that mailbox, not into PatchPilot.
8. **Client addresses.** The client address is stored as HMAC-SHA256 under `CONTACT_IP_HASH_KEY` (32 bytes or more), so staff can't read it and nobody can reverse it without the key. The worker clears it after 30 days.
9. **Retention.** A daily `contact_retention` job deletes pending requests 72 hours after they were sent, closed requests (with their replies) 12 months after they were closed, and clears address hashes after 30 days. Open and answered requests stay until a staff member closes them.
10. **Configuration.** customer-api needs `PUBLIC_SITE_ORIGIN`, `CONTACT_IP_HASH_KEY` and a working `SMTP_URL`/`MAIL_FROM`; the worker needs `SMTP_URL`, `MAIL_FROM` and `CONTACT_CONFIRM_URL` (customer-api's public `/v1/contact/confirm`), and optionally `CONTACT_REPLY_TO`. When customer-api lacks any of these, `POST /v1/contact` answers `503 unavailable` and stores nothing. When the worker lacks them, it registers neither email job, so nothing is sent; the retention job runs either way.
11. **Logging.** Emails, names and message text are never logged (the ADR-0023 rule). The request log keeps the size of a `POST /v1/contact` body but not the body, and the confirm link's `token` is redacted from its query string (ADR-0022). Rate-limit refusals log the rule name only.

## Consequences

- Anyone can make PatchPilot send one confirmation email to any address, at most three a day per address and five an hour per client. The email holds no text from the form except the name the sender typed.
- Staff answer from the console, and follow-ups arrive in the support mailbox, outside PatchPilot. There is no thread of the person's replies in the console.
- The reply function depends on River's `river_job` columns; a River upgrade that changes them must update the function.
- Without SMTP the form is off on purpose: storing requests nobody can confirm would only collect data.

## Tests

Integration (`tests/integration/contact_test.go`): accepted request stored as pending with a hashed address; honeypot stores nothing; the per-client and per-address limits; confirmation once, then the replayed link and an expired link go to the expired page; staff without the support role are refused, audited and read no rows directly; customer-api cannot read rows back; pending requests are hidden from staff; a reply queues the job and Mailpit receives it; retention deletes what it should. Unit tests for the handler (origin, size, strict JSON, validation, 503) and for both email templates.
