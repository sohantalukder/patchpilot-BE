import Foundation
import XCTest
@testable import PatchPilotMonitor

/// Records a real ingest's answers.
private final class Recording: MonitorHTTP, @unchecked Sendable {
    let real = URLSessionMonitorHTTP()
    var answers: [(Int, MJSON?)] = []
    func post(_ url: String, body: Data) throws -> HTTPAnswer {
        let a = try real.post(url, body: body)
        answers.append((a.status, try? MJSON.parse(a.body)))
        return a
    }
}

/// The core against a real ingest-api, only when PP_LIVE_INGEST is set: `<ingest URL> <organization ID> <app ID>` for
/// an iOS app with monitoring on. The decoder there is the Go one, so this proves the two sides agree.
final class LiveIngestTests: XCTestCase {
    func testRecordsReachIngest() throws {
        guard let live = ProcessInfo.processInfo.environment["PP_LIVE_INGEST"]?.split(separator: " ").map(String.init), live.count == 3 else {
            throw XCTSkip("PP_LIVE_INGEST is not set")
        }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("live-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let embedded = Data("""
        {"format":1,"ingestUrl":"\(live[0])","organizationId":"\(live[1])","appId":"\(live[2])","platform":"ios","channel":"production","capture":{"screenshot":false,"video":false,"taps":false}}
        """.utf8)
        let http = Recording()
        let core = Core(env: MonitorEnvironment(dir: dir, embeddedJSON: embedded, appVersion: "4.2.0", appBuild: "412", osVersion: "18.2", device: ["model": "Mac"]),
                        embedded: Embedded.parse(embedded)!, options: MonitorOptions(), http: http)
        core.start()
        core.onForeground()
        core.setConsent(.granted)
        core.log(.warning, "paid by jane@example.com with 4111 1111 1111 1111", [("password", "x"), ("cart", "c-1")])
        core.addStep("Tapped Pay")
        core.captureException(Records.ErrorInput(exceptions: [MonitorException(type: "TypeError", message: "live check", language: "javascript",
                                                                                 frames: [MonitorFrame(function: "pay", file: "index.bundle", line: 1, column: 1042)])],
                                                 handled: false, mechanism: "jsGlobal"), fatal: false)
        core.sendTestError()
        core.drain()
        XCTAssertEqual(http.answers.first?.0, 200)
        let records = http.answers.dropFirst()
        let accepted = records.reduce(0) { $0 + ($1.1?["accepted"]?.int ?? 0) }
        let invalid = records.reduce(0) { $0 + ($1.1?["invalid"]?.int ?? 0) }
        print("live ingest: \(records.map(\.0)) accepted=\(accepted) invalid=\(invalid)")
        XCTAssertEqual(invalid, 0)
        XCTAssertEqual(accepted, 4, "started, log, two errors")
    }
}
