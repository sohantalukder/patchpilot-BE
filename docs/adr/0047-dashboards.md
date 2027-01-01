# ADR-0047: Dashboards

Status: accepted for review, 2027-01-01. Phase U7 of `docs/plans/sentry-ui-parity.md` (S8's dashboards). Layout preview: the "Dashboard (U7)" frame on the Stability preview canvas.

## Context

Sentry's dashboards are grids of widgets built from Explore queries, with templates for mobile session health and errors, filters that apply to every widget, and editing shared by the team. U6 gave PatchPilot Explore queries with fixed datasets, measures and groups (ADR-0046).

## Decision

1. **A dashboard belongs to an app** and every member who can read monitoring sees it. Members with `issues.manage` (owners, admins, developers, release managers) create, edit, duplicate and delete dashboards; each change is audited (`dashboard.create`, `dashboard.update`, `dashboard.delete`). At most 50 per app.
2. **A dashboard holds** a name (1 to 64 characters), a default period (1 to 90 days) and up to 24 widgets, stored as one JSON array of at most 16 KiB. A widget has an ID, a title (1 to 64 characters), a kind, a width (1, 2 or 4 of 4 columns) and an Explore query without a period: dataset, measure, group and filter. The server checks each widget's query as `RunExplore` would, with the dashboard's period capped to what the dataset keeps.
3. **Kinds:** `number` (the measure over the period, not grouped), `line` (the top groups over time), `bar` (the top 10 groups) and `table` (the top 50).
4. **Widgets run as Explore queries** from the page, one `RunExplore` each, so every widget keeps Explore's limits and timeout. A widget that fails shows its own error; the others still draw.
5. **Filters for the whole page:** period, release, channel and platform. They live in the page URL, not in the dashboard, and add `release:`, `channel:` and `platform:` terms to every widget's filter (keys every dataset has).
6. **Concurrent edits:** a dashboard has a version; a save names the version it was based on and is refused when someone saved in between, so no edit is silently lost.
7. **Templates** are defined in the API: Mobile session health, Errors overview and App performance. Creating from one copies its widgets; the copy is then an ordinary dashboard.
8. **From Explore:** "Add to dashboard" appends the current query as a widget to a dashboard the member picks.

## Options not taken

- Dragging widgets on a free grid: widths and up/down moves cover the layouts the templates need, and keep the layout a list the API can check.
- Filters saved per dashboard: the same dashboard is read for different releases by different people; the URL keeps each view linkable.
- Running all widgets in one request: separate runs keep each within Explore's timeout and let one slow widget fail alone.
- Private dashboards: saved Explore queries are the private view.
- A "mobile vitals" template: app start and screen timing come with S5's vitals; App performance uses the spans U5 sends.

## Consequences

- A dashboard with many widgets makes that many queries on open.
- Editing is for the roles that manage issues; viewers read.
- Widgets of a dataset the app doesn't send (spans before tracing is on) show empty.
