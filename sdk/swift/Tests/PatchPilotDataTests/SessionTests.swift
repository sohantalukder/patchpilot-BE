import Foundation
import XCTest
@testable import PatchPilotData

/// The session report (ADR-0039) through the real URLSession client against a stubbed URLProtocol.
extension EngineTests {
    private func sessionSDK() throws -> PatchPilotData {
        let s = PatchPilotData()
        try s.configure(embeddedFile: embedded(appStoreId: nil), directory: base, http: URLSessionHTTP(stubs: [StoreStub.self]),
                        now: { [now] in now })
        return s
    }

    func testReportSessionSendsOneSessionWithoutARuntime() async throws {
        StoreStub.answer = (202, #"{"accepted":1}"#)
        let ok = try await sessionSDK().reportSession(appVersion: "2.1.0")
        XCTAssertTrue(ok)
        XCTAssertEqual(StoreStub.request?.url?.absoluteString, "https://data.test/v1/events")
        guard case .object(let b) = try JSONReader.parse(StoreStub.body) else { return XCTFail("not an object") }
        XCTAssertNil(b["runtimeId"])
        XCTAssertEqual(try b["platform"].need().str(), "ios")
        XCTAssertEqual(try b["appVersion"].need().str(), "2.1.0")
        XCTAssertEqual(try b["sdkVersion"].need().str(), sdkVersion)
        XCTAssertNotNil(try b["osVersion"].need().str().range(of: #"^[0-9]{1,3}(\.[0-9]{1,3})?$"#, options: .regularExpression))
        guard case .array(let events) = try b["events"].need(), case .object(let e) = events.first else { return XCTFail("no event") }
        XCTAssertEqual(events.count, 1)
        XCTAssertEqual(try e["type"].need().str(), "session_start")
    }

    func testReportSessionFailuresAreFalseAndBadVersionsAreLeftOut() async throws {
        StoreStub.answer = (400, "{}")
        let ok = try await sessionSDK().reportSession(appVersion: "2 1")
        XCTAssertFalse(ok)
        guard case .object(let b) = try JSONReader.parse(StoreStub.body) else { return XCTFail("not an object") }
        XCTAssertNil(b["appVersion"])
        let unconfigured = await PatchPilotData().reportSession()
        XCTAssertFalse(unconfigured)
    }
}
