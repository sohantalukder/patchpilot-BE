# ADR-0056: Session replay from masked frames

Status: accepted for review, 2027-01-01. Phase S10 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01. On 2027-01-01 the founder chose "masked frames, capped": A5's masked frames for sampled sessions, kept 14 days in the monitoring bucket, a cap per plan, sampling off by default.

## Decision

1. **Setting.** Owners and admins set a replay sample rate per app, 0 to 1, default 0, audited. It takes effect only with the app's video option on (the same masked frames A5 takes before an error). The config answer sends it as `capture.replays`.
2. **Device.** At the start of each session the core draws a number and records the session when it is below the rate, the video option is allowed and consent is `granted`. While recording in the foreground it keeps A5's frames (one a second at most, 480 pixels on the longer side, masked, a frame identical to the one before skipped) and every 30 seconds, when the app goes to the background and at a flush, it sends a `replay` record: `{ "segment", "frames" }`, where `segment` counts from 0 within the session and `frames` is A5's member (at most 30 frames, `t` milliseconds before the record's time). The bundle follows on the attachments route as `application/vnd.patchpilot.replay`. A session is recorded for at most 30 minutes (60 segments). The Flutter wrapper hands its Dart frames to the core each second while the core says it records.
3. **Server.** Ingest keeps a replay record only from a verified installation of an app whose video option is on and whose rate is above 0, and opens a slot of kind `replay` that names the session and segment. The worker checks and draws the frames again as it does A5's. Stored replays count against a cap per plan over 14 days (free 256 MiB, starter 2 GiB, pro 10 GiB, business 50 GiB), separate from the screenshot cap. Segments are deleted after 14 days, with the installation's data, by the app's purge, and with the app or organization.
4. **Console.** A Replays list shows the app's recorded sessions, newest first: when, how long, release, platform, device and how many errors happened in it. The player plays the session's frames in order with a scrubber, marks the errors on its timeline, and links to their issues. An issue event whose session was recorded links to its replay at the error's moment. Reading frames needs `monitoring.sensitive` and is audited, as screenshots are.

## Options not taken

- A DOM-style recording of the view tree: richer, but a new capture path per platform and more ways to leak text than masked pixels.
- Video files encoded on the device: codec and battery cost, and masks would have to be applied before encoding anyway.
- Rage and dead tap detection: taps are steps today without positions; left for a later slice.

## Consequences

- Replays are low-frame-rate (at most one frame a second) and only for sampled sessions in the foreground.
- A recorded session uses the device's upload and battery for capture; the rate is off by default for that reason.
