import Foundation
import XCTest
@testable import PatchPilotCore

/// Every update protocol v1 vector (crypto and parse layers) and every bucket vector, against the Swift core.
final class VectorTests: XCTestCase {
    func testVectors() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../../../../docs/spec/vectors/update-protocol-v1.json").standardized
        let file = try JSONReader.parse(Data(contentsOf: url)).fields(["description", "keys", "vectors", "buckets"])
        var ran = 0
        for raw in try file["vectors"].need().list() {
            guard case .object(let v) = raw else { return XCTFail("vector is not an object") }
            ran += 1
            let got: String
            do {
                let now = try Codec.time(try v["now"].need().str())
                let trusted = try JSON.optional(v["trustedRoot"]).map { try UpdateProtocol.parseRoot(try UpdateProtocol.envelope($0).payload) }
                let env = try UpdateProtocol.envelope(try v["document"].need())
                switch try v["kind"].need().str() {
                case "root":
                    _ = try UpdateProtocol.verifyRoot(trusted, env, now: now)
                case "deployment":
                    let d = try UpdateProtocol.verifyDeployment(trusted!, env, now: now)
                    let t = try v["target"].need().fields(["appId", "platform", "runtimeId", "channel"])
                    try UpdateProtocol.checkDevice(
                        d, appId: try t["appId"].need().str(), platform: try t["platform"].need().str(),
                        runtimeId: try t["runtimeId"].need().str(), channel: try t["channel"].need().str(),
                        stored: try JSON.optional(v["storedGeneration"])?.int() ?? 0,
                        contentPayload: try JSON.optional(v["contentPayload"]).map { try Codec.base64(try $0.str()) })
                default:
                    let m = try UpdateProtocol.verifyContent(trusted!, env, now: now)
                    if let t = JSON.optional(v["target"]) {
                        let f = try t.fields(["appId", "platform", "runtimeId"], required: ["appId", "platform", "runtimeId"])
                        try UpdateProtocol.checkTarget(m, appId: try f["appId"].need().str(), platform: try f["platform"].need().str(),
                                                       runtimeId: try f["runtimeId"].need().str())
                    }
                    if case .object(let files)? = JSON.optional(v["artifacts"]) {
                        for a in m.artifacts { if let b = files[a.path] { try UpdateProtocol.checkBytes(a, try Codec.base64(try b.str())) } }
                    }
                }
                got = "ok"
            } catch let f as Fail {
                got = f.code
            }
            let name = try v["name"].need().str()
            XCTAssertEqual(got, try v["expect"].need().str(), name)
        }
        let buckets = try file["buckets"].need().list()
        for raw in buckets {
            let b = try raw.fields(["appId", "channel", "seed", "installationId", "bucket"])
            let got = UpdateProtocol.bucket(appId: try b["appId"].need().str(), channel: try b["channel"].need().str(),
                                            seed: try b["seed"].need().str(), installationId: try b["installationId"].need().str())
            XCTAssertEqual(Int64(got), try b["bucket"].need().int())
        }
        XCTAssertGreaterThan(ran, 40)
        XCTAssertFalse(buckets.isEmpty)
        print("swift sdk: \(ran) vectors, \(buckets.count) buckets")
    }
}
