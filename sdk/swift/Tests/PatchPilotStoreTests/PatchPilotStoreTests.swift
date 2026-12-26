import XCTest
import PatchPilotData
@testable import PatchPilotStore

/// check() maps PatchPilot's answer; the HTTP side is tested in PatchPilotDataTests against a stubbed URLProtocol.
final class PatchPilotStoreTests: XCTestCase {
    private func store(_ s: StoreStatus, appStoreId: String? = "1") -> PatchPilotStore {
        PatchPilotStore(status: { s }, appStoreId: { appStoreId })
    }

    func testCheckMapsTheAnswer() async throws {
        let available = try await store(StoreStatus(status: "update_available", latestVersion: "1.3.0", priority: nil)).check()
        XCTAssertEqual(available, StoreUpdate(latestVersion: "1.3.0"))
        let upToDate = try await store(StoreStatus(status: "up_to_date", latestVersion: "1.3.0", priority: nil)).check()
        XCTAssertNil(upToDate)
        let unknown = try await store(StoreStatus(status: "unknown", latestVersion: nil, priority: nil)).check()
        XCTAssertNil(unknown)
    }

    func testCheckPassesFailuresOn() async {
        let s = PatchPilotStore(data: PatchPilotData())
        do {
            _ = try await s.check()
            XCTFail("an unconfigured SDK can't check")
        } catch let e as StoreCheckError {
            XCTAssertEqual(e.code, "not_configured")
        } catch {
            XCTFail("\(error)")
        }
    }

    #if canImport(UIKit)
    @MainActor
    func testOpenStoreNeedsAnAppStoreId() {
        XCTAssertFalse(store(StoreStatus(status: "unknown", latestVersion: nil, priority: nil), appStoreId: nil).openStore(from: UIViewController()))
    }
    #endif
}
