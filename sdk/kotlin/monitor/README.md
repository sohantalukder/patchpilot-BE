# PatchPilot Monitor for Android and the JVM

`io.github.sohantalukder:patchpilot-monitor` sends an app's logs, errors and sessions to PatchPilot's ingest API (ADR-0036, `docs/spec/monitor-v1.md`). Free text is redacted on the device before anything is written: secrets, emails, card numbers, and URL queries. Nothing leaves the device until the app sets consent to granted.

Status: unreleased. A lawyer's reading is still needed before a customer's real users send data (ADR-0036, "Consequences"). It catches uncaught JVM exceptions and, on Android 11 and later, reads the OS's exit records at the next start: ANRs, native crashes (Android 12 and later) and Java crashes nothing else caught (ADR-0036 B1). Native frames need line tables (`patchpilot symbols upload --native`, `docs/sdk/symbols.md`). Android has no in-process signal handler, so native crashes on Android 11 and earlier aren't captured.

## Requirements

- Android minSdk 24, or any JVM 17. No dependencies.
- Built with Kotlin 2.3.21 and the root project's Gradle setup (`sdk/kotlin`).

## Use

1. Write the embedded file for the build and put it in `src/main/assets/`:

   ```sh
   patchpilot monitor embed --platform android --ingest-url https://ingest.example.com
   ```

2. Start it in `Application.onCreate`, then set consent when your app knows it:

   ```kotlin
   PatchPilotMonitor.start(this)
   PatchPilotMonitor.setConsent(Consent.GRANTED)
   PatchPilotMonitor.log(Severity.WARNING, "Cart was empty at checkout", mapOf("cartId" to id))
   PatchPilotMonitor.addStep("Tapped Pay")
   PatchPilotMonitor.captureError(e)
   PatchPilotMonitor.sendTestError()   // shows up in the console's setup checklist
   PatchPilotMonitor.deleteData()      // a user asked to delete their data
   ```

A debug build sends nothing unless you pass `MonitorOptions(sendDebug = true)`. Errors carry app, culture, theme and runtime details and the device's battery, memory, storage, orientation and (when the app holds ACCESS_NETWORK_STATE) network; `MonitorOptions(accessibilityContext = true)` also sends accessibility settings, off by default because screen-reader use can reveal a disability. Files live in the app's no-backup directory.

`deleteData()` deletes the queue, timeline and session on the device at once, then asks the server to delete this installation's logs, sessions and kept errors (`POST /v1/monitor/delete`, with the installation token). It works whatever the consent or monitoring state. Until the server accepts, the request is retried at each start and nothing else is sent; once accepted, the device gets a new installation ID. Consent stays as it was.

## Traces

With tracing on for the app (Stability settings), the core keeps one trace per screen you pass to `addScreen`, and sends spans for the share of traces the console sets (ADR-0045). Report taps with `PatchPilotMonitor.addTap("Pay")` and HTTP calls with `recordHttp`. The core has no dependencies, so OkHttp apps add an interceptor like this one:

```kotlin
class PatchPilotInterceptor : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val req = chain.request()
        val start = System.currentTimeMillis()
        try {
            val res = chain.proceed(req)
            PatchPilotMonitor.recordHttp(req.method, req.url.host, req.url.encodedPath, res.code, start, System.currentTimeMillis() - start)
            return res
        } catch (e: IOException) {
            val failure = if (e is InterruptedIOException) "timeout" else if (chain.call().isCanceled()) "cancelled" else "error"
            PatchPilotMonitor.recordHttp(req.method, req.url.host, req.url.encodedPath, null, start, System.currentTimeMillis() - start, failure)
            throw e
        }
    }
}
```

The query string is never recorded: pass the path only.

## More calls

```kotlin
PatchPilotMonitor.captureMessage("Checkout took the slow path", "warning")   // an issue without an exception
PatchPilotMonitor.setExtra("cartSize", 3)                                    // sent with later errors, up to 20 keys
PatchPilotMonitor.addAttachment("cart.json", bytes, "application/json")     // up to 256 KiB, 3 per error
PatchPilotMonitor.increment("checkout.started", tags = mapOf("plan" to "pro")) // also distribution(...) and gauge(...)
PatchPilotMonitor.captureFeedback("The pay button did nothing", email = email, errorId = PatchPilotMonitor.lastErrorId())
```

Metrics (ADR-0053) take a unit (`none`, `ms`, `s`, `byte`, `kb`, `mb`, `percent`, `count`) and up to 10 tags, at most 120 a minute per device. Feedback (ADR-0057) sends a name and email only if you pass what the user typed. Session replay and profiles (ADR-0056, ADR-0058) are turned on with sample rates in the console.

## Tests

`make sdk-monitor-test` runs the shared vectors and the engine scenarios on the JVM and builds the Android library. `LiveIngestTest` runs against a real ingest-api when `PP_LIVE_INGEST` is set to `<ingest URL> <organization ID> <app ID>`.
