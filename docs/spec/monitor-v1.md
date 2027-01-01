# monitor-v1: logs, errors and sessions from an app

Status: draft, third version, ADR-0036, phase A0 (2026-12-29). No reference implementation yet. The Go decoder and redactor come in A1 and the grouping in A2, each with shared vectors in `docs/spec/vectors/monitor-v1.json` that the Kotlin and Swift cores must also pass. Where this text and a later vector disagree, the vector wins and this text is fixed.

The monitor SDK talks to `ingest-api`, a service separate from the delivery API. Every request is untrusted input. There are four calls in this version: `config`, `records`, `delete` and, since A4, `attachments`. Since B1 the `attachments` call also carries Android's own crash and ANR reports.

## Common rules

- JSON, UTF-8. No duplicate member names, no trailing data. Member names are plain camelCase; no name contains a dot.
- The top level of a request, a record, an exception, a frame and a step refuse unknown members. `device`, `state`, `attributes`, `tags` and `flags` are open maps: an unknown member there is ignored or stored, never refused.
- Every length is in bytes of UTF-8 after unescaping.
- Strings: U+0000 and unpaired surrogates are replaced with U+FFFD by the SDK and again by the server. The server also removes control characters other than tab and line feed, and all format characters (Unicode Cc and Cf).
- A string over its limit is cut at the limit on a character boundary by the SDK. The server cuts again and never refuses a record for a long string.
- Times are Unix milliseconds as integers.
- IDs are UUIDs. Record IDs and batch IDs are UUIDv7.
- Error answers use the `Problem` schema of the delivery API.

## config

`POST /v1/monitor/config`, at most 4,096 bytes. The core calls it at start, at most once an hour, and keeps the last answer on disk.

```json
{
  "protocol": 1,
  "organizationId": "…", "appId": "…", "platform": "ios",
  "installationId": "…",
  "sdk": { "name": "flutter", "version": "0.1.0" },
  "appVersion": "4.2.0", "appBuild": "412", "osVersion": "18.2",
  "token": "ppmt_…"
}
```

`platform` is `android` or `ios`. `installationId` is `^[A-Za-z0-9_-]{8,128}$`. `sdk.name` is `react-native`, `flutter`, `android` or `ios`. `token` is the previous answer's token, absent on first run.

Answer, `200`:

```json
{
  "protocols": [1],
  "monitoring": "on",
  "capture": { "screenshot": false, "video": false, "taps": false, "traces": 0 },
  "launchCrashWaitMs": 2000,
  "token": "ppmt_…",
  "expiresAt": 1798761600000
}
```

| Member | Meaning |
|---|---|
| `protocols` | Versions this server accepts. The SDK uses the highest it also speaks. |
| `monitoring` | `on`. `paused`: collect nothing new, keep the queue, send nothing. `off`: collect nothing and delete the queue, the timeline and any frames. |
| `capture` | What the app's console settings allow. The SDK captures an option only when its embedded flag, this answer, consent and the host app's start call all allow it. `traces` (since U5) is the share of traces to send, 0 to 1; an older server leaves it out, which means 0. |
| `launchCrashWaitMs` | 0 to 2,000. How long a start may wait to send a previous launch crash. 0 turns the wait off. |
| `token` | The installation token. See below. |
| `expiresAt` | When the SDK must stop relying on this answer. At most 7 days ahead. |

Rules for the SDK:

- The saved answer is read before any handler is installed. With `paused` or `off` saved and not expired, the core installs nothing.
- With no saved answer, or an expired one, the core runs as `on` with every capture option off.
- A failed or malformed answer changes nothing saved.
- Independently of the server, the core disables itself until the app's next version after three starts in a row that ended inside its own start-up.

Rules for the server:

- An organization, app or platform it doesn't know gets `monitoring: "paused"`, no token and an `expiresAt` one hour ahead. It never answers `off` for something it doesn't know, so a registration gap can't make devices delete held reports.
- `off` and `paused` can be set per app, app version, OS version and SDK version.
- The answer does reveal whether an app has monitoring and capture on. The IDs needed to ask are in every copy of the app.

### Installation token

`ppmt_` followed by base64url of `organizationId|appId|installationId|firstSeenDay|issuedDay` and an HMAC-SHA256 over it with a server key. The server issues one on the first `config` call of an installation and reissues it, keeping `firstSeenDay`, when a valid one is presented. A token is valid for 30 days after `issuedDay`.

A record is verified when its batch carries a valid token for the batch's installation. Unverified records are stored and marked. Only verified records from installations first seen before their code version was first reported count toward crash-free rates, guardrails and new-issue alerts.

## records

`POST /v1/monitor/records`, at most 262,144 bytes, checked before parsing. The limits per client address and per installation are applied before the body is read.

```json
{
  "protocol": 1,
  "batchId": "…",
  "organizationId": "…", "appId": "…", "platform": "android",
  "installationId": "…", "token": "ppmt_…",
  "sdk": { "name": "react-native", "version": "0.1.0" },
  "sentAt": 1798675200000,
  "device": { "osVersion": "15", "manufacturer": "Google", "model": "Pixel 8", "arch": "arm64" },
  "sessions": [
    { "id": "…", "startedAt": 1798675100000, "foreground": true, "channel": "production",
      "code": { "appVersion": "4.2.0", "appBuild": "412", "updateId": "…", "bundleDigest": "…" } }
  ],
  "dropped": { "queueFull": 12 },
  "records": [ … ]
}
```

| Member | Rule |
|---|---|
| `protocol` | A version from `protocols`. Any other value: 400. |
| `batchId` | Makes a re-sent batch's `dropped` counts idempotent. |
| `organizationId`, `appId`, `platform`, `installationId`, `sdk` | As in `config`. Malformed: 400. |
| `sdk.integrations` | Optional, since U2. Up to 32 names of what the SDK has turned on, each `^[A-Za-z][A-Za-z0-9]{0,39}$`; other entries are dropped, and only the first 32 kept. The server copies the list onto each error record of the batch as `sdkIntegrations`. |
| `token` | Optional. |
| `sentAt` | The device's clock when the request was made. |
| `device` | Open map. Known members: `osVersion`, `manufacturer`, `model`, `arch`, `locale`, `timezone`, `osBuild`, `kernelVersion` (strings, at most 64 bytes); `thermalState` (`nominal`, `fair`, `serious`, `critical`); `screenWidth`, `screenHeight` (pixels, 1 to 99,999); `screenDensity` (above 0, at most 10); `processorCount` (1 to 1,024); `memoryTotalBytes` (above 0); `simulator` (boolean). Since U2 for the members after `timezone` (ADR-0042). Other members, and members of the wrong kind or out of range, are dropped. Since S6 the server sets `class` (`high`, `medium`, `low`) from `memoryTotalBytes` and `processorCount` when both are present (ADR-0051 §7); a sent `class` is dropped. |
| `sessions` | 1 to 16 entries. |
| `dropped` | Optional. Records the SDK discarded since its last accepted batch, by reason: `queueFull`, `tooLarge`, `beforeSend`, `consentRefused`, `expired`, or since S8 `rateLimited` (metrics over the SDK's rate). Non-negative integers. |
| `records` | 1 to 100. |

A session entry:

| Member | Rule |
|---|---|
| `id` | UUID. |
| `startedAt` | When the session began. |
| `foreground` | `false` for work that never came to the foreground. Such an entry gives its records a code version and is not counted as a session. |
| `channel` | Optional. `^[a-z0-9][a-z0-9-]{0,38}$`. |
| `code.appVersion`, `code.appBuild` | Required. At most 64 bytes each, any text. |
| `code.updateId` | React Native: the OTA update that was running. Absent for the bundle in the store build. |
| `code.bundleDigest` | React Native: lowercase hexadecimal SHA-256 of the JavaScript bundle that was running. Required when any record of the session has JavaScript frames. |
| `code.dartBuildId` | Flutter: the build ID from the Dart snapshot, when the app can read it. |
| `code.debug` | `true` for a debug build. |

A batch-level problem (unparseable JSON, a bad ID, an unknown protocol, no sessions, no records) is a 400 and the device drops the batch. Everything below that level is judged per record.

## Records

Common members:

| Member | Rule |
|---|---|
| `id` | UUIDv7 made on the device; the deduplication key. |
| `kind` | `log`, `error`, `session`, since U5 `span`, since S8 `metric`, since S10 `replay`, since S11 `feedback`, or since S13 `profile`. An unknown kind makes the record invalid. |
| `time` | When it happened. |
| `session` | Index into `sessions`. |
| `screen` | Optional. At most 128 bytes. |
| `truncated` | Optional boolean. The SDK shrank the record to fit. |

One record is at most 131,072 bytes as encoded JSON. An SDK that has a larger one shrinks it in this order until it fits: `viewHierarchy` (since S6), then threads other than the failing one; steps, oldest first; `rawTrace`, from the end; frames, keeping the first 30 and the last 20 of each stack; then the message. The SDK packs a batch by encoded size and sends a record that doesn't fit in the next batch.

### Log

| Member | Rule |
|---|---|
| `severity` | `debug`, `info`, `warning` or `error`. |
| `body` | 1 to 8,192 bytes. |
| `logger` | Optional. At most 64 bytes. |
| `attributes` | Optional open map, at most 32 members. Keys at most 64 bytes. Values: a string of at most 1,024 bytes, a finite number or a boolean. |
| `trace` | Optional, since U5. The span open when it was written; see "Span". |

### Error

| Member | Rule |
|---|---|
| `exceptions` | 1 to 8. The error that was thrown first, then each cause in order. |
| `handled` | Boolean. |
| `mechanism` | How it was caught: `captured`, `jsGlobal`, `jsPromise`, `dartFlutter`, `dartPlatform`, `dartIsolate`, `jvmUncaught`, `kotlinNative`, `nsException`, `signal`, `mach`, `osCrash`, `osAnr`, `osHang`, `watchdog`, `oom`, and since S6 `message` (an app's `captureMessage`: one exception of type `Message`, frames optional). `performance` is the server's own and makes a sent record invalid, as does any unknown value. |
| `threads` | Optional. At most 64, each `{ "name", "failing", "language", "frames" }`. |
| `images` | Optional. At most 128 loaded binaries, each `{ "id", "name", "base" }`: `id` a Mach-O UUID or GNU build ID in lowercase hexadecimal, `base` a load address as `0x…`. |
| `rawTrace` | Optional. At most 32,768 bytes of a platform trace, unchanged: a Dart AOT trace with its header, for example. |
| `fingerprint` | Optional. 1 to 8 strings of at most 128 bytes. `{{default}}` stands for the computed grouping. |
| `steps` | Optional. At most 100, oldest first. |
| `state` | Optional open map. Known members: `foreground` (boolean), `uptimeMs`, `memoryFreeBytes`, `storageFreeBytes` (ignored when `platform` is `ios`), `battery` (0 to 100), `charging`, `network` (`wifi`, `cellular`, `other`, `none`), `orientation` (`portrait`, `landscape`), `compromised`. |
| `user` | Optional. `{ "id" }`, at most 128 bytes. |
| `tags` | Optional open map, at most 16 members, string values of at most 256 bytes. |
| `flags` | Optional open map, at most 32 members: the feature flag values the Data SDK gave the app, by flag name. |
| `dataRevision` | Optional UUID of the active data revision. |
| `location` | Optional. `{ "lat", "lon" }`. Dropped unless the app's location option is on. |
| `launchCrash` | Optional boolean. The session ended before the app's first frame was shown or within 5 seconds of start. |
| `screenshot` | Optional, since A4. The masked screen at the moment of the error; see "Screenshots". |
| `frames` | Optional, since A5. The masked screen over the 30 seconds before the error; see "Frames". |
| `report` | Optional, since B1. The OS report of an exit record; see "Exit records". |
| `contexts` | Optional, since U2. Details of the app, OS, culture, accessibility and runtime when the error happened; see "Contexts". |
| `sdkIntegrations` | Set by the server from `sdk.integrations`. A record that carries it is invalid. |
| `trace` | Optional, since U5. The span open when the error was captured; see "Span". |
| `level` | Optional, since S6. `debug`, `info`, `warning`, `error` or `fatal`; another value makes the record invalid. Without it a handled error is `error` and an unhandled one `fatal`. |
| `extra` | Optional, since S6. At most 20 keys of 1 to 64 bytes, each a string (at most 1,024 bytes, cleaned and redacted like a log body), a number or a boolean; other values are dropped, more keys make the record invalid. |
| `viewHierarchy` | Optional, since S6, with the screenshot option only. The native view tree at the error: `{ "class", "identifier", "x", "y", "width", "height", "visible", "children" }` per view, at most 1,000 views and 30 levels; any other member, text included, is dropped. Sent first when a record must shrink. |
| `country` | The server's: an ISO country code ingest looked up from the batch's address when the app records country. A record that carries it is invalid. |
| `attachments` | Optional, since S6. Up to 3 files the app added, each `{ "id", "name", "contentType", "size" }`: `id` a UUIDv7 made on the device, `name` 1 to 128 bytes, `contentType` `text/plain`, `application/json`, `image/png` or `image/jpeg`, `size` 1 to 262,144 bytes. Anything else makes the record invalid. Each file is sent like a screenshot (see "Screenshots"), as `Content-Type: application/vnd.patchpilot.file`, needs no capture option, and counts toward the app's attachment cap. The worker checks it against its type and draws images again. |

An exception is `{ "type", "message", "language", "frames" }`. `type` is 1 to 256 bytes. `message` is optional, at most 8,192 bytes. `language` is `javascript`, `dart`, `jvm` or `native`. `frames` holds 0 to 50 frames, the failing frame first.

A frame may have `function` and `file` (at most 512 bytes each), `module` (at most 256), `line` and `column` (0 to 2,147,483,647; 0 means unknown; both are 1-based when known), `inApp` (boolean), `address` (`0x` and 1 to 16 hexadecimal digits) and `image` (an index into `images`). It needs a `function`, a `file` or an `address`. A JavaScript frame from a Hermes release build has `line` 1 and the bytecode offset in `column`.

The SDK sets `inApp`: for JavaScript, a file outside `node_modules`; for Dart, a `package:` of the app itself; for JVM frames, a class under the app's package name; for native frames, an image inside the app bundle. The worker may change it after symbolication.

A step is `{ "time", "type", "level", … }` with the members its type allows. `level` is optional on every type, since U2: `debug`, `info`, `warning` or `error`; any other value makes the record invalid.

| `type` | Members |
|---|---|
| `screen` | `name`, at most 128 bytes; `from`, the screen before it, at most 128 bytes (since U2) |
| `lifecycle` | `event`: `foreground`, `background`, `lowMemory` |
| `network` | `state`: `wifi`, `cellular`, `other`, `none` |
| `http` | `method` (at most 8 bytes), `host` (at most 255), `path` (at most 512; the SDK removes everything from the first `?` or `#`), `status` (0 for no response, else 100 to 599), `durationMs` |
| `log` | `severity`, `body` (at most 512 bytes) |
| `step` | `body` (at most 256 bytes), added by the app |
| `tap` | `target` (at most 128 bytes). Dropped unless the taps option is on |
| `orientation` | `orientation`: `portrait`, `landscape` (since U2) |
| `device` | `event`: `batteryLow`, `powerConnected`, `powerDisconnected`, `thermalWarning` (since U2) |

A step of an unknown type is dropped; the record stays valid.

### Span

Since U5 (ADR-0045). One timed piece of work in a trace. `time` is when it started.

| Member | Rule |
|---|---|
| `traceId` | 32 lowercase hexadecimal characters, not all zero. |
| `spanId` | 16 lowercase hexadecimal characters, not all zero. |
| `parentSpanId` | Optional. 16 lowercase hexadecimal characters, not all zero, different from `spanId`. |
| `op` | `ui.load`, `ui.action`, `http.client`, `app.start.cold`, `app.start.warm` or `custom`. |
| `description` | 1 to 200 bytes, cleaned and redacted like a log body. For `http.client`, the method and the path with the query and fragment removed: `POST /v1/checkout`. |
| `durationMs` | 0 to 3,600,000. |
| `status` | `ok`, `error`, `cancelled` or `deadline_exceeded`. |
| `data` | Optional. Known members only: `http.method` (`GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`), `http.status_code` (100 to 599), `http.host` (a host name of at most 255 bytes, no scheme, port or path); on `ui.load` only, since S5, `frames.total`, `frames.slow` and `frames.frozen` (whole numbers, 0 to 864,000), kept only all three together with slow and frozen at most total. Anything else is dropped; the record stays valid. |

A `trace` member on a log or an error is `{ "traceId", "spanId" }` with the same rules. A wrong one makes the record invalid.

Spans count against the app's daily record cap and may use at most 40% of it. An SDK sends spans only for sampled traces (config `capture.traces`, 0 to 1).

Since S5 (ADR-0050): an SDK sends one `app.start.cold` span per process, from the process start to the first screen's first frame, and on Android an `app.start.warm` span when a screen is created again in a live process with no screen left, each a child of that screen's `ui.load`; a start over 60 seconds isn't sent. While a screen's trace is open the SDK counts drawn frames: slow over 1.5 frame intervals at the display's rate, frozen over 700 ms, sent on the `ui.load`.

The server turns three findings in a batch's accepted spans into handled errors with mechanism `performance` (which an SDK can't send), a fingerprint `["performance", type, key]` and the span's `trace`: `FrozenFrames` for a `ui.load` with a frozen frame (key: the screen), `SlowColdStart` for an `app.start.cold` of 5,000 ms or more (key: `app start`), and `RepeatedHttpCall` for 5 or more `http.client` spans with the same description under one parent (key: the description). They don't count against the cap.

### Metric

Since S8 (ADR-0053). A custom metric the app recorded.

| Member | Rule |
|---|---|
| `name` | 1 to 128 characters of letters, digits, `.`, `_` and `-`, starting with a letter. |
| `type` | `counter` (a count to add, 0 to 1,000,000,000), `distribution` (one measured value) or `gauge` (the current level). |
| `value` | A finite number from -1e15 to 1e15. |
| `unit` | Optional: `none`, `ms`, `s`, `byte`, `kb`, `mb`, `percent` or `count`. |
| `tags` | Optional. At most 10, keys 1 to 64 bytes, values cleaned and redacted like error tags, at most 256 bytes. |

Anything else makes the record invalid. The server applies the app's scrubbing rules to the tags and stores the record with its session's release, build and channel. Metrics are refused, like spans, once the app's records of the day reach 40% of its cap. An SDK sends at most 120 metric records a minute and counts the rest as `dropped.rateLimited`.

### Profile

Since S13 (ADR-0058), Android only. The main thread's stack, sampled every 10 ms while a sampled screen trace loads, when the config answer's `capture.profiles` draws it. The record's `time` is when sampling started.

| Member | Rule |
|---|---|
| `traceId` | The screen's trace, 32 lowercase hexadecimal digits. |
| `frames` | 1 to 4,000 distinct frames: `function` (required, at most 512 bytes), `module`, `file`, `line`, `inApp`. |
| `samples` | 1 to 1,000 readings, `t` milliseconds after the start (0 to 10,000, never falling) and `stack`, 1 to 128 frame indexes, innermost first. |

Anything else makes the record invalid. Profiles are refused, like spans, once the day's records reach 40% of the app's cap, are kept by the app's retention class, and are deleted with the installation's data.

### Feedback

Since S11 (ADR-0057). What a user wrote in the app.

| Member | Rule |
|---|---|
| `message` | 1 to 4,000 characters after cleaning; redacted like a log body. |
| `name` | Optional, what the user typed, at most 128 characters. |
| `email` | Optional, what the user typed: a valid address of at most 254 characters, else the record is invalid. |
| `error` | Optional, the ID of an error record (UUIDv7) the feedback is about. |

Feedback needs consent as logs do. It is kept 90 days with the session's release, build and channel, and deleted with the installation's data. The console shows the name and email only to members with `monitoring.sensitive`.

### Contexts

Since U2 (ADR-0042). `contexts` holds up to five known groups. An unknown group, an unknown member and a member of the wrong kind or out of range are dropped; the record stays valid. Text is at most the bytes shown, cleaned like other strings.

| Group | Members |
|---|---|
| `app` | `name` (text, 128), `identifier` (text, 128: the package name or bundle ID), `startTime` (when the process started, milliseconds since the epoch, above 0), `memoryUsedBytes` (0 or more) |
| `os` | `theme` (`light`, `dark`) |
| `culture` | `locale` (text, 35), `timezone` (text, 64), `calendar` (text, 32), `is24Hour` (boolean) |
| `accessibility` | `fontScale` (above 0, at most 10), `boldText`, `reduceMotion`, `highContrast`, `invertColors`, `screenReader` (booleans). Sent only when the app passes `accessibilityContext: true` to `start`. |
| `runtime` | `name` (text, 32, e.g. `flutter`, `react-native`), `version` (text, 64), `engine` (text, 32, e.g. `dart`, `hermes`), `engineVersion` (text, 64), `mode` (`debug`, `profile`, `release`) |

### Session

| Member | Rule |
|---|---|
| `status` | `started`, `ok`, `crashed` or `abnormal`. |
| `durationMs` | Optional with `started`. Values over 7 days are stored as 7 days. |

`started` is sent once per session, at a cold start that reaches the foreground or on return after more than 30 seconds in the background. One final status follows: `ok`, `crashed` (an unhandled error ended it; its error record carries the same session) or `abnormal` (an ANR, a hang, a watchdog or memory termination).

The server keeps one row per session for 8 days. The first final status wins, except that `crashed` replaces `abnormal` and both replace `ok`. A final status that arrives without its `started` creates the session. A session with no final status when its row expires counts as `ok`. Counters are kept by the hour of `startedAt` and by code version, so a crash reported on the next launch lands with the session it ended.

## What the server does with a batch

1. Applies the limits per address and per installation before reading the body: 429 with `Retry-After`, and the device keeps the batch.
2. Refuses a body over the limit with 413 and a batch-level problem with 400.
3. If the app is unknown, or monitoring is paused or off for it, answers 202 with every record `refused` and the current `monitoring` state.
4. Corrects clocks: when `sentAt` differs from the receive time by more than 5 minutes, every time in the batch is shifted by the difference. A time still ahead of the receive time is set to it. A record more than 7 days old after correction is `invalid`.
5. Judges each record: `invalid` if it breaks a rule above, `duplicate` if its ID is already stored for the app in the last three days, `refused` if the app's daily cap for its kind is spent or a filter matches it. Errors and sessions have a reserved share of the cap.
6. Removes what an option the app has off would have stored: `location`, `tap` steps.
7. Redacts, then stores. Logs and sessions are stored directly. Errors go to the inbox the worker drains.
8. Uses the client address for the limits and, when the location option is on, a lookup after truncation. It is stored on error records only when the IP option is on, at the level the customer chose.
9. Adds the batch's `dropped` counts to the app's totals once per `batchId`.

A duplicate can be stored twice in one case: the answer to a stored batch was lost and the device's retry comes more than three days later.

## Answer

`202`:

```json
{ "accepted": 35, "duplicate": 0, "invalid": 1, "refused": 1,
  "protocols": [1], "monitoring": "on" }
```

The four counts add up to the number of records sent. The device removes the whole batch from its queue on any 202: accepted records are the server's, and the rest would fare no better on a retry. `accepted` means taken off the device's hands; whether an error event is kept in full is decided later by sampling, and it is always counted. `503` means nothing was taken and the device keeps the batch.

`monitoring` here follows the same rules as in `config` and is saved the same way.

## delete

`POST /v1/monitor/delete`, added in A2 (ADR-0036 point 27). The device asks the server to delete one installation's data.

```json
{
  "protocol": 1,
  "organizationId": "…", "appId": "…", "platform": "ios",
  "installationId": "…",
  "sdk": { "name": "ios", "version": "0.1.0" },
  "token": "ppmt_…"
}
```

The identity members are as in `config`. `token` is required and must be valid for this installation, so an installation ID copied from elsewhere can't delete anyone's data.

| Answer | Meaning |
|---|---|
| `202` | Accepted. Within a day the server deletes this installation's stored logs, sessions and kept error events. Counts already added to issues stay. |
| `401` | No token, or the token isn't valid for this installation. The SDK calls `config` for a token, then tries once more. |
| `400` | Malformed. |
| `429` | Nothing is sent before `Retry-After`. |
| Anything else | Try later. |

The device ignores the body of every answer.

## Redaction

Applied by the SDK before a record is written to its queue and again by the server. It covers only: a log's `body`, attribute and tag values, an exception's `message`, the `body` of `log` and `step` steps, the `target` of `tap` steps, and `rawTrace`. Identifiers, frames, images, device fields and code versions are never changed.

Keys. An attribute or tag key is split into words at every character that isn't a letter or digit and at each change from lower to upper case, and lowercased. The value becomes `[redacted]` when a word is one of `token`, `secret`, `password`, `passwd`, `pwd`, `signature`, `cookie`, `otp`, `pin`, `cvv`, `authorization`, `auth`, `credential`, `credentials`, `apikey`, `privatekey`, or when `api` or `private` is directly followed by `key`. So `shipping_option`, `spinner` and `sessionCount` are untouched, and `user_pin`, `authToken` and `api-key` are redacted.

Values. These patterns are replaced wherever they occur. They are written in the subset of regular expressions that RE2 accepts, so they run in linear time. A core on a backtracking engine must keep that bound: it scans by hand any rule whose failed attempts could rescan the input (the JWT, PEM and card rules), writes `\b` and `\s` as the ASCII classes RE2 means, and leaves the rest as patterns with bounded or possessive repetition. A test times each core on hostile input.

| Pattern | Replaced with |
|---|---|
| `eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}` | `[redacted]` |
| From `-----BEGIN ` to the next `-----END ` line, or to the end of the string | `[redacted]` |
| `(?i)\b(bearer\|basic)\s+[A-Za-z0-9._~+/=-]{16,}` | the first word, a space and `[redacted]` |
| `\b(ppat\|ppwh\|pdl\|ppmt)_[A-Za-z0-9_.-]{8,}` | `[redacted]` |
| `[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}\.[A-Za-z]{2,24}` | `[email]` |
| `https?://[^\s"'<>]+` | the same text cut before its first `?` or `#` |
| A card number, as below | `[card]` |

A card number is a run of digits in which single spaces or hyphens may separate groups, with no digit directly before or after it, holding 14 to 19 digits in total (or exactly 13 when written in groups), that passes the Luhn check as a whole. Sub-runs are never tested. A plain run of 13 digits is left alone, which is what a millisecond timestamp looks like.

Redaction never invalidates a record. In `rawTrace` only lines that are not frames or header lines are scanned; the vectors define which those are per platform.

## Grouping

Computed by the worker after symbolication, as grouping version 1. An error is held for up to 10 minutes when the symbol file for its code version is missing and that code version was first reported in the last 24 hours.

The exception used is the last one in `exceptions` that has an in-app frame; with none, the last one that has any frame; with none, the first. For an error without `exceptions` frames but with `threads`, the failing thread stands in.

Frames are cleaned first:
- a generated name for an anonymous function, closure or lambda becomes `<anonymous>`, by the per-language patterns in the vectors;
- a frame identical to the one before it is removed;
- frames of the platform's entry and lifecycle wrappers listed in the vectors are removed.

Three hashes are computed, each the first 32 hexadecimal characters of the SHA-256 of UTF-8 lines ended by a line feed, the first line `monitor-v1`:

- The app hash. With a `fingerprint`: a line `custom`, then one line per part, `{{default}}` replaced by the hash the rest of this rule gives. Else with a symbolicated in-app frame: a line `stack`, a line with the exception's `type`, then for each in-app frame one line of `module`, a tab and `function`; a frame with no function uses `file`. Else with any symbolicated frame: the same over every frame. Else it is the value hash. Line and column numbers are never used.
- The system hash: the `stack` form over every symbolicated frame. Absent when there is none.
- The value hash: a line `value`, a line with `type`, a line with the normalized `message` (empty when there is none).

Joining an issue, in order:

1. The issue the app hash points at.
2. Else the issue the system hash points at.
3. Else, when the error is symbolicated, an issue marked unsymbolicated that the value hash points at. That issue loses its mark.
4. Else a new issue, marked unsymbolicated when the app hash is the value hash.

After joining, every hash of the error that pointed at nothing now points at that issue. A hash never moves from one issue to another except by a member merging two issues.

Normalizing a message replaces, in this order: the redaction markers and email addresses with `<v>`, URLs with `<url>`, UUIDs with `<uuid>`, hexadecimal runs of 32, 40 or 64 characters with `<hash>`, ISO 8601 dates and times with `<date>`, IPv4 and IPv6 addresses with `<ip>`, `0x` numbers with `<hex>`, decimal numbers with `<n>`, and text inside single or double quotes with `<s>`; then collapses whitespace and cuts at 512 bytes.

A frame counts as symbolicated when the platform reported real names or the worker rewrote it from a symbol file. A JavaScript frame from a Hermes release build is never symbolicated until its map is applied.

When the same failure is reported twice by two mechanisms, one record is kept: a `jvmUncaught` error replaces the `osCrash` exit record of the same session, a `signal` or `mach` error replaces a MetricKit diagnostic of the same session, and a fatal JavaScript error replaces the native `RCTFatalException` or `JavascriptException` it caused.

The anonymous-name patterns and the wrapper frames are the `grouping.rules` of the vectors, which also hold message normalizations, hashes and join sequences. Those expected values were produced by an implementation written separately from the server's, from this text.

## Issues

Added in A2 (2026-12-31). The worker takes each waiting error, groups it, and in one transaction updates its issue, counts it, keeps it or not, and deletes it from the inbox.

- An issue has a number per app, from 1, and a state: `unresolved` (new), `resolved` or `ignored`. An error on a resolved issue makes it unresolved again and sets its regression time; an ignored issue stays ignored. Members with `issues.manage` change states.
- The issue's type, message and culprit come from the error that opened it: the grouped exception's type and message, and its top in-app frame (else its top frame) as `function (file)`.
- Every error is counted: on the issue, per UTC hour (all and verified), and its installation once per UTC day. Installations affected over a period count each installation once.
- Sampling: the first error of an issue and at most 20 errors per issue per UTC hour are kept in full, for the plan's retention class. The rest are counted only.
- An app opens at most 100 issues per UTC hour. Past that, an error that would open an issue joins the app's one overflow issue (type `PatchPilotTooManyIssues`) and records no hashes, so it opens its own issue once the hour has passed.
- A new issue opened by a verified error emits the alert event `issue.created` with the app, the issue's number, error type and platform. Never its message or frames.
- Kept events show the user ID hash only to members with `monitoring.sensitive`, and each such read is audited. The installation is shown as the first 16 hexadecimal characters of its keyed hash.

## Symbol files

Added in A3 (2026-12-31). A JavaScript source map is uploaded per bundle, named by the SHA-256 of the bundle file the device runs (for Hermes, the bytecode file), with the token scope `symbols:write` (`docs/sdk/symbols.md`). The first map for a bundle wins. For Hermes the map is the one composed from Metro's and hermesc's maps, whose line 1 columns are bytecode offsets.

The worker reads every JavaScript frame whose file ends in `.bundle`, `.jsbundle` or `.hbc` with the map of the bundle the error's session ran, from the frame's 1-based line and column: the frame takes the map's source, line, column and name, `inApp` becomes whether the source is outside `node_modules`, and it gains up to three source lines either side when the map shipped that source's text. The error gains `symbolication`: `ok`, `missing` (no map for `bundleSha256`) or `no_digest`. A device can't send `symbolication` or a frame's `context`; a record that does is invalid.

An error whose map is missing waits up to 10 minutes after it arrived when its bundle was first reported in the last 24 hours, then is grouped as sent.

### Java and Kotlin, native code, obfuscated Dart

Added in B1 (2027-01-01). Two more kinds of symbol file, each named by a debug ID instead of a bundle digest:

| Kind | Debug ID | Uploaded from |
|---|---|---|
| `r8_mapping` | The app build (Android `versionCode`) the mapping belongs to | R8's `mapping.txt` |
| `native_lines` | The file's GNU build ID, lowercase hexadecimal | An unstripped `.so`, or Flutter's `app.android-*.symbols` from `--split-debug-info`. The CLI converts it to a line table on the customer's machine and uploads only that. |
| `native_lines` for iOS (since B2) | The Mach-O UUID, 32 lowercase hexadecimal digits | A `.dSYM` bundle or an unstripped Mach-O file (`patchpilot symbols upload --dsym`). One table per architecture, addresses relative to the `__TEXT` segment. |

A line table is gzip of UTF-8 lines: first `native-lines 1 <build ID>`, then one function per line `F\t<start hex>\t<end hex>\t<name>`, then one row per line `L\t<address hex>\t<file index>\t<line>` sorted by address, where files are listed as `S\t<path>` before the first `L` that names them, counting from 0. Addresses are offsets in the file's virtual address space, as a tombstone's `rel_pc` and a Dart trace's `virt` are.

The worker applies them after a report is parsed and before grouping:

- A `jvm` frame whose class and method the `r8_mapping` of the session's `appBuild` names is rewritten to the original class, method, file and line. A line range R8 inlined into one method becomes several frames, innermost first. Frames R8 marked synthesized are removed.
- A `native` frame with an image whose build ID has a ready `native_lines` file takes the function, file and line of its address (Android and, since B2, iOS).
- A `dart` exception with no frames whose `rawTrace` is a `--split-debug-info` trace (`build_id: '…'` and `#NN abs … virt …` lines) gets one frame per `virt` line from the `native_lines` of that build ID. Since S6, a ready `dart_obfuscation` file for that build ID (the JSON array Flutter's `--save-obfuscation-map` writes, original then obfuscated name; `patchpilot symbols upload --native … --dart-obfuscation-map map.json` uploads it for each symbols file's build ID) renames the exception type and each dot-separated part of the frame names it knows.
- `symbolication` stays about JavaScript. A file that is missing doesn't hold the error; the error is grouped from what it has, and a later file only helps later errors.

## Build packages

Since U2 (ADR-0042). The packages an app build was made with come from its CI, never from devices: `patchpilot monitor packages --platform <p> --app-version <v> --app-build <b> --lockfile <file>…` reads `pubspec.lock`, `package-lock.json` (lockfile versions 2 and 3), `yarn.lock` (v1) and `Podfile.lock`, and uploads `{ "packages": [ { "name", "version" } ] }` for that version, build and platform with an API token that can upload symbols. Up to 2,000 packages, names at most 214 bytes, versions at most 64. A new upload replaces the last. The issue page shows the list of the event's version, build and platform.

## Screenshots

Added in A4 (2026-12-31). An error can carry one masked screenshot of the app's screen at the moment it happened. The record names it; the image follows in its own call once the record is accepted.

### On the record

```json
"screenshot": { "id": "0194…", "width": 590, "height": 1280,
  "masks": [ { "x": 24, "y": 310, "w": 542, "h": 40, "kind": "text" } ] }
```

| Member | Rule |
|---|---|
| `id` | UUIDv7 made on the device. Not the record's ID. |
| `width`, `height` | The image's size in pixels, 1 to 1,280 each. |
| `masks` | 0 to 256 boxes the SDK painted over, in image pixels: `x`, `y` from 0, `w`, `h` from 1, the box inside the image. `kind` is `text`, `image`, `input`, `secure`, `web`, `video`, `custom` or `window`. The console draws them as the view outline. |

A record with a malformed `screenshot` is invalid. The server removes the member (and keeps the record) when the app's screenshot option is off or the batch has no valid token.

### On the device

- The image is a JPEG, its longer side at most 1,280 pixels, at most 1 MiB.
- The SDK captures only when the embedded file and the saved config answer allow `screenshot`, consent is `granted`, and the app has called `startCapture()`. `stopCapture()` stops it. Nothing is captured for an error recorded while consent is `pending`.
- Masking happens on the captured pixels before anything is written. Text, inputs and images are masked by default; secure inputs, web views, video and camera surfaces always. A view the app passed to `mask` is masked whole; `unmask` lifts the default for a view and what it contains, never for the always-masked kinds. An Android window with `FLAG_SECURE` gives one `window` mask over the whole image.
- The masks are found from the view tree before and after the pixels are read. If they differ, or anything fails, the error is recorded without a screenshot.
- Native capture serves native and React Native apps: Android reads the window with `PixelCopy` (Android 8 and later), iOS draws the key window's hierarchy. Flutter captures in Dart from the `MonitorScreen` widget and hands the masked image to the core, and the native capture is off in Flutter apps.
- The image waits in `attachments/` as `<time>-<id>-<recordId>.jpg`, at most 5 files: a sixth replaces the oldest. It is sent after its record was accepted, and deleted on any final answer, after 7 days, on `refused` consent, on `off`, and by `deleteData()`.

### attachments

`POST /v1/monitor/attachments/{id}`, at most 1,048,576 bytes, `Content-Type: image/jpeg`, `Authorization: Bearer <installation token>`. The token names the organization, app and installation; no other identity is sent.

| Answer | Meaning |
|---|---|
| `202` | Stored for processing. The device deletes the file. |
| `400` | Not a JPEG, or malformed. Delete. |
| `401` | No valid token. Keep the file, call `config`, retry later. |
| `404` | No open slot for this ID and installation: the record was never accepted with it, the image was already sent, the error was not kept, or the slot expired. Delete. |
| `409` | Refused: the app's screenshot option or monitoring is off, or its attachment cap is spent. Delete. |
| `413` | Over the size limit. Delete. |
| `429` | Nothing is sent before `Retry-After`. |
| Anything else | Try later, with the records backoff. |

The server:

1. Applies the address limit before the body is read and 10 calls a minute per installation after.
2. Opens a slot when it accepts an error record whose `screenshot` it keeps; a slot lasts 7 days and takes one upload.
3. Checks the token, the JPEG signature, the app's state and its cap (1 GiB of stored screenshots over 14 days), and fills the slot in the same statement that checks it is open.
4. The worker decodes the image with limits (at most 1,280 by 1,280 pixels, and the size the record declared), draws it again as a new JPEG with no metadata, and stores it in the monitoring bucket. An image that fails is rejected and never stored.
5. A slot whose error the worker didn't keep is deleted. A stored screenshot is deleted after 14 days, with its installation's data, by the app's purge, and with the app or organization.

The console shows a screenshot to members with `monitoring.sensitive`; each read is audited. It is sent to the browser as bytes inside an RPC answer, never as a page the browser could open.

## Frames

Added in A5 (2026-12-31). With the `video` option an error can carry the masked screen over the 30 seconds before it: at most one frame a second, and only when the screen changed. They are separate JPEG frames, never a video file encoded on the device.

### On the record

```json
"frames": { "id": "0194…", "items": [ { "t": 28000, "width": 216, "height": 480 }, { "t": 3000, "width": 216, "height": 480 } ] }
```

| Member | Rule |
|---|---|
| `id` | UUIDv7 made on the device, not the record's or the screenshot's ID. |
| `items` | 1 to 30 frames, oldest first. `t` is how many milliseconds before the error the frame was taken, 0 to 30,000, strictly falling. `width` and `height` are 1 to 480. |

A malformed `frames` member makes the record invalid. The server removes it (and keeps the record) when the app's video option is off or the batch has no valid token. Frames carry no masks of their own: the outline belongs to the screenshot.

### On the device

- The same rules as a screenshot decide whether frames are taken: the embedded file and the saved answer allow `video`, consent is `granted`, and the app called `startCapture()`. The frame ring runs only while the app is in the foreground, and stops on `stopCapture()`, `off`, refused consent and `deleteData()`.
- Each second the core captures and masks the screen at most 480 pixels on its longer side. A frame identical to the one before it is not kept. The ring holds the frames of the last 30 seconds, at most 30, in memory only.
- At an error the core takes the ring's frames, names them in the record, and keeps the bundle as `attachments/<time>-<id>-<recordId>.frames` next to screenshots (the 5-file limit counts both). A fatal error writes it before the process ends. The ring is then emptied.
- Flutter keeps its ring in Dart and hands the frames over with the error; the native ring is off in Flutter apps.

### The upload

The same `attachments` call, with `Content-Type: application/vnd.patchpilot.frames` and at most 2,097,152 bytes. The body is each frame in order, every one a 4-byte big-endian length followed by that many bytes of JPEG. The answers are those of a screenshot; a body that doesn't split into exactly the frames the record named is still `202`, and the worker rejects it.

The worker checks the count and each frame's size against the record, draws every frame again, and stores the bundle in the same format. Frames are kept, purged and deleted with screenshots, and count against the same cap.

## Replay

Added in S10 (ADR-0056). When the config answer's `capture.replays` is above 0 and `video` is allowed, the core draws each session once: it is recorded when a random number is below the rate. A recorded session keeps the frame ring's frames (see "Frames": masked, one a second at most, 480 pixels on the longer side, repeats skipped) and sends them as segments.

```json
{ "id": "0194…", "kind": "replay", "time": 1798675230000, "session": 0, "segment": 0,
  "frames": { "id": "0194…", "items": [ { "t": 29000, "width": 216, "height": 480 }, { "t": 0, "width": 216, "height": 480 } ] } }
```

| Member | Rule |
|---|---|
| `segment` | 0 to 59, counting within the session: at most 30 minutes. |
| `frames` | As an error's `frames`: 1 to 30 frames, `t` milliseconds before the record's `time`, strictly falling. |

A segment is sent at 30 frames or 30 seconds, when the app goes to the background, and never while frames aren't allowed. The bundle follows on the `attachments` call as `Content-Type: application/vnd.patchpilot.replay`, in the frames format, at most 2,097,152 bytes, with the answers of a screenshot. The server opens a slot only for a verified installation of an app with video on and a rate above 0; an upload is refused with `409` when either is off or the app's replay cap (by plan, over 14 days) is spent. Segments are drawn again, kept 14 days and read in the console with `monitoring.sensitive`.

Flutter records in Dart: at each frame tick the wrapper asks `replayActive()` and hands the frame to `addReplayFrame()`.

## Exit records

Added in B1 (2027-01-01). Android 11 and later keep a reason for each of an app's recent process deaths (`ApplicationExitInfo`). The Kotlin core reads them at the next start and turns three of them into error records for the session the dead process ran:

| Reason | `mechanism` | Exception sent | Report |
|---|---|---|---|
| `REASON_ANR` (Android 11 and later) | `osAnr` | type `ApplicationNotResponding`, language `jvm` | `anr`: the trace text of every thread |
| `REASON_CRASH_NATIVE` (Android 12 and later) | `osCrash` | type `NativeCrash`, language `native` | `tombstone`: the OS tombstone, protobuf |
| `REASON_CRASH` | `osCrash` | type `JavaCrash`, language `jvm` | none |

The exception carries the exit's description as its `message` and no frames; the server fills the frames in from the report. The record's `time` is the exit's time, its session the dead process's session, and it carries that session's steps. A `crashed` session record (`abnormal` for an ANR) follows it.

### On the device

- At each session start the core writes the session's ID (36 bytes) as the process state summary (`setProcessStateSummary`). At the next start it reads the newest 16 exits, and takes an exit only when it is newer than the last exit it handled and its summary names the session saved in `session.json`. The last exit's time is saved in `state.json` as `exitSeen`, so each exit is taken once.
- `REASON_CRASH` is skipped when the core already wrote a fatal error for that session: the JVM handler or a wrapper saw the crash. This is the de-duplication rule in "Grouping", applied on the device.
- The report is read from `getTraceInputStream()`: at most 2,097,152 bytes, cut at that size for an ANR trace (the main thread comes first), and dropped when a tombstone is longer. It waits in `attachments/` as `<time>-<id>-<recordId>.anr` or `.tombstone` and is sent like a screenshot, after its record was accepted. Reports count toward the 5-file limit but never wait for `startCapture()` or a capture option: they are the crash itself.
- Exits are read only while consent isn't `refused` and monitoring is on.

### On the record

```json
"report": { "id": "0194…", "kind": "tombstone" }
```

`id` is a UUIDv7 made on the device, `kind` is `anr` with `osAnr` or `tombstone` with `osCrash`. Any other combination, or `report` from a platform other than `android`, makes the record invalid. The server removes the member (and keeps the record) when the batch has no valid token.

### The upload

The `attachments` call with `Content-Type: application/vnd.patchpilot.anr` or `application/vnd.patchpilot.tombstone`, at most 2,097,152 bytes. The answers are those of a screenshot, except that a report is accepted whatever the app's capture options say, and doesn't count against the attachment cap.

### On the server

The error waits in the inbox until its report has arrived, at most 10 minutes after the error did. The worker then parses the report under size limits and deletes it. Only what is described here is kept; registers, memory near them, open files, the log buffer and every other part of a report are never stored.

- `anr`: each thread block of the trace (`"name" prio=… tid=… State`) becomes a thread with its Java frames (`at class.method(File.java:12)`) and native frames (`native: #00 pc 0000… /path/lib.so (function+12) (BuildId: …)`), at most 64 threads of 50 frames. The thread named `main` is failing, and its frames become the exception's.
- `tombstone`: each thread becomes a thread of native frames; the crashing thread is failing and its frames become the exception's. The exception's type becomes the signal's name (`SIGSEGV`) and its message the signal code, the fault address when there is one, and the abort message.
- A native frame has `address` (the absolute program counter) and `image`, an index into `images` built from the frames' files and build IDs, with `base` the address minus the frame's offset in its file. `inApp` is true for a file under `/data/app/`.
- A report that doesn't parse leaves the error as the device sent it. So does a report that never arrives.

### iOS crashes and hangs

Added in B2 (ADR-0054). On iOS 14 and later the Swift core subscribes to MetricKit and, when it delivers diagnostics of past processes (usually at the next launch), records:

| Diagnostic | `mechanism` | Exception |
|---|---|---|
| `MXCrashDiagnostic` | `osCrash` | type the Objective-C exception name, else the signal (`SIGSEGV`…), else the Mach exception (`EXC_BAD_ACCESS`…), else `AppCrash`; message the exception's message or the termination reason |
| `MXHangDiagnostic` | `osHang` | type `AppHang`, message "The main thread was blocked for" the hang's duration |

The attributed thread's frames (innermost first, at most 50) are the exception's `native` frames, the other threads (at most 20) go in `threads`, and each binary is an `images` entry with its UUID (32 lowercase hexadecimal digits), name, and base (a frame's address minus its offset into the binary). A frame is `inApp` when its binary is the app's executable or a framework in the app bundle. `handled` is false.

The core keeps its last 10 sessions and puts each diagnostic under the newest one that started before the payload's end time (else the current session), with that time, no earlier than the session's start. A crash is followed by a `crashed` session record for that session, and is skipped when a wrapper already recorded a fatal error for it.

## Device SDK

Added in A1 slice 3 (2026-12-30). The Kotlin core (`sdk/kotlin/monitor`, Android and the JVM) and the Swift core (`sdk/swift`, target `PatchPilotMonitor`) follow these rules; the React Native and Flutter wrappers call them.

### Embedded file

`PatchPilotMonitor.embedded.json`, written by `patchpilot monitor embed` and shipped in the app (Android assets, the iOS main bundle):

```json
{
  "format": 1,
  "ingestUrl": "https://ingest.example.com",
  "organizationId": "…", "appId": "…", "platform": "android", "channel": "production",
  "capture": { "screenshot": false, "video": false, "taps": false }
}
```

Every member is required and unknown members are refused. `ingestUrl` is `https`, or plain `http` only to the device's own loopback (`127.0.0.1`, `localhost`, `[::1]`), with no user info. A missing or invalid file means the core does nothing. `capture` says what this build allows; the server's answer can only narrow it.

### Storage

Everything lives in one directory the platform leaves out of backups: Android's no-backup files directory, and on iOS Application Support, excluded from backup and protected until first unlock. Files are written whole and renamed into place.

- `state.json`: the installation ID, consent, the saved config answer and when it was fetched, the start-up counter, the `dropped` counts not yet accepted, and `deletePending` (the old installation ID and its token) while a delete waits.
- `session.json`: the current session entry, saved when the session starts and whenever its code changes, so a crash right after start still names the code that ran.
- `queue/`: one file per record, named by its time and ID, holding the record and its session entry.
- `timeline`: the last steps, one line each with a CRC-32 in front, appended in batches; at most 200 lines before it is rewritten with the last 100.
- `attachments/`: screenshots and frame bundles waiting to be sent (A4, A5).

The installation ID is 16 random bytes in base64url without padding. It lasts until the app's data is cleared or a delete is accepted.

### Queue and sending

- At most 1,000 records and 4 MiB. When a new record doesn't fit, the oldest log goes first, then the oldest record of any kind, each counted as `queueFull`. A record older than 7 days is deleted and counted as `expired`.
- Sends at start once the config is known, when the app goes to the background, when 30 records wait, and at once after an error. One request at a time.
- A batch takes records oldest first while it stays within 100 records, 16 sessions and 262,144 bytes.
- `202`: the batch's files are deleted and its `dropped` counts subtracted. `400` and `413`: the batch is deleted. `429`: nothing is sent before `Retry-After`. Anything else, including no answer: the batch stays and the next send waits 30 seconds, doubling to at most an hour.
- `config` is called at start when the saved answer is missing or more than an hour old, and again when a `records` answer reports a different `monitoring` state.
- `deleteData()` deletes the queue, timeline and session files at once and saves `deletePending`. The `delete` call goes first: at once, at every start and before every send, with the same backoff as records (a `429` waits for `Retry-After`). While it is pending nothing else is sent, `config` only to get a missing token. On `202` (and on `400`, which a retry can't fix) the core makes a new installation ID, drops the saved answer and its token, and clears `deletePending`; the next `config` call then gets a fresh token for the new ID. Records collected after `deleteData()` belong to the new installation and wait for that. Consent is kept, and a delete is allowed in every consent and monitoring state.

### Consent

`pending` is the default. Pending records are kept, never sent, and deleted after 7 days. `granted` sends them. `refused` deletes the queue, counts the deleted records as `consentRefused`, and collects nothing more until consent changes. Consent is saved.

### Sessions and errors

- A session starts when the process first reaches the foreground, or on return after more than 30 seconds in the background; the second case first records `ok` for the old session with its foreground time as `durationMs`. Work that never reaches the foreground gets a session entry with `foreground` false and no `started` record.
- An uncaught JVM exception (Kotlin core) is written as an error with `mechanism` `jvmUncaught` and `handled` false, then a `crashed` session record, both before the previously installed handler runs. A wrapper reports its own fatal errors the same way.
- An error within 5 seconds of start has `launchCrash` true. On the next start the core waits up to `launchCrashWaitMs` for such an error to be sent.
- The start-up counter goes up when a start begins and back to 0 when it ends. A start that finds it at 3 or more for the same app version does nothing.
- A debug build collects nothing unless the app passes `sendDebug` to `start`; its sessions then carry `code.debug` true.

### API

The same names in Kotlin and Swift; the wrappers mirror them.

| Call | Does |
|---|---|
| `start(options)` | Reads the embedded file and saved state, applies the saved answer, installs the handlers. Options: `sendDebug`, `appPackage` (Kotlin, for `inApp`), `nativeScreenshots` (default true; the Flutter wrapper sets false), `accessibilityContext` (default false; since U2, see "Contexts"). |
| `setConsent(pending \| granted \| refused)` | As above. |
| `log(severity, body, attributes)` | A log record, and a `log` step. |
| `addStep(body)`, `addScreen(name)` | A `step` or `screen` step. |
| `captureError(error)` | A handled error from a Throwable (Kotlin) or Error (Swift), with its causes. |
| `captureException(exceptions, handled, mechanism, rawTrace, fatal, screenshot)` | For wrappers: an error already in protocol form. `fatal` also records `crashed` and returns only once both are written. `screenshot` (since A4) is an image the wrapper captured and masked, with its masks; the core re-encodes it. |
| `setUser(id)` | Errors carry `user.id` until it is set to null. |
| `setCode(updateId, bundleDigest, dartBuildId)` | Updates the current session's code. |
| `sendTestError()` | A handled error of type `PatchPilotTestError` with the fingerprint `patchpilot-test-error`, sent at once. The console's setup checklist looks for it. |
| `deleteData()` | Deletes what the device holds and asks the server to delete this installation's data (see "Queue and sending"). Works in every consent and monitoring state. |
| `flush()` | Sends now. |
| `startCapture()`, `stopCapture()` | Since A4. Allows or stops screenshots for this process, within what the build, the console and consent allow. Off at start. |
| `mask(view)`, `unmask(view)` | Since A4, Kotlin and Swift. Masks a view whole, or lifts the default masking for it and its children. Flutter has the `MonitorMask` and `MonitorUnmask` widgets. |
| `addTap(target)` | Since U5. A `tap` step when the taps option is on, and a `ui.action` span (see "Traces"). `target` is a label, never typed text; it goes into the span's description only when the taps option is on. |
| `increment(name, value, tags)`, `distribution(name, value, unit, tags)`, `gauge(name, value, unit, tags)` | Since S8. A `metric` record, with consent granted; `increment` adds 1 by default. |
| `captureFeedback(message, name, email, errorId)`, `lastErrorId()` | Since S11. A `feedback` record; `lastErrorId()` is the last error's ID, kept across a crash so a dialog at the next start can name it. |
| `recordHttp(method, host, path, status, startMs, durationMs, failure)` | Since U5. A finished HTTP call as an `http.client` span. `status` is null when no response came; `failure` is then `cancelled`, `timeout` or another reason. The core removes the path's query and fragment. |

### Traces

Since U5 (ADR-0045). The core keeps one trace at a time and decides whether to send it when it starts, at the saved answer's `capture.traces`.

- `addScreen` ends the current trace and starts one whose `ui.load` root span is the screen. Going to the background ends the trace; returning to the foreground starts a new one for the same screen.
- `addTap` opens a `ui.action` span under the root, ending the previous one.
- `recordHttp` adds an `http.client` span under the action when the call started within 1 second of the tap, else under the root.
- The root and an action last until the last HTTP call that started within 1 second of them ends; with none, 0 ms. They are written when the trace ends.
- A log or an error written inside a trace carries `trace`: the action within 1 second of its tap, else the root. An unsampled trace sends no spans but its logs and errors still carry its IDs.
- Wrappers: Swift has `PatchPilotMonitor.data(for:session:)` over URLSession; React Native has `Monitor.fetch`. Kotlin (OkHttp) and Flutter (`package:http`) apps call `recordHttp` from an interceptor or client of their own; each README shows one.

## Vector classes

Decoder: `size`, `parse`, `protocol`, `target` at batch level; per-record outcomes `accepted`, `invalid`, `duplicate`, `refused`. Strings: replacement and removal of characters, cutting. Redaction: a record and its redacted form, including every example named above. Grouping: the rules (anonymous names, wrapper frames), message normalizations, errors and their three hashes, and sequences of errors with the issue each joins.
