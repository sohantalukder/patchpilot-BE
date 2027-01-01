# ADR-0046: Explore

Status: accepted for review, 2027-01-01. Phase U6 of `docs/plans/sentry-ui-parity.md` (S8's query builder). Layout preview: the "Explore (U6)" frame on the Stability preview canvas.

## Context

Sentry's Explore lets a team count, time and compare any kind of record: pick a dataset, what to measure and a field to group by, filter with the search language, and read a chart over time with a table under it. PatchPilot keeps kept errors, log lines, spans and sessions per app, each with its own columns, and has the Issues and Logs query languages (ADR-0043, ADR-0044). U7's dashboards will be built from saved Explore queries.

## Decision

1. **Four datasets**, each over its own table: errors (`app_error_events`, kept events only), logs (`app_log_records`), spans (`app_spans`) and sessions (`app_sessions`, kept 8 days, so at most 8 days).
2. **Measures are a fixed list per dataset:** every dataset has `count` and `installations` (distinct installations); spans add `avg`, `p50`, `p95` and `max` of the duration; sessions add `crash_free` (the share of sessions that didn't crash, in percent).
3. **Group by one field** from a fixed list per dataset (release, build, channel, platform, device, OS, and per dataset: issue and error type; severity, logger and screen; op, status, description, HTTP method, status code and host; session status), or a custom tag (errors) or attribute (logs) by key, or nothing.
4. **Filters** use the same syntax as the Issues query: the Logs query as it is for logs, and for the other datasets the same token rules with that dataset's keys. An unknown key is refused, except that errors read it as a tag and logs as an attribute.
5. **One fixed query per dataset:** the dataset's rows in the period pass the filter terms (a JSON parameter read with `jsonb_to_recordset`, as in ADR-0043), each row gets its group and its time bucket (an hour for periods up to 2 days, else a day), and the query returns the top 50 groups by value over the whole period and, for the top 5, the value per bucket. The group, the measure and the bucket are `CASE` branches in the query, never SQL text built from input.
6. **Limits:** a period of 1 to 90 days, no further back than the dataset keeps; 50 groups and 5 series; each run gets a 5-second statement timeout, and a run that hits it answers "this query took too long: narrow the period or add filters".
7. **Saved queries** are private to the member who saved them, at most 20 per app, like saved searches; each keeps its dataset, measure, group, filter and period. U7 builds dashboard widgets from them.
8. Reading needs `monitoring.read`, as the Issues list and Logs do.

## Options not taken

- A general SQL-like language or free expressions: every allowed shape can be listed, and a fixed list keeps each query a reviewed, parameterized statement with known cost.
- More than one group-by field, or arithmetic between measures: not needed for the charts Sentry's mobile templates use; can be added as more branches.
- A separate analytics store (a columnar database): today's volumes fit Postgres within the limits above. Revisit when a 30-day run nears the timeout.
- Sharing saved queries across the organization: U7's dashboards are the shared view.

## Consequences

- Errors count kept events, which sampling and caps thin; the Issues list's counts come from every event. The screen says so.
- A long period over a busy app may hit the timeout; the answer says how to narrow it.
- Tags and attributes are matched by exact value.
