# ADR-0041: Issue triage in Stability

Status: accepted for review, 2027-01-01. Phase S1 of `docs/plans/sentry-parity.md`, which the founder asked for on 2027-01-01.

## Context

Stability grouped errors into issues with three states and a regression time (ADR-0036). Teams that triage crashes every day also need to say how urgent an issue is, who owns it, what was decided and why, when a resolved or ignored issue should come back, how to find an issue, and which issues are the same problem. The founder compared Stability with Sentry and asked for everything Sentry offers there.

## Decision

1. **Priority** is stored on the issue: high when it opens (as Sentry does, handled or not), low for the test error and the overflow issue. Members with `issues.manage` change it.
2. **Sub-state** is worked out when read by `issue_substatus()`, never stored: escalating (the current and previous hour hold at least 10 events and three times the 7-day two-hour average), else regressed for 7 days after a regression, else new for 7 days after first seen, else ongoing. One SQL function serves the list, its filter, the issue page and the worker.
3. **Assignee** is a member of the organization, enforced by a foreign key to `memberships` and cleared when the membership ends.
4. **Activity**: every state, priority, assignee and merge change and every comment is a row of `app_issue_activity` with the actor; first seen and the last regression come from the issue. Comments are plain text, 1 to 4,000 characters; only the author deletes one.
5. **Conditions**: resolve in the next release keeps the newest app version and regresses only on a newer one, compared number by number by `app_version_key()`; ignore until a time, a number of further events or escalation. The worker applies both in the same update that counts each event.
6. **Search and sort**: text over type, message and culprit with LIKE wildcards made literal, or an issue number; sorts by last seen (keyset paging), first seen, events, installations or priority (offset paging in the existing token format).
7. **Merge** is one `SECURITY DEFINER` function, `merge_issues()`, that refuses any organization but the caller's and touches only tables with forced row security. It moves grouping hashes, kept events, counts, installations and activity, so later errors of a merged issue join the target. Old numbers lead to the target through `app_issue_merges`. There is no unmerge.
8. **Bookmarks and saved searches** belong to one member and go when they leave.
9. **Grouping rules** are text of PatchPilot's own syntax, checked line by line before they are saved and applied by the worker to each new error before grouping: fingerprint rules on type and message, in-app rules on module, function and file.
10. **Similar issues** are other issues with the same type and the same culprit or message. A learned similarity waits for S12.

11. **The issue page (U1)** keeps each event's grouping on its stored record, written by the worker only, so the page can say which hash joined the issue and from which lines. The recommended event is the most complete one of the last 7 days (screenshot, threads, most steps). Opening an issue records the member in `app_issue_views`, the "seen by" list.

## Options not taken

- Storing the sub-state, updated by a job: it goes stale between runs, and the hourly counts it needs are already stored.
- Granting customer-api writes on hashes, events and counts for merges: a definer function keeps those grants as they were.
- Sentry's own grouping-rule syntax: the rules here are simpler and named in PatchPilot's words; the console says what each part does.
- A public link to one event: it would be the first Stability page anyone can open without signing in. Left for the founder to decide (see the security note).

## Consequences

- The Issues list reads hourly counts per issue to work out sub-states, so a list filtered by sub-state does more work; unmeasured at large sizes.
- A merge is final, and Sentry's "until N more users" ignore condition isn't offered, because per-issue installations are kept by day.
- Every change on an issue is now attributable to a member in its activity, besides the audit log.
