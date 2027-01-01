# Sentry-style Stability: screens, data and order

Status: draft, 2027-01-01, for founder review. Asked for on 2027-01-01: "details and issue screen I want exact same like Sentry … breadcrumbs, stack trace, logs list, trace preview, tags, contexts, packages, SDK, event grouping … also check list fields … I want full look like Sentry: issues full, explore, dashboard, monitors, everything."

This plan sits on top of `sentry-parity.md` (the feature catalog, S1 built). It is about the screens: what each one shows, in what order, and which data PatchPilot must start collecting to fill them.

## What "exact same" means here

Layout, section order, information density, controls and interactions follow Sentry's issue list, issue page, Explore, Dashboards and Monitors closely. PatchPilot keeps its own name, logo, colours, type and icons (DESIGN.md): Sentry's brand (its purple palette, logo, illustrations and product names) is its trade dress, and copying it would make PatchPilot look like a clone in a customer's eyes and invite a legal complaint. **Founder decision, 2027-01-01:** "their layouts, our brand": monitoring screens follow Sentry's layout and OTA screens Shorebird's, all in PatchPilot's own brand. The OTA side counts as complete; PatchPilot is both products in one, and U1 starts next, with a preview first.

## What Sentry's issue page holds for the app looked at

Read 2027-01-01 from the latest event of one of the ten issues: entries `exception` and `breadcrumbs`; 275 packages (the app's dependencies with versions); contexts `app` (build, identifier, memory, start time, in foreground, view names), `device` (arch, battery, charging, family, free and total memory, locale, model and model ID, orientation, processor count, screen size, simulator, thermal state), `os` (build, kernel, name, rooted, theme, version), `culture` (locale, time zone, 24-hour clock), `accessibility` (bold text, high contrast, reduced motion and others), `dart`, `flutter` (compiler, flavor, lifecycle state), `trace` (trace and span ID); about twenty tags; the SDK name and version; grouping config; previous and next event IDs.

## The issue page, section by section

Order follows Sentry's. "Have" is what PatchPilot can show today; "Needs" is new collection or storage.

| Part | Shows | Have | Needs |
|---|---|---|---|
| Header | Type, culprit, level, state, priority and assignee controls, Resolve and Archive with their conditions, bookmark, share, subscribe; event and user counts; first and last seen with their releases; a 24-hour and 30-day event chart with release markers | Most (S1) | Level on issues; subscriptions; release markers |
| Event bar | Recommended, latest, oldest event; previous and next; event ID and time; All events tab; environment and period filters | Latest, older and newer | Recommended event (the most complete recent one), oldest, environment filter |
| Jump bar | Links to every section below, sticky | None | Console only |
| Highlights | Pinned tags and contexts the team picks per app | None | Per-app highlight settings |
| Stack trace | Exceptions with the chain; most relevant or full stack; raw, unsymbolicated, minified, newest-frame-first switches; frame source and copy | Chain, frames, source (A2, A3) | View switches; raw text per platform |
| Threads | Crashed thread first, thread picker | Threads list (B1) | Picker in the stack section |
| Breadcrumbs | A timeline with an icon per type (navigation, http, user, lifecycle, connectivity, orientation, log), level, time relative to the error, search and type filter, full-list drawer | Steps with search and filter (S1) | Levels on steps; orientation, device events, navigation from and to; the timeline look |
| Logs | The session's log lines around the error, linked | Logs stored, unseen | S3 Logs |
| Trace preview | The trace the error happened in: the screen load and HTTP spans around it, a waterfall | None | S5 tracing (spans from the SDK) |
| Screenshot and frames | Masked screen and the seconds before | Done (A4, A5) | — |
| Tags | Every tag of the event in a grid; each opens its distribution for the issue | Breakdown (S1) | Event tag grid; tag detail page |
| Contexts | Cards for app, device, OS, culture, accessibility, runtime, user, trace, framework | Part of app, device, state | SDK collects the missing fields (U2) |
| Packages | The app's dependencies and versions | None | SDK sends the list once per build (U2) |
| SDK | Name, version, integrations | Name and version | Integrations list (U2) |
| Event grouping | Which hash grouped it (app, system or value), the frames and fields that counted, the rule that applied | Hashes stored per issue | Store the grouping detail per event (U1) |
| Activity sidebar | Comments, changes, seen by, participants | Activity (S1) | Seen by, participants, subscriptions |
| Tabs | Details, Events, Replays, Tags, Similar, Merged, User feedback | Events, similar (S1) | Merged list, tag pages; replays S10; feedback S11 |

## The Issues list

| Part | Sentry | Have | Needs |
|---|---|---|---|
| Page filters | App, environment, period, shared by every screen | App in the URL, period on the list | Environment (channel) and period as page filters |
| Views | Tabs: Prioritized, For review, Regressed, Escalating, Archived, and saved views | Saved searches in a menu (S1) | Saved searches as tabs, default views |
| Search | One query box with tokens (`is:unresolved assigned:me level:error release:4.2.0 device.model:"Pixel 8"`), suggestions and autocomplete of tag values | Text search plus filters (S1) | A query language, parser, suggestions (U3) |
| Columns | Issue (type, culprit, short ID, level, unhandled, state icons), graph with 24h or 14d, events, users, priority, assignee | Most; installations for users | Level, unhandled icon, 24h graph, assignee avatar |
| Bulk bar | Resolve, archive, merge, mark reviewed, assign, more | Resolve, ignore, merge, assign (S1) | Mark reviewed (needs "for review") |

## Explore, Dashboards, Monitors

- **Explore**: one query builder over errors, logs, sessions and spans: visualise (count, rates, percentiles), group by any field or tag, filter with the same query language, chart over time, table below, save as a query or a dashboard widget. Needs a query engine over the stored tables with limits per plan (U6).
- **Dashboards**: a grid of widgets (number, line, area, bar, table) built from Explore queries; templates for mobile session health, mobile vitals and errors overview; per-dashboard filters; edit, duplicate, share inside the organization (U7).
- **Monitors**: alert rules on issues (new, regressed, escalating, frequency, priority) and on numbers (crash-free rate, error count, app start), with thresholds and quiet periods, sent to email, webhooks, Slack and others; a history of each rule's firings; release guardrails (U8, was S4). Server-side Sentry monitors (cron and uptime) don't apply to apps and are left out.

## Order

| Phase | Builds | Depends on |
|---|---|---|
| U1 Issue page (built 2027-01-01) | Header, event bar, jump bar, highlights, stack trace views, breadcrumbs timeline, tags grid, contexts cards, SDK, event grouping (stored per event), activity sidebar, tabs, all on today's data | S1 |
| U2 SDK data (built 2027-01-01) | Kotlin, Swift, Flutter and React Native send the missing contexts, step levels and kinds, the packages list once per build, SDK integrations; spec and vectors first | U1's empty sections show what is missing |
| U3 Issues list (built 2027-01-01) | Page filters, view tabs, the query language with suggestions, columns, review state | U1 |
| U4 Logs on the issue (built 2027-01-01) | S3 (Logs product) and the issue's log section | S3 |
| U5 Trace preview (built 2027-01-01) | S5 tracing in the SDKs and the waterfall | S5 |
| U6 Explore (built 2027-01-01) | Query engine and builder | U3's query language |
| U7 Dashboards (built 2027-01-01) | Widgets and templates | U6 |
| U8 Monitors (built 2027-01-01, awaiting review) | Alert rules, channels, history, guardrail | U6 for metric alerts |

Each phase ends at a gate with tests, a browser check of every changed screen at desktop and phone widths, and a stop for review. Before building U1, U3, U6, U7 and U8, the founder sees a layout preview of each screen.
