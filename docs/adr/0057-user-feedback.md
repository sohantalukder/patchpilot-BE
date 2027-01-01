# ADR-0057: In-app user feedback

Status: accepted for review, 2027-01-01. Phase S11 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01.

## Decision

1. **Record.** A new record kind `feedback`: `{ "message", "name", "email", "error" }`. `message` is 1 to 4,000 characters, cleaned; `name` (at most 128) and `email` (a valid address, at most 254) are optional and only what the user typed; `error` is optional, the ID of an error record the feedback is about (a crash dialog sends the last error's). Anything else makes the record invalid. Feedback needs consent like logs do and is kept with the session's release, build, channel and platform.
2. **SDKs.** `captureFeedback(message, name, email, errorId)` and `lastErrorId()` in the Kotlin and Swift cores and the Flutter and React Native wrappers. Flutter also gets `showMonitorFeedback(context)`: a dialog with a message field and optional name and email, which sends the feedback with the last error's ID when asked to. Native apps build their own form on the calls.
3. **Storage.** `app_feedback` keeps each feedback with its installation hash, session and release, deleted with the installation's data, by the app's purge, with the app or organization, and after 90 days. An error's feedback is found through `error`, which is the error record's ID, the same ID its event keeps.
4. **Console.** A Feedback inbox lists the app's feedback newest first, open or resolved, with the message, when, release and, with `monitoring.sensitive`, the name and email; members who triage mark it resolved or open again, audited. The issue page shows the feedback sent about its events in a User feedback section.

## Options not taken

- Screenshots with feedback: the A4 screenshot path needs an error; feedback about a crash already links the error's screenshot.
- A native form in each SDK: each platform's apps have their own look; Flutter gets one because its widgets are the SDK's own surface.

## Consequences

- Names and emails are personal data the user chose to give. They are read only with `monitoring.sensitive`.
