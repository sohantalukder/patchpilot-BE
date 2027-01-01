# Sentry parity: what Stability still lacks

Status: draft, 2027-01-01, for founder review. Asked for on 2027-01-01: "see what things Sentry does … I want those things in our site".

## How this was made

A read-only look at a Sentry organization the founder gave access to (one Flutter app, Sentry Flutter SDK 9.30). Only which features hold data was looked at: issue fields and states, event entries, contexts, tag keys, breadcrumb categories, release health fields, replays, logs and their attributes, span operations, alert rules and the built-in dashboards. No error text, user or device value from it was copied here or into PatchPilot. The console's look stays PatchPilot's own: features are matched, never Sentry's layout or wording.

## What the Sentry app used

- Issues with a priority (high, low), a sub-state (new) and unhandled flags; a culprit, a permalink, a share ID, an assignee field, bookmarks, comments, replay IDs and a trace ID on each issue.
- Events with the exception, breadcrumbs (`navigation`, `http`, `ui.lifecycle`, `device.connectivity`, `started`) and eleven contexts: app, device, os, culture (locale, time zone), accessibility, dart, flutter, trace. About twenty tag keys, among them device class, device family, rooted, release, dist, environment and user.
- Releases with health: crash-free sessions and users, adoption, sessions crashed and errored, session duration p50 and p90, totals over 24 hours.
- Session replays linked to errors, with counts of errors, warnings and dead and rage clicks.
- Logs with severity, message and attributes (device, OS, release, user, replay and span IDs).
- Spans: cold app start, screen load and initial display, HTTP client calls.
- Issue alert rules ("high priority issues"), and built-in dashboards for mobile session health and mobile vitals.

## The issue page, issue by issue

All ten of the app's issues were opened one by one (2027-01-01). What every issue page carries, and how Stability's compares:

| Sentry issue page | In the ten issues | Stability's issue page |
|---|---|---|
| Header: title, culprit, level, priority, sub-state, first and last seen with the release each was seen in, event and user counts, 24-hour and 30-day graphs | Every issue; nine `error`/high/new, one `info`/low/new | Type, message, culprit, state, first and last seen with app version, events, installations, daily chart. No level, priority or sub-state; no 24-hour view |
| Highlights and a tag breakdown: top values of about twenty tags (release, dist, environment, OS, device, device class and family, rooted, user, SDK) | Every issue | Facts of one event only; no breakdown across events |
| Stack trace: in-app frames, source context, raw and full views | Every error | The same, with folded library frames and source from maps (A3) |
| Breadcrumbs, searchable and filterable by type: `http`, `ui.lifecycle`, `navigation`, `device.orientation`, `device.connectivity`, `app.lifecycle`, `device.event`, `started` | 7 to 100 per event | Steps, up to 100, not searchable or filterable; no orientation or device-event steps |
| Contexts: app, device, OS, culture (locale, time zone), accessibility, Flutter and Dart versions, trace | Every event | Device, app and state facts; no locale, time zone, accessibility or framework versions |
| User: ID and country | Every event (country on all ten) | User ID hash for `monitoring.sensitive`; country is collected for Insights but not shown on an event |
| Event navigation: oldest, latest, recommended; an Events tab listing every kept event | Single-event issues had none to move to | Latest event only; plan §7's older and newer event not built |
| Activity: first seen, state changes, comments, assignee; seen by | "First seen" only | Nothing |
| Related: trace, replays, attachments, similar and merged issues, user feedback | Trace on every event; no replays, attachments or feedback | Screenshot and frames; nothing else |
| Message issues: `captureMessage` at a level, grouped like errors | One `info` issue | A log record, never an issue |

What this adds to S1: level and priority from the event (Sentry puts handled errors at high), the tag breakdown, event navigation and an Events list, searchable and filterable steps, and the activity list. S6 gains locale, time zone, accessibility and framework versions, and orientation steps. A message issue (an app reporting a message at a level, grouped like an error) is a new protocol member and goes to S6.

## Where Stability stands

Built (A0 to A5, B1 awaiting review): errors grouped into issues with resolve, ignore and regression; steps before the error; device and app details; masked screenshot and the 30 seconds of frames before an error; readable JavaScript, Java and Kotlin, native and obfuscated Dart; Android ANRs and native crashes; installations and their sessions; a new-issue email; sampling, caps, consent, redaction and deletion. Sessions and logs are already collected but not shown.

## Gaps, in the order proposed

| Phase | Gap | Sentry has | Stability has | Already planned as |
|---|---|---|---|---|
| S1 | Issue triage (full list in the catalog) | Priority, sub-states (new, ongoing, escalating, regressed), assignee, comments and activity, archive until a condition, resolve in the next release, merge, search and sort, tag breakdown per issue | Three states and a regression time | partly in plan §7 (bulk resolve) |
| S2 | Release health | Crash-free sessions and users per release, adoption, session length | Sessions stored, not shown | B3 |
| S3 | Logs | Searchable logs with attributes, linked to errors | Logs stored, not shown | C1 |
| S4 | Alerts | Rules with conditions (new, regressed, escalating, frequency, priority) and actions (email, Slack, webhook); alerts on crash-free rate | One new-issue email | C2, C3 |
| S5 | Mobile vitals | Cold and warm app start, screen load time, slow and frozen frames, HTTP timing | None | Release 4 |
| S6 | More context | Locale, time zone, device class, accessibility settings, connectivity crumbs | Built 2027-01-01 (ADR-0051): messages, extra data, view hierarchy, country, device class, connectivity steps, scrubbing rules, app attachments, Dart obfuscation maps | none |
| S7 | Code links | Suspect commits, code owners, issue tracker links (GitHub, Jira) | Built 2027-01-01 (ADR-0052): code mappings, release commits from CI, suspect commits, ownership rules with auto-assign, prefilled tracker links and issue links; no OAuth integrations | Release 4 (tracker links) |
| S8 | Ad-hoc queries and dashboards | Explore and custom dashboard widgets over errors, sessions, logs, spans | Explore (U6) and dashboards (U7); custom metrics built 2027-01-01 (ADR-0053) | none |
| B2 | iOS crashes | Native iOS crashes and hangs | Built 2027-01-01 (ADR-0054): MetricKit crashes and hangs, dSYM line tables; awaiting the device test (`docs/plans/b2-device-test.md`) | B2 (unchanged) |

Each phase ends at a gate with tests and a stop for review, like Release 1.

## Formerly not planned, now in

Plan §11 left continuous replay, in-app feedback and AI explanations out on 2026-12-29. On 2027-01-01 the founder asked for every Sentry feature ("add every thing … complete app monitoring tool"), so they are phases S10 to S12 below. Two need a decision before their slices start, not before planning: replay's storage per app and price, and which AI provider sees error data (a paid, outside service).

## The full catalog

Every Sentry capability that applies to monitoring mobile apps, and where PatchPilot stands. "Platform" means PatchPilot already has it outside Stability (the OTA side), to reuse. Server-only Sentry products (cron monitors, uptime checks, web vitals, backend database and queue views) are left out: Stability monitors apps, and plan §11 keeps server monitoring out.

### Issues

| Capability | PatchPilot | Phase |
|---|---|---|
| Grouping by stack, fingerprints from the app | Done (A2) | — |
| Server-side grouping rules and stack trace rules per app (which frames count, custom fingerprints by type or message) | None | S1 |
| Merge and unmerge issues; similar issues | Merge allowed by the spec, not built | S1 |
| Priority (high, medium, low) | Done (S1.1) | — |
| Sub-states: new, ongoing, escalating, regressed | Done (S1.1) | — |
| Resolve, ignore, reopen; bulk | Done (A2) | — |
| Resolve in the next release; archive until escalating, N events, N installations or N days | None | S1 |
| Assignee (member or team), suggested assignee | None | S1 |
| Ownership rules: path or module to member or team, auto-assign | None | S7 |
| Comments, activity history, seen by, subscriptions | None | S1 |
| Bookmarks and saved searches | None | S1 |
| Search language over type, message, culprit, tags; sort by last seen, first seen, events, installations, priority | Filters only | S1 |
| Tag breakdown per issue; events list; oldest, latest, older, newer event | None | S1 |
| Public share link of one event, with sensitive fields removed | Share link for members only | S1 |
| Issue types beyond errors: ANR (B1), app hang (B2), slow and frozen frames, main-thread I/O and decoding, N+1 network calls | ANR only | S5, B2 |

### Event data

| Capability | PatchPilot | Phase |
|---|---|---|
| Exception, cause chain, threads, stack with source context | Done (A2, A3, B1) | — |
| Breadcrumbs, searchable and filterable | Steps, not searchable | S1 |
| Contexts: device, OS, app (done); locale, time zone, accessibility, orientation, framework versions | Partly | S6 |
| User: ID (hashed, done), country on the event | Country not shown | S6 |
| Custom tags and extra data | Tags done; extra data none | S6 |
| Screenshot at error (done), view hierarchy | Screenshot with outline (A4) | S6 |
| Attachments the app adds (a file or log) | None | S6 |
| Message issues (`captureMessage` at a level) | None | S6 |
| Readable code: source maps, R8, native, obfuscated Dart (done), dSYM, Dart obfuscation map for type names | dSYM and Dart map none | B2, S6 |

### Releases

| Capability | PatchPilot | Phase |
|---|---|---|
| Crash-free sessions and users per release, sessions crashed, errored, abnormal | Sessions stored | S2 |
| Adoption, release stages (adopted, low adoption, replaced), compare two releases | OTA Insights has adoption | S2 |
| Session length p50 and p90; new issues per release | None | S2 |
| Commits and deploys per release, suspect commits | OTA releases and deployments exist | S7 |
| Mobile build distribution and size analysis | Size analysis built 2027-01-01 (ADR-0055); distribution stays with the stores (P10) | S9 |

### Performance

| Capability | PatchPilot | Phase |
|---|---|---|
| Cold and warm app start, screen load (initial and full display) | None | S5 |
| Slow and frozen frames, frame delay per screen | None | S5 |
| HTTP client spans, timing and failure rate by host and path | HTTP steps only | S5 |
| Traces and spans across a screen load, user interaction spans | None | S5 |
| Profiling (UI and continuous) | UI profiling on Android built 2027-01-01 (ADR-0058); iOS, Dart and Hermes frames and continuous profiling not yet | S13 |
| Custom metrics from the app (counters, distributions) | None | S8 |

### Replay, logs, feedback

| Capability | PatchPilot | Phase |
|---|---|---|
| Masked screen and 30 seconds before an error | Done (A4, A5) | — |
| Continuous session replay with masking, taps, rage and dead taps, linked to errors and logs | Built 2027-01-01 (ADR-0056): masked-frame replay of sampled sessions, linked to errors; no rage or dead taps yet | S10 |
| Logs: search, attributes, severity, live tail, link to the session and error | Stored, not shown | S3 |
| In-app feedback form, crash report dialog, feedback inbox, feedback on an issue | Built 2027-01-01 (ADR-0057) | S11 |

### Alerts and notifications

| Capability | PatchPilot | Phase |
|---|---|---|
| New-issue email | Done (A2) | — |
| Rules: new, regressed, escalating, priority, frequency (N events or installations in a window), filters by tag, version, platform | None | S4 |
| Metric alerts: crash-free rate, error count, app start time, with thresholds or anomaly detection | None | S4 |
| Actions: email, webhook (platform), Slack, Microsoft Teams, Discord, PagerDuty, Opsgenie | Email, webhooks | S4 |
| Per-member notification settings, digests, weekly report email | Email alert settings | S4 |
| Spike protection, quotas, rate limits per app | Daily caps | S4 |
| Release guardrail: pause an OTA rollout on a crash-free drop | Planned C3 | S4 |

### Explore, dashboards, AI

| Capability | PatchPilot | Phase |
|---|---|---|
| Query builder over errors, sessions, logs, spans; saved queries | None | S8 |
| Dashboards with widgets (number, line, bar, table), templates for mobile health and vitals | OTA Insights only | S8 |
| AI root cause and suggested fix | None | S12 |

### Integrations and settings

| Capability | PatchPilot | Phase |
|---|---|---|
| GitHub, GitLab, Bitbucket: commits, code mappings, links from frames to source, PR comments | None | S7 |
| Jira, Linear, GitHub Issues: create and link issues | None | S7 |
| Slack, Teams, Discord, PagerDuty | None | S4 |
| Environments (channels), inbound filters by version, error message or device | Channels; stop by version (A1) | S4 |
| Data scrubbing rules the customer writes; IP scrubbing | Built-in redaction, IP option | S6 |
| Debug file and symbol pages, missing-file warnings | Symbol list (A3, B1) | B2 |
| Usage and quota pages | OTA billing usage | S4 |
| Teams, roles, SSO, audit log, API tokens, CLI, MCP server | Platform | — |

## All phases, in order

| Phase | Customer gets |
|---|---|
| S1 | Issue triage (slices below) |
| S2 | Release health (was B3); built 2027-01-01, awaiting review |
| S3 | Logs (was C1) |
| S4 | Alerts, notifications, integrations for chat and paging, guardrail (was C2, C3) |
| S5 | Mobile vitals and performance issues; built 2027-01-01, awaiting review and the device test (`docs/plans/s5-device-test.md`) |
| S6 | More context, view hierarchy, attachments, message issues, scrubbing rules; built 2027-01-01, awaiting review |
| S7 | Code links, ownership, issue trackers; built 2027-01-01 without OAuth integrations, awaiting review |
| S8 | Explore, dashboards, custom metrics; custom metrics built 2027-01-01, awaiting review |
| B2 | iOS crashes, hangs, dSYMs; built 2027-01-01, awaiting review and the device test (`docs/plans/b2-device-test.md`) |
| S9 | Build size and distribution for monitoring; size analysis built 2027-01-01, awaiting review |
| S10 | Continuous session replay; built 2027-01-01 as masked frames, capped, off by default, awaiting review |
| S11 | In-app feedback; built 2027-01-01, awaiting review |
| S12 | AI root cause; skipped by the founder on 2027-01-01 |
| S13 | Profiling; Android UI profiling built 2027-01-01, awaiting review |

## S1 Issue triage, in slices

1. Priority and sub-states. Priority set when an issue opens (high for errors, crashes and ANRs whether handled or not, as Sentry does; low for test errors), changeable by members with `issues.manage`, and kept once a person sets it. Sub-state worked out from what is stored: escalating when the last hour has at least 10 events and three times the hourly average of the 7 days before, else regressed for 7 days after a regression, else new for 7 days after first seen, else ongoing. Both in the issue list, filters and the issue page.
2. Assignee and activity. Assign to a member or to nobody; a comment thread; an activity list of every state, priority and assignee change with who made it. Audited.
3. Archive with a condition and resolve in the next release: ignore until escalating, until N more events, or for N days; resolved in the next app version, which regresses only on a newer version.
4. Search, sort and bulk actions on the Issues list: text over type, message and culprit; sort by last seen, first seen, events, installations; bulk resolve, ignore and assign.
5. The issue page's evidence: a tag breakdown (top values of app version, build, OS version, device model, channel, country, rooted and custom tags over the kept events), older, newer and oldest event with an Events list, and steps the reader can search and filter by type.
6. Merge two issues (plan §"Grouping" already allows it).
7. Grouping rules per app (frames to ignore or mark in-app, fingerprints by type or message), similar issues, saved searches and bookmarks, and a public link to one event without its sensitive fields.

Layouts are shown to the founder as previews before the list and issue page change (plan §7).
