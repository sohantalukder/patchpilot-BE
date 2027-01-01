# ADR-0051: More context, message issues, attachments and scrubbing rules

Status: accepted for review, 2027-01-01. Phase S6 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01. U2 already added locale, time zone, accessibility, theme and app memory contexts (ADR-0042); this phase adds the rest of S6.

## Decision

1. **Message issues.** `captureMessage(message, level)` sends an error record with mechanism `message`, one exception of type `Message` carrying the message, no frames required, and a `level`: `debug`, `info`, `warning`, `error` or `fatal`. Any error may carry `level`; without it a handled error is `error` and an unhandled one `fatal`, as before. Messages group by their normalized text (the existing grouping, which has no frames to use). A message issue opens at low priority for `debug` and `info`, medium for `warning`, high otherwise. Explore's `level` key takes the five values.
2. **Extra data.** An error may carry `extra`: at most 20 keys of 1 to 64 bytes, each a string (at most 1,024 bytes, cleaned and redacted like a log body), a number or a boolean; anything else is dropped. The issue page shows it as Additional data.
3. **Attachments the app adds.** `addAttachment(name, bytes, contentType)` attaches up to 3 files to the next error: at most 256 KiB each, `text/plain`, `application/json`, `image/png` or `image/jpeg`. The error lists them in `attachments` (`id`, `name` of 1 to 128 bytes, `contentType`, `size`); each gets an upload slot of kind `file` on the existing attachment route (uploaded as `application/vnd.patchpilot.file`), kept 14 days like screenshots and counted toward the same attachment cap, with no capture option to turn on. Reading one needs `monitoring.sensitive`, as screenshots do. The worker checks each upload against its declared type (UTF-8 text without NUL, JSON that parses, an image of that format at most 4,096 pixels a side) and draws images again, which drops their metadata.
4. **View hierarchy.** With the screenshot option, a native error carries `viewHierarchy`: the window's view tree at the moment of the error, each node its class, an identifier (the Android resource name or the iOS accessibility identifier), its frame in points and whether it is visible, at most 1,000 nodes and 30 levels, never any text. Flutter draws into one native view, so a Flutter error has none.
5. **Country.** When an app records country (its existing setting, ADR-0017 amendment), ingest looks the batch's address up in the local country file, stores the code with each error event and never stores the address. The issue page shows it, and `country` becomes a tag breakdown and an Explore key for errors.
6. **Connectivity steps.** The SDKs send the `network` step the protocol already has (`wifi`, `cellular`, `other`, `none`) when the connection changes.
7. **Device class.** The server sets `device.class` to `high`, `medium` or `low` from `memoryTotalBytes` and `processorCount` when both are present: high with 6 GiB and 8 cores or more, low under 3 GiB or with 4 cores or fewer, medium otherwise.
8. **Scrubbing rules.** Owners and admins write scrubbing rules per app, as they do grouping rules, audited, one a line, checked before they are saved and applied by ingest to every record: `text: <pattern>` replaces matching text (`*` any run, or at the end of a pattern the rest of the word; `?` one character) in messages, log bodies, tag, attribute and extra values and step text with `[filtered]`; `key: <name>` drops tags, attributes and extra members with that name. At most 50 rules and 4 KiB. Built-in redaction still runs first.
9. **Dart obfuscation map.** `patchpilot symbols upload --native <app.android-*.symbols> --dart-obfuscation-map <map.json>` stores a Flutter `--save-obfuscation-map` file as symbol kind `dart_obfuscation` under the build ID of each symbols file, so nobody types a build ID. The worker renames the obfuscated exception type and Dart frame names of errors from that build before grouping.

## Options not taken

- Arbitrary nested extra data: flat keys keep it searchable and small.
- Attachments of any type: files the console would have to serve as downloads of unknown content.
- A Flutter widget tree: the Dart side would have to walk it on the UI thread at error time; left for a later slice.
- Scrubbing rules with full regular expressions: wildcards can't be written to run for seconds.

## Consequences

- An app that adds attachments to every error uses its attachment storage faster.
- Scrubbing rules change records only from the time they are saved.
