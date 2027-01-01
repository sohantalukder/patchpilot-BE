import XCTest
@testable import PatchPilotMonitor

/// Traces (ADR-0045), as the Kotlin core's TraceTest.
final class TraceTests: XCTestCase {
    private var next = 0
    private var rate = 1.0
    private lazy var tracer = Tracer(sampleRate: { [unowned self] in rate }, random: { 0.5 },
                                     newId: { [unowned self] n in next += 1; return String(repeating: "0", count: n * 2 - String(next).count) + String(next) })

    private func ids(_ t: MJSON?) -> (String?, String?) { (t?["traceId"]?.string, t?["spanId"]?.string) }

    func testAScreenWithATapAndCalls() {
        XCTAssertEqual(tracer.screen("CheckoutPage", 0), [])
        let trace = String(repeating: "0", count: 31) + "1", root = String(repeating: "0", count: 15) + "2"
        XCTAssertTrue(ids(tracer.current(10)) == (trace, root))
        let cart = tracer.http("get", host: "API.example.com", path: "/v1/cart?id=4#top", status: 200, failure: nil, start: 120, durationMs: 143)!
        XCTAssertEqual(cart["op"], .string("http.client"))
        XCTAssertEqual(cart["description"], .string("GET /v1/cart"))
        XCTAssertEqual(cart["parentSpanId"], .string(root))
        XCTAssertEqual(cart["data"], .object(["http.method": .string("GET"), "http.status_code": .int(200), "http.host": .string("api.example.com")]))
        _ = tracer.http("GET", host: nil, path: "/v1/late", status: 200, failure: nil, start: 1_500, durationMs: 100)

        XCTAssertEqual(tracer.tap("Pay", 2_000), [])
        let action = ids(tracer.current(2_100)).1
        let pay = tracer.http("POST", host: nil, path: "/v1/checkout", status: nil, failure: "timeout", start: 2_010, durationMs: 30_000)!
        XCTAssertEqual(pay["parentSpanId"], action.map { .string($0) })
        XCTAssertEqual(pay["status"], .string("deadline_exceeded"))
        XCTAssertEqual(ids(tracer.current(3_100)).1, root)

        let done = tracer.screen("ReceiptPage", 40_000)
        let load = done.first { $0["op"] == .string("ui.load") }!, tap = done.first { $0["op"] == .string("ui.action") }!
        XCTAssertEqual(load["durationMs"], .int(263))
        XCTAssertEqual(tap["durationMs"], .int(30_010))
        XCTAssertEqual(tap["description"], .string("tap Pay"))
        XCTAssertEqual(tap["parentSpanId"], .string(root))
        XCTAssertNil(load["parentSpanId"])
        XCTAssertTrue(done.allSatisfy { $0["kind"] == .string("span") && $0["traceId"] == .string(trace) })
        XCTAssertNotEqual(ids(tracer.current(40_001)).0, trace)
    }

    func testStatusesAndUnknownMethods() {
        _ = tracer.screen("Home", 0)
        XCTAssertEqual(tracer.http("GET", host: nil, path: "/a", status: 500, failure: nil, start: 0, durationMs: 1)?["status"], .string("error"))
        XCTAssertEqual(tracer.http("GET", host: nil, path: "/a", status: nil, failure: "cancelled", start: 0, durationMs: 1)?["status"], .string("cancelled"))
        XCTAssertEqual(tracer.http("GET", host: nil, path: "/a", status: nil, failure: "offline", start: 0, durationMs: 1)?["status"], .string("error"))
        let odd = tracer.http("PROPFIND", host: nil, path: "", status: 207, failure: nil, start: 0, durationMs: 1)!
        XCTAssertEqual(odd["description"], .string("PROPFIND /"))
        XCTAssertEqual(odd["data"], .object(["http.status_code": .int(207)]))
        XCTAssertEqual(PatchPilotMonitor.failure(of: URLError(.timedOut)), "timeout")
        XCTAssertEqual(PatchPilotMonitor.failure(of: URLError(.cancelled)), "cancelled")
    }

    func testAnUnsampledTraceSendsNothingButKeepsItsIds() {
        rate = 0.25
        _ = tracer.screen("Home", 0)
        XCTAssertNotNil(tracer.current(1))
        XCTAssertNil(tracer.http("GET", host: nil, path: "/a", status: 200, failure: nil, start: 0, durationMs: 1))
        XCTAssertEqual(tracer.tap("Go", 10), [])
        XCTAssertEqual(tracer.end(), [])
        XCTAssertNil(tracer.current(20))
    }

    func testNothingOutsideATrace() {
        XCTAssertNil(tracer.current(0))
        XCTAssertNil(tracer.http("GET", host: nil, path: "/a", status: 200, failure: nil, start: 0, durationMs: 1))
        XCTAssertEqual(tracer.tap("Go", 0), [])
        XCTAssertEqual(tracer.end(), [])
    }

    func testFramesAndAppStartsGoOnTheScreenLoad() {
        XCTAssertEqual(tracer.appStart("app.start.cold", -1_200, 1_200), [], "before a screen the start waits for one")
        let start = tracer.screen("Home", 0).first!
        XCTAssertEqual(start["op"], .string("app.start.cold"))
        XCTAssertEqual(start["description"], .string("Cold start"))
        XCTAssertEqual(start["durationMs"], .int(1_200))
        XCTAssertEqual(start["parentSpanId"], .string(String(repeating: "0", count: 15) + "2"), "a child of the first screen's load")
        tracer.frames(100, 3, 1)
        tracer.frames(20, 0, 0)
        tracer.frames(5, 6, 0)
        XCTAssertEqual(tracer.appStart("app.start.warm", 0, 61_000), [], "over a minute isn't a start")
        let load = tracer.end().first { $0["op"] == .string("ui.load") }!
        XCTAssertEqual(load["data"], .object(["frames.total": .int(120), "frames.slow": .int(3), "frames.frozen": .int(1)]), "an inconsistent count is ignored")
        _ = tracer.screen("Next", 1_000)
        XCTAssertNil(tracer.end().first!["data"], "frames reset with each screen")
    }
}
