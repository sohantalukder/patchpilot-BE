import Foundation
import XCTest
@testable import PatchPilotData

/// Answers every request with the canned status and body, and keeps the last request.
final class StoreStub: URLProtocol {
    nonisolated(unsafe) static var answer: (Int, String) = (200, "{}")
    nonisolated(unsafe) static var request: URLRequest?
    nonisolated(unsafe) static var body = Data()

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        Self.request = request
        if let s = request.httpBodyStream {
            s.open()
            var buf = [UInt8](repeating: 0, count: 4096)
            let n = s.read(&buf, maxLength: buf.count)
            Self.body = Data(buf.prefix(max(n, 0)))
            s.close()
        }
        let r = HTTPURLResponse(url: request.url!, statusCode: Self.answer.0, httpVersion: nil, headerFields: nil)!
        client?.urlProtocol(self, didReceive: r, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(Self.answer.1.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// `POST /v1/store/check` through the real URLSession client against a stubbed URLProtocol.
extension EngineTests {
    private func storeSDK(appStoreId: String? = "1234567890") throws -> PatchPilotData {
        let s = PatchPilotData()
        try s.configure(embeddedFile: embedded(appStoreId: appStoreId), directory: base, http: URLSessionHTTP(stubs: [StoreStub.self]),
                        now: { [now] in now })
        return s
    }

    func testStoreStatusUpdateAvailable() async throws {
        StoreStub.answer = (200, #"{"status":"update_available","latestVersion":"1.3.0"}"#)
        let s = try await storeSDK().storeStatus(installedVersion: "1.2.0")
        XCTAssertEqual(s, StoreStatus(status: "update_available", latestVersion: "1.3.0", priority: nil))
        XCTAssertEqual(StoreStub.request?.url?.absoluteString, "https://data.test/v1/store/check")
        XCTAssertEqual(StoreStub.request?.httpMethod, "POST")
        XCTAssertEqual(String(decoding: StoreStub.body, as: UTF8.self),
                       #"{"protocol":1,"organizationId":"\#(org)","appId":"\#(app)","platform":"ios","installedVersion":"1.2.0"}"#)
    }

    func testStoreStatusErrors() async throws {
        let sdk = try storeSDK()
        StoreStub.answer = (503, #"{"status":"unknown"}"#)
        let unknown = try await sdk.storeStatus(installedVersion: "1.2.0")
        XCTAssertEqual(unknown.status, "unknown")
        for (answer, code) in [((429, "{}"), "http_429"), ((200, #"{"status":"maybe"}"#), "parse"),
                               ((200, #"{"status":"update_available","priority":9}"#), "parse")] {
            StoreStub.answer = answer
            do {
                _ = try await sdk.storeStatus(installedVersion: "1.2.0")
                XCTFail("expected \(code)")
            } catch let e as StoreCheckError {
                XCTAssertEqual(e.code, code)
            }
        }
        do {
            _ = try await PatchPilotData().storeStatus()
            XCTFail("expected not_configured")
        } catch let e as StoreCheckError {
            XCTAssertEqual(e.code, "not_configured")
        }
    }

    func testAppStoreIdIsOptionalAndNumeric() throws {
        XCTAssertEqual(try storeSDK().appStoreId, "1234567890")
        XCTAssertNil(try storeSDK(appStoreId: nil).appStoreId)
        XCTAssertThrowsError(try storeSDK(appStoreId: "id123"))
    }
}
