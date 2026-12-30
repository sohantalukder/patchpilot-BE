import Foundation
import XCTest
@testable import PatchPilotMonitor

let vectorsDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../../docs/spec/vectors").standardized

/// The shared monitor-v1 vectors, the same file the Go server and the Kotlin core pass.
final class VectorTests: XCTestCase {
    private func cases(_ name: String) throws -> [[String: MJSON]] {
        let v = try MJSON.parse(Data(contentsOf: vectorsDir.appendingPathComponent("monitor-v1.json")))
        return (v[name]?.array ?? []).compactMap(\.object)
    }

    func testStrings() throws {
        for c in try cases("strings") {
            XCTAssertEqual(Text.clean(c["in"]!.string!, Int(c["max"]!.int!)), c["out"]!.string!, "clean(\(c["in"]!.string!))")
        }
    }

    func testSecretKeys() throws {
        for c in try cases("secretKeys") { XCTAssertEqual(Text.secretKey(c["key"]!.string!), c["secret"]!.bool!, c["key"]!.string!) }
    }

    func testRedact() throws {
        let all = try cases("redact")
        XCTAssertFalse(all.isEmpty)
        for c in all { XCTAssertEqual(Text.redact(c["in"]!.string!), c["out"]!.string!) }
    }

    func testTrace() throws {
        for c in try cases("trace") { XCTAssertEqual(Text.redactTrace(c["in"]!.string!), c["out"]!.string!) }
    }

    /// Inputs that make a backtracking engine rescan: every rule must stay near linear on 32 KiB.
    func testHostileInputIsFast() {
        let n = 32_768
        let inputs = [
            String(repeating: "eyJ", count: n / 3), "eyJ" + String(repeating: "a", count: n), String(repeating: "a", count: 64) + "@" + String(repeating: "a.", count: n / 2),
            String(repeating: "@", count: n), String(repeating: "1 ", count: n / 2), String(repeating: "1-", count: n / 2),
            String(repeating: "bearer ", count: n / 7), String(repeating: "ppat_", count: n / 5), String(repeating: "http://", count: n / 7),
            String(repeating: "-----BEGIN ", count: n / 11), String(repeating: "a.", count: n / 2) + "@",
        ]
        for s in inputs {
            let t = Date()
            _ = Text.redact(s)
            let ms = Date().timeIntervalSince(t) * 1000
            XCTAssertLessThan(ms, 500, "redact took \(Int(ms)) ms on \(s.prefix(12))…")
        }
    }
}
