# ADR-0048: Monitors

Status: accepted for review, 2027-01-01. Phase U8 of `docs/plans/sentry-ui-parity.md` (was S4). Layout preview: the three "(U8)" frames on the Stability preview canvas.

## Context

Sentry sends alerts from rules a team writes: issue alerts (a new issue, a regression, a spike in one issue) and metric alerts (a number over a window crosses a threshold). Each rule picks who hears about it and keeps a history of its firings. PatchPilot already sends `issue.created` and deployment events to webhook endpoints and to members who chose email alerts (ADR-0026), and its guardrail pauses a deployment whose update rolls back too often (ADR-0017 §8). Nothing lets a team alert on crash-free rate, on an issue that regresses or escalates, or pause a rollout when the app gets worse.

## Decision

1. **A monitor belongs to an app.** Every member who reads monitoring sees its monitors and their history. Members with `issues.manage` create, edit, mute and delete them, and each change is audited (`monitor.create`, `monitor.update`, `monitor.delete`). An app holds at most 50. A save names the version it was based on and is refused when someone saved in between, as dashboards do (ADR-0047 §6).
2. **Issue monitors** fire for one issue at a time when any of their triggers holds:
   - a new issue opens (not the overflow issue);
   - a resolved issue regresses;
   - an issue starts escalating (`issue_substatus()`, ADR-0041 §2);
   - an issue is seen at least N times in the last 1 to 168 hours;
   - an issue reaches at least N installations in the last 1 to 30 days.
   Filters narrow them: priorities, platform, and unhandled only. Ignored issues never fire. The quiet period (5 minutes to 7 days) applies per issue, so one noisy issue doesn't hide another. A run sends for at most 20 issues per monitor.
3. **Counts come from the issue tables.** Stored events are sampled to 20 per issue per hour (ADR-0036), so an error spike is an issue monitor's "seen N times", counted in `app_issue_hours`, and never an Explore count.
4. **Number monitors** watch one Explore measure, with no grouping, over a window of 5 minutes to 24 hours. They take the sessions, spans or logs dataset and Explore's filter syntax, and fire when the value goes above or below a critical level, plus an optional warning level. A monitor resolves when the value passes its resolve level, or leaves the warning level (the critical level if it has none). It holds its state while the window has fewer rows than the minimum sample (default 1). Each change of level is a firing. The quiet period keeps a repeated critical or warning firing in the history without sending it again.
5. **Evaluation** is one worker job a minute on the monitoring queue. That queue runs one job at a time, so the inbox has committed every issue and count before a monitor reads them. Issue monitors look at what changed since their last check; number monitors run Explore's SQL with a 5-second timeout. Monitors of apps whose monitoring is paused or off stay saved and are skipped until it is on again.
6. **Who hears about it** is chosen per monitor, up to 20 targets in all: members (emailed at their sign-in address, checked against their role before each send as today), webhook endpoints (signed as today) and Slack channels. A firing is one `monitor.fired` event; `monitor_fire()`, a `SECURITY DEFINER` function, queues it for the monitor's targets that still exist, as `webhook_emit()` does for subscriptions. `monitor.fired` can't be subscribed to in the webhook or email settings, so a firing is never sent twice.
7. **Slack channels** are incoming-webhook URLs that owners and admins add in the organization's settings, with a name. The URL must be `https://hooks.slack.com/services/…`, so it reaches no other host. It is a secret: sealed like webhook secrets and never shown again. The worker posts the alert's text and link, retrying as it does emails.
8. **The release guardrail** is an option of number monitors. When one goes critical, it pauses the app's active deployments on the channel and platform its filter names (all of them when it names none) and records `deployment.monitor_pause`. It never rolls back, and only a person resumes. The firing lists what it paused.
9. **History** keeps each firing for 90 days: its level, the value or issue, why it fired and what was sent or paused.

## Options not taken

- Subscribing to `monitor.fired` in the webhook and email settings: rules pick their own targets, and two routes would send the same firing twice.
- Number monitors over errors: their counts are sampled, so a spike would be undercounted. Issue monitors count every event.
- A Slack app with sign-in: an incoming webhook needs no PatchPilot app in the customer's workspace. A Slack app can come later.
- Alerting on every recipient's role (such as "all admins"): named members keep each firing's list readable, and leaving the organization removes someone.
- Evaluating in the inbox transaction: it would slow grouping and evaluate number monitors on every error.

## Consequences

- Each number monitor runs one Explore query a minute.
- Alerts arrive up to a minute after the event, or after the window's value changes.
- A monitor whose every target has gone (members left, endpoints deleted) still fires into its history and sends nothing; its page says so.
