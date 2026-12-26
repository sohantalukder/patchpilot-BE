import Foundation
import XCTest
@testable import PatchPilotCore

/// `POST /v1/store/check` against the fake network: the request, a 503 answer and refused answers.
extension EngineTests {
    func testStoreCheck() throws {
        let embedded = try Embedded.parse(JSONWriter.write([
            ("schema", Int64(1)), ("deliveryUrl", "https://updates.test"), ("organizationId", org), ("appId", app), ("platform", "ios"),
            ("runtimeId", runtime), ("fingerprint", "rn1-" + String(repeating: "0", count: 64)), ("channel", "production"), ("root", rootDoc()),
        ] as [(String, Any?)]))
        let http = FakeHTTP()
        http.check = { (200, #"{"status":"update_available","latestVersion":"1.3.0"}"#) }
        XCTAssertEqual(try StoreCheck.run(http, embedded, installedVersion: "1.2.0"),
                       StoreStatus(status: "update_available", latestVersion: "1.3.0", priority: nil))
        XCTAssertEqual(http.lastBody, #"{"protocol":1,"organizationId":"\#(org)","appId":"\#(app)","platform":"ios","installedVersion":"1.2.0"}"#)
        http.check = { (503, #"{"status":"unknown"}"#) }
        XCTAssertEqual(try StoreCheck.run(http, embedded, installedVersion: "1.2.0").status, "unknown")
        for (answer, code) in [((429, "{}"), "http_429"), ((200, #"{"status":"maybe"}"#), "parse"),
                               ((200, #"{"status":"update_available","priority":9}"#), "parse")] {
            http.check = { answer }
            XCTAssertThrowsError(try StoreCheck.run(http, embedded, installedVersion: "1.2.0")) { XCTAssertEqual($0 as? Fail, Fail(code)) }
        }
    }
}
