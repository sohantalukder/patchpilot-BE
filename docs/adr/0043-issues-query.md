# ADR-0043: The Issues query, views and review state

Status: accepted for review, 2027-01-01. Phase U3 of `docs/plans/sentry-ui-parity.md`.

## Context

The U3 Issues list follows Sentry's: page filters, view tabs, one search box that takes a query, and a "For review" view with Mark reviewed. S1's list had a text search and a fixed set of filter fields. A query language also feeds U6 Explore, so it has to be parsed and applied on the server, where it can be limited and checked.

## Decision

1. **One query string** on `IssueFilter.query`, at most 500 characters and 20 terms. A term is `key:value` or free text; double quotes keep spaces (`\"` and `\\` inside); `!` in front negates it. Every term has to hold. Free words join into one phrase that matches the type, message or culprit, or the issue number; `#12` matches issue 12 only. The filter's older fields (state, platform and so on) still apply and are turned into the same terms, so saved searches from S1 keep working.
2. **Keys on the issue:** `is` (unresolved, resolved, ignored or `archived`, new, ongoing, escalating, regressed, for_review, reviewed, bookmarked, unhandled, handled, assigned, unassigned), `assigned` (me, none, a member's ID or email), `priority`, `level`, `platform`, and `type`, `message`, `culprit` (contains). An unknown value is refused with a message that names the term, for the console to show under the search box.
3. **Keys on events:** `release`, `build`, `channel` (or `environment`), `device` and `os`, and any other key as a custom tag. An issue matches when one of its kept events in the period has the value (or, negated, none has). These are the dimensions the tag breakdown already reads, so no new storage is needed.
4. **Level** is derived, not sent: fatal for an unhandled error, error for a handled one. monitor-v1 has no level on errors, and adding one would need every SDK to choose it.
5. **The query reaches SQL as two JSON arrays** of `{field, value, negated}`, read with `jsonb_to_recordset` in one fixed, parameterized query. Each field is a branch of a `CASE` in the query itself, so the text is never built from input.
6. **Review state:** `app_issues.reviewed_at`, set by `MarkIssuesReviewed` (1 to 100 open issues, issues.manage, audited as `issue.reviewed`, with an activity entry). An issue is for review while it is unresolved, not ongoing (so new, regressed or escalating), and has no review mark since it opened or last regressed.
7. **Suggestions:** `SuggestIssueSearch` returns up to ten values of an event key (or the custom tag keys seen) from the app's newest 5,000 kept events in the period, most common first. Issue keys have fixed values the console knows.
8. **Views** are the console's own: Prioritized (`is:unresolved !priority:low`, by priority), For review, Regressed, Escalating, Ignored and Resolved, then the member's saved searches as tabs. A saved search keeps its query, sort and period.
9. **Every listed issue carries its last 24 hours** (hourly counts), for the list's graph, from one query over the page's issues.

## Options not taken

- Parsing in the console and sending fields: U6 would need its own parser, and the server would still have to check everything.
- Building SQL text from the terms: a fixed query with a JSON parameter covers every key without string assembly.
- Sentry's `key:[a,b]` lists, time ranges (`firstSeen:-24h`) and numeric comparisons: not needed for the list yet; the grammar leaves room for them.
- Counts on each view tab: one more count query per tab on every load. Left out until the list is slow enough to need a cheaper count.
- A stored level sent by the SDK: see 4.

## Consequences

- A typo in a key (`devcie:Pixel`) is read as a custom tag and matches nothing, as in Sentry.
- The channel page filter narrows the issues but the counts still cover every channel; `app_issue_hours` has no channel.
- Event keys look at kept events only, so an issue whose matching events were all sampled away doesn't match.
- An escalating issue marked reviewed stays reviewed until it regresses.
