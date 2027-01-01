import Foundation
import XCTest
@testable import PatchPilotMonitor

/// MetricKit crash and hang payloads turned into error records (ADR-0054), on a payload in the form
/// `MXDiagnosticPayload.jsonRepresentation()` writes.
final class MetricKitTests: XCTestCase {
    private let payload = """
    {"timeStampBegin":"2027-01-01 09:00:00 +0000","timeStampEnd":"2027-01-01 10:00:00 +0000",
     "crashDiagnostics":[{"diagnosticMetaData":{"exceptionType":1,"signal":11,"terminationReason":"Namespace SIGNAL, Code 11"},
       "callStackTree":{"callStackPerThread":true,"callStacks":[
         {"threadAttributed":false,"callStackRootFrames":[{"binaryUUID":"AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE","binaryName":"libsystem_kernel.dylib","offsetIntoBinaryTextSegment":4096,"address":8192}]},
         {"threadAttributed":true,"callStackRootFrames":[{"binaryUUID":"11111111-2222-3333-4444-555555555555","binaryName":"Shop","offsetIntoBinaryTextSegment":100,"address":4294967396,
           "subFrames":[{"binaryUUID":"11111111-2222-3333-4444-555555555555","binaryName":"Shop","offsetIntoBinaryTextSegment":200,"address":4294967496,
             "subFrames":[{"binaryUUID":"AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE","binaryName":"libsystem_kernel.dylib","offsetIntoBinaryTextSegment":10,"address":4106}]}]}]}]}}],
     "hangDiagnostics":[{"diagnosticMetaData":{"hangDuration":"3.5 sec"},
       "callStackTree":{"callStacks":[{"threadAttributed":true,"callStackRootFrames":[{"binaryUUID":"11111111-2222-3333-4444-555555555555","binaryName":"Shop","offsetIntoBinaryTextSegment":300,"address":4294967596}]}]}}]}
    """

    func testCrashesAndHangsBecomeErrorRecords() throws {
        let now = MetricKitReports.parseTime("2027-01-02 00:00:00 +0000")!
        let reports = MetricKitReports.reports(Data(payload.utf8), appBinaries: ["Shop"], now: now)
        XCTAssertEqual(reports.map(\.mechanism), ["osCrash", "osHang"])
        XCTAssertEqual(reports[0].time, MetricKitReports.parseTime("2027-01-01 10:00:00 +0000"))
        let crash = reports[0].record
        let ex = crash["exceptions"]?.array?.first
        XCTAssertEqual(ex?["type"], .string("SIGSEGV"))
        XCTAssertEqual(ex?["message"], .string("Namespace SIGNAL, Code 11"))
        XCTAssertEqual(crash["handled"], .bool(false))
        let frames = ex?["frames"]?.array ?? []
        XCTAssertEqual(frames.count, 3, "the attributed thread's chain, innermost first")
        XCTAssertEqual(frames[0]["address"], .string("0x100000064"))
        XCTAssertEqual(frames[0]["inApp"], .bool(true))
        XCTAssertEqual(frames[2]["inApp"], .bool(false))
        let images = crash["images"]?.array ?? []
        XCTAssertEqual(images.count, 2)
        let shop = images[Int(frames[0]["image"]!.int!)]
        XCTAssertEqual(shop["id"], .string("11111111222233334444555555555555"))
        XCTAssertEqual(shop["base"], .string("0x100000000"), "the address minus its offset into the binary")
        XCTAssertEqual(crash["threads"]?.array?.count, 1)
        let hang = reports[1].record["exceptions"]?.array?.first
        XCTAssertEqual(hang?["type"], .string("AppHang"))
        XCTAssertEqual(hang?["message"], .string("The main thread was blocked for 3.5 sec"))
    }

    func testAPayloadWithoutStacksOrInTheFutureIsBounded() {
        XCTAssertTrue(MetricKitReports.reports(Data(#"{"crashDiagnostics":[{"diagnosticMetaData":{"signal":6}}]}"#.utf8), appBinaries: [], now: 1).isEmpty)
        XCTAssertTrue(MetricKitReports.reports(Data("not json".utf8), appBinaries: [], now: 1).isEmpty)
        let future = MetricKitReports.reports(Data(payload.utf8), appBinaries: [], now: 1_000)
        XCTAssertEqual(future.first?.time, 1_000, "a time after now is clamped")
    }
}
