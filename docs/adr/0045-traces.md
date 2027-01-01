# ADR-0045: Traces: span records, sampling and the trace preview

Status: accepted, 2027-01-01. Phase U5 of `docs/plans/sentry-ui-parity.md`, the tracing part of S5 in `docs/plans/sentry-parity.md`. Layout preview: the "Trace preview on the issue page (U5)" and "Trace page (U5)" frames on the Stability preview canvas.

## Context

Sentry's issue page shows the trace an error happened in: the screen load, the taps and the HTTP calls around it, as a waterfall, with a link to the whole trace. PatchPilot's SDKs already know the screen on show and record taps as steps, but send no timings and no trace. monitor-v1 accepts only record kinds and members it knows, so spans need a spec, vectors and limits before any SDK sends them.

## Decision

1. **A `span` record kind** in monitor-v1: `traceId` (32 lowercase hexadecimal characters, not all zero), `spanId` (16, not all zero), optional `parentSpanId`, `op`, `description`, `time` (the start, as for every record), `durationMs` (0 to 3,600,000), `status` and `data`. A record with anything else, or a member out of range, is invalid.
2. **Ops are a fixed list:** `ui.load` (a screen until it is drawn and its first calls finish), `ui.action` (a tap and the work it starts), `http.client` (one HTTP request), `app.start.cold`, `app.start.warm`, and `custom` for spans the app opens itself. Status is `ok`, `error`, `cancelled` or `deadline_exceeded`.
3. **`data` has known members only**, like contexts (ADR-0042): `http.method` (the usual verbs), `http.status_code` (100 to 599) and `http.host` (a host name, no path). Anything else is dropped and the record stays valid. An `http.client` description is the method and the path, which the SDK writes with the query and fragment removed; the server redacts it like a log body and cuts it at 200 bytes.
4. **One trace per screen:** the SDK starts a trace with a `ui.load` root span when a screen shows, and the taps and HTTP calls that follow are its children until the next screen or the app going to the background; coming back starts a new trace for the same screen. The root and a tap's span last until the last HTTP call that started within a second of them ends. (Slice 2 replaced a five-minute idle rule, which needed a timer the cores don't keep.) `custom` spans opened by the app are in the format but not yet in the SDK API.
5. **Errors and logs carry `trace`:** `{traceId, spanId}` of the span that was open when they were written. The issue page finds the event's trace through it, and the trace page lists the errors and logs of each span.
6. **Sampling** is per trace, decided by the SDK when the trace starts, at the rate in the config answer's `capture.traces` (0 to 1). The rate is an app setting owners and admins change, default 0: tracing is off until a customer turns it on, because spans add volume. An unsampled trace sends nothing; its errors still carry the trace IDs, and the issue page then says the trace wasn't kept.
7. **Volume:** spans count against the daily record cap like logs, and may use at most 40% of it, so a chatty app's spans can't crowd out its errors.
8. **Storage:** `app_spans`, partitioned by retention class and day like `app_log_records`, with an index on `(org_id, app_id, trace_id)` for the trace page. `app_error_events` and `app_log_records` gain nullable `trace_id` and `span_id`.
9. **API:** `IssueEvent` gains `trace_id` and `span_id`; `GetTrace` returns a trace's spans (at most 1,000), the kept errors in it with their issue numbers, and its log lines. Reading needs `monitoring.read`.
10. **SDK integrations:** screen loads from the screens the wrappers already report; taps through a new `addTap`; HTTP calls through `recordHttp`, with a URLSession helper in Swift and a `fetch` wrapper in React Native. The Kotlin core has no dependencies and the Flutter plugin has no `http` dependency, so their READMEs show a short OkHttp interceptor and a `package:http` client that call `recordHttp`. App start spans come with mobile vitals later in S5.

## Options not taken

- Sending trace headers (`traceparent`) to the app's own servers: PatchPilot has no backend tracing to join them to. It can come with a backend SDK.
- An open `data` map: the same reason as ADR-0042, personal data in a field every member sees.
- Sampling on the server: the device would still send every span, spending the user's data and battery.
- Tracing on by default: see 6.

## Consequences

- Apps see traces only after updating the SDK and turning tracing on.
- A trace cut short by the app being killed shows only the spans that were written; a span still open at that moment is lost.
- HTTP calls made outside the wrapped clients don't appear.
