package dev.patchpilot.monitor

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Traces (ADR-0045): one per screen, taps and HTTP calls as children, the one-second window, sampling. The Swift core mirrors it. */
class TraceTest {
    private var next = 0
    private var rate = 1.0
    private val tracer = Tracer(sampleRate = { rate }, random = { 0.5 }, newId = { n -> (++next).toString().padStart(n * 2, '0') })

    @Test
    fun aScreenWithATapAndCalls() {
        assertEquals(emptyList(), tracer.screen("CheckoutPage", 0))
        val trace = "0".repeat(31) + "1"
        val root = "0".repeat(15) + "2"
        assertEquals(mapOf("traceId" to trace, "spanId" to root), tracer.current(10))
        val cart = tracer.http("get", "API.example.com", "/v1/cart?id=4#top", 200, null, 120, 143)!!
        assertEquals("http.client", cart["op"])
        assertEquals("GET /v1/cart", cart["description"])
        assertEquals(root, cart["parentSpanId"])
        assertEquals(mapOf("http.method" to "GET", "http.status_code" to 200, "http.host" to "api.example.com"), cart["data"])
        assertEquals("ok", cart["status"])
        tracer.http("GET", null, "/v1/late", 200, null, 1_500, 100)

        assertEquals(emptyList(), tracer.tap("Pay", 2_000))
        val action = tracer.current(2_100)!!["spanId"]
        val pay = tracer.http("POST", null, "/v1/checkout", null, "timeout", 2_010, 30_000)!!
        assertEquals(action, pay["parentSpanId"])
        assertEquals("deadline_exceeded", pay["status"])
        assertEquals(root, tracer.current(3_100)!!["spanId"], "past the window logs belong to the screen again")

        val done = tracer.screen("ReceiptPage", 40_000)
        val load = done.single { it["op"] == "ui.load" }
        val tap = done.single { it["op"] == "ui.action" }
        assertEquals(263L, load["durationMs"], "the root lasts until the last call started within its first second ends")
        assertEquals(30_010L, tap["durationMs"], "the tap lasts until its call ends")
        assertEquals("tap Pay", tap["description"])
        assertEquals(root, tap["parentSpanId"])
        assertNull(load["parentSpanId"])
        assertTrue(done.all { it["kind"] == "span" && it["traceId"] == trace })
        assertTrue(tracer.current(40_001)!!["traceId"] != trace)
    }

    @Test
    fun statusesAndUnknownMethods() {
        tracer.screen("Home", 0)
        assertEquals("error", tracer.http("GET", null, "/a", 500, null, 0, 1)!!["status"])
        assertEquals("cancelled", tracer.http("GET", null, "/a", null, "cancelled", 0, 1)!!["status"])
        assertEquals("error", tracer.http("GET", null, "/a", null, "offline", 0, 1)!!["status"])
        val odd = tracer.http("PROPFIND", null, "", 207, null, 0, 1)!!
        assertEquals("PROPFIND /", odd["description"])
        assertEquals(mapOf("http.status_code" to 207), odd["data"])
    }

    @Test
    fun anUnsampledTraceSendsNothingButKeepsItsIds() {
        rate = 0.25
        tracer.screen("Home", 0)
        assertTrue(tracer.current(1) != null, "errors still carry the trace")
        assertNull(tracer.http("GET", null, "/a", 200, null, 0, 1))
        assertEquals(emptyList(), tracer.tap("Go", 10))
        assertEquals(emptyList(), tracer.end())
        assertNull(tracer.current(20))
    }

    @Test
    fun nothingOutsideATrace() {
        assertNull(tracer.current(0))
        assertNull(tracer.http("GET", null, "/a", 200, null, 0, 1))
        assertEquals(emptyList(), tracer.tap("Go", 0))
        assertEquals(emptyList(), tracer.end())
    }

    @Test
    fun framesAndAppStartsGoOnTheScreenLoad() {
        assertEquals(emptyList(), tracer.appStart("app.start.cold", -1_200, 1_200), "before a screen the start waits for one")
        val opened = tracer.screen("Home", 0)
        val start = opened.single()
        assertEquals("app.start.cold", start["op"])
        assertEquals("Cold start", start["description"])
        assertEquals(1_200L, start["durationMs"])
        assertEquals("0".repeat(15) + "2", start["parentSpanId"], "a child of the first screen's load")
        tracer.frames(100, 3, 1)
        tracer.frames(20, 0, 0)
        tracer.frames(5, 6, 0)
        assertEquals(emptyList(), tracer.appStart("app.start.warm", 0, 61_000), "over a minute isn't a start")
        val warm = tracer.appStart("app.start.warm", 10, 400).single()
        assertEquals("Warm start", warm["description"])
        val load = tracer.end().single { it["op"] == "ui.load" }
        assertEquals(mapOf("frames.total" to 120L, "frames.slow" to 3L, "frames.frozen" to 1L), load["data"], "an inconsistent count is ignored")
        tracer.screen("Next", 1_000)
        assertNull(tracer.end().single()["data"], "frames reset with each screen")
    }
}
