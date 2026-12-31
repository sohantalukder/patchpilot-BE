# A4, A5 and B1 device test: screenshots, frames and Android crashes on real phones

Plan §9 asks for a script the founder runs on physical phones before A4 counts as passed on devices. The emulator run is in `docs/security/p14-app-monitoring.md` ("A4: what has run").

Phones: one Android 8 to 10 (low end), one Android 12 or later, one iPhone.

Before you start:

1. In the console, open each demo app's Stability page, turn monitoring on and, under Screenshots, turn screenshots on.
2. Write each demo's embedded file with `patchpilot monitor embed --allow-screenshot`, pointing at an ingest URL the phone can reach.
3. Install the React Native demo as a release build and the Flutter demo.

For each phone and each demo:

| Step | Expected |
|---|---|
| Open the Monitoring card, leave consent off, turn "Screenshots with errors" on, tap "Capture an error" | The issue appears only after consent; no screenshot is stored for this error |
| Grant consent, type a PIN, tap "Capture an error" | Within a minute the issue's latest event shows a screenshot (Show user IDs, source and screenshot) |
| Look at the screenshot | Every text, the PIN, images and (Flutter) the card number are covered; buttons and layout are visible |
| Turn on "Show view outline" | Boxes sit over the covered areas |
| Open a screen with a web view or video, capture an error there (needs a demo screen that has one) | The web view or video is covered |
| Turn screenshots off in the console, wait an hour (or reinstall), capture an error | No screenshot |
| Purge screenshots in the console | The panel says the screenshot was deleted |
| Turn frames on in the console, use the app for 20 seconds, capture an error | The issue shows "The 30 seconds before" with frames, oldest first, each masked like the screenshot |
| Low-end Android only: turn capture on and use the app for five minutes, capturing ten errors | No visible stutter when an error is captured; note battery use before and after |
| Android 11 or later, consent granted: tap "Freeze for 20 seconds (ANR)", tap the screen until Android asks, choose Close app, open the app again | Within a minute an ApplicationNotResponding issue whose main thread names the demo's freeze; the session counts as abnormal |
| Android 12 or later: tap "Native crash (SIGSEGV)", open the app again | Within a minute a SIGSEGV issue with the crashing thread and every thread under Threads |
| Android 8 to 10: the same two buttons | No exit record: Android keeps exit reasons from 11 on |

Report per row: pass, fail with a photo of the phone and the console, or not run.
