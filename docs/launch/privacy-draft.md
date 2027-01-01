# Privacy notice (draft)

DRAFT for legal review. Not legal advice. Not in force.

Last checked: 2026-12-28; the app monitoring section added 2027-01-02. Written from the code, the migrations and ADR-0007, ADR-0017, ADR-0019, ADR-0022, ADR-0036 and its amendments, and `docs/security/data-classification.md`. A lawyer has to decide the legal basis for each use, the controller and processor roles, the operator's legal entity and address, the governing law and the rights section. Those parts are TBD.

PatchPilot is a working name and not a cleared trademark (risk R10). The operator's legal name: TBD.

## Who this covers

1. People who use the PatchPilot console, CLI or API: customer organization members, and PatchPilot staff.
2. People who use an app built with a PatchPilot SDK. PatchPilot processes their device data for the customer who built the app. The customer decides whether telemetry is on.
3. Visitors to the public website.

## What we collect from console and CLI users

| Data | Where it comes from | Used for |
|---|---|---|
| Sign-in identity: issuer and subject ID, email, name, username | The identity provider, at each sign-in | Signing in, showing who did what, sending sign-in codes and chosen alert emails |
| Sessions: a hash of the session token, start and expiry | Created at sign-in | Keeping you signed in; ending sessions |
| Sign-in and audit events: who acted, what, when, and the outcome, as IDs | Your actions | Security and the organization's activity log |
| Organization data: name, members and roles, invitations, apps, releases, updates, deployments, data schemas and revisions, webhook URLs, store connection status | What you enter or upload | Running the service |
| Uploaded files: update bundles, resource files, ticket attachments | What you upload | Delivering updates and data to your apps; support |
| Public keys and signatures | Your CLI | Devices verify updates against them. Private signing keys stay with you |
| API tokens, webhook secrets, store credentials | Created by you or the server | Stored as a hash (tokens) or encrypted (webhook secrets, store keys); never shown again |
| Billing: plan, subscription status, Paddle IDs, invoice totals and the Paddle webhook messages | Paddle | Plans and limits. Card details stay with Paddle |
| Support tickets and their attachments | What you send | Support |
| Request logs: method, path, status, timing, request and response bodies up to 64 KiB with secrets removed, user agent, and the `X-Forwarded-For` header, which holds your IP address | Each request to the customer and staff APIs | Debugging and security. Kept 14 days |
| Crash reports and browser error reports | Our services and web apps | Debugging. Kept 90 days |

ADR-0022 describes the request logs as IP-free, but the header allowlist in `internal/platform/opslog/redact.go` keeps `X-Forwarded-For`. This draft follows the code. Either the notice keeps this row, or the header is dropped from the allowlist before launch.

## What the SDKs send from app users' devices

All SDKs send an update or data check to PatchPilot: the app, platform, runtime and channel, a random app-scoped installation ID made on the device, and the highest generation and root version the device accepted. The delivery API uses the client address only for rate limits, as a hash in a counter that expires within minutes, and does not write it to the database.

Only the React Native OTA SDK sends usage events, and only when the customer turns telemetry on at build time and the app has not turned it off. Each event has a random ID, a type (session start, update downloaded, failed with a short code, started, healthy or set aside), a time and the update ID. Each batch adds the app IDs, platform, runtime, channel and installation ID, and from SDK 0.2.0 the OS version cut to major.minor and the SDK version.

When an event batch arrives, the delivery API looks its client address up in a local country file (DB-IP Country Lite) and stores only the two-letter country code with the events, unless the customer turned this off for the app. The address itself is not stored. Customers who leave it on declare approximate location in their store privacy labels.

The update and data SDKs never send a device model, advertising ID, IMEI, IP address in the payload, account identifiers, user content, logs or stack traces (ADR-0007 §6, ADR-0017). The installation ID changes when the app is reinstalled. The monitor SDKs are different: see the next section.

Customers can delete one installation's events from the console.

## What the monitor SDKs send from app users' devices

App monitoring (ADR-0036, `docs/spec/monitor-v1.md`) is a separate set of SDKs a customer adds to collect logs, errors, crashes and performance data from their own app. Here the customer decides what is collected and PatchPilot stores it for them; a lawyer has to settle the controller and processor roles, and whether this notice or a DPA covers it.

- Nothing is sent until the app sets the user's consent to granted, and monitoring is off for an app until the customer turns it on. Records waiting for consent stay on the device for up to 7 days.
- Sent when on: the app's log lines and their attributes; errors with stack traces, the steps before them (screens, taps with a label the app chose, HTTP method, host, path and status, lifecycle), device details (OS version, manufacturer, model, architecture, locale, time zone, screen, memory, thermal state), app state and the feature flags in use; session starts and ends; Android crash and ANR reports from the OS, and iOS MetricKit crash and hang reports.
- Only if the customer turns each on: traces and their timings, custom metrics, Android profiles, accessibility settings, masked screenshots and the frames before an error, masked session replays.
- User feedback: the message, and a name and email only if the user types them.
- A user ID the app sets is stored as a keyed hash per organization. The installation ID is random and app-scoped.
- Never sent: HTTP query strings, fragments, headers and bodies; typed text; the text of views. The SDKs and the server redact secrets, email addresses and card numbers in free text, and customers can add their own scrubbing rules. Redaction catches known shapes only: text an app logs in plain words is stored as logged.
- The client address is not stored. If the app's Country setting is on (the default), the server keeps the two-letter country looked up from a local file.
- Screenshots, frames, replays, source lines, user ID hashes and feedback contact details are shown only to the customer's owners, admins and developers, and each view is audited. PatchPilot staff and MCP agents have no access.
- The app can delete an installation's data (`deleteData()`), and customers can do it from the console.

Kept as listed in `retention.md`. Monitoring data is not in the backups or the organization export.

## Website visitors

The public site sets no cookies of its own, loads no third-party scripts and has no analytics. If the browser hits a script error, the site sends the error message, stack, page URL, release and user agent to PatchPilot's logs (kept 90 days).

## Who else receives data

See `subprocessors.md`. In short: Paddle for payments, Resend for email, an object storage provider for files, and an identity provider and a host that are not chosen yet.

## How long we keep it

See `retention.md`.

## Your choices and rights

TBD by legal review. What exists in the product today: edit your name, username, email and password through the identity provider; sign out everywhere; leave or be removed from an organization; owners can export an organization's data. Account deletion and organization deletion are not built.

## Security

Data is encrypted in transit on public connections. Secrets are hashed or encrypted as described in `docs/security/data-classification.md`. Disk encryption at rest depends on the host, which is not chosen yet. An independent penetration test has not been done yet. Report a vulnerability: `security-disclosure.md`.

## Contact

Privacy contact: TBD (privacy@<domain>, domain not chosen).
