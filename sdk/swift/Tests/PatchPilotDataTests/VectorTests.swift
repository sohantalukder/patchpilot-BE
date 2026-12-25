import Foundation
import XCTest
@testable import PatchPilotData

/// Every data protocol v1 vector and flag case, plus the update protocol v1 root and bucket vectors, against this SDK.
final class VectorTests: XCTestCase {
    static let specDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../../../docs/spec/vectors").standardized

    func file(_ name: String) throws -> [String: JSON] {
        guard case .object(let o) = try JSONReader.parse(Data(contentsOf: Self.specDir.appendingPathComponent(name)), maxDepth: 64) else {
            throw Fail("parse")
        }
        return o
    }

    func schema(_ v: JSON) throws -> DataSpec.SchemaRef {
        let s = try v.fields(["name", "major"])
        return .init(name: try s["name"].need().str(), major: try s["major"].need().int())
    }

    func testDataVectors() throws {
        let f = try file("data-protocol-v1.json")
        var ran = 0
        for raw in try f["vectors"].need().list() {
            guard case .object(let v) = raw else { return XCTFail("vector is not an object") }
            ran += 1
            let got: String
            do {
                let now = try Codec.time(try v["now"].need().str())
                let trusted = try UpdateProtocol.parseRoot(try UpdateProtocol.envelope(try v["trustedRoot"].need(), limit: UpdateProtocol.rootEnvelopeLimit).payload)
                let target = try JSON.optional(v["target"]).map { try $0.fields(["appId", "platform", "schema", "channel"], required: ["appId", "platform", "schema"]) }
                if try v["kind"].need().str() == "datadeploy" {
                    let env = try UpdateProtocol.envelope(try v["document"].need(), limit: DataSpec.dataDeployEnvelopeLimit)
                    let d = try DataSpec.verifyDeployment(trusted, env, now: now)
                    if let t = target {
                        try DataSpec.checkDevice(
                            d, appId: try t["appId"].need().str(), platform: try t["platform"].need().str(), schema: try schema(t["schema"].need()),
                            channel: try t["channel"].need().str(), stored: try JSON.optional(v["storedGeneration"])?.int() ?? 0,
                            dataPayload: try JSON.optional(v["contentPayload"]).map { try Codec.base64(try $0.str()) })
                    }
                } else {
                    let env = try UpdateProtocol.envelope(try v["document"].need(), limit: DataSpec.dataEnvelopeLimit)
                    let m = try DataSpec.verifyData(trusted, env, now: now)
                    if let t = target {
                        try DataSpec.checkTarget(m, appId: try t["appId"].need().str(), platform: try t["platform"].need().str(),
                                                     schema: try schema(t["schema"].need()))
                    }
                    if case .object(let files)? = JSON.optional(v["resources"]) {
                        for r in m.resources { if let b = files[r.path] { try DataSpec.checkBytes(r, try Codec.base64(try b.str())) } }
                    }
                }
                got = "ok"
            } catch let fail as Fail {
                got = fail.code
            }
            let expect = try v["expect"].need().str(), name = try v["name"].need().str()
            XCTAssertEqual(got, expect, name)
        }

        let flags = try f["flags"].need().fields(["trustedRoot", "document", "now", "cases"])
        let root = try UpdateProtocol.parseRoot(try UpdateProtocol.envelope(try flags["trustedRoot"].need(), limit: UpdateProtocol.rootEnvelopeLimit).payload)
        let m = try DataSpec.verifyData(root, try UpdateProtocol.envelope(try flags["document"].need(), limit: DataSpec.dataEnvelopeLimit),
                                            now: try Codec.time(try flags["now"].need().str()))
        let cases = try flags["cases"].need().list()
        for raw in cases {
            let c = try raw.fields(["name", "flag", "context", "bucket", "expect"], required: ["name", "flag", "context", "expect"])
            let name = try c["name"].need().str()
            let key = try c["flag"].need().str()
            guard let flag = m.flags.first(where: { $0.key == key }) else { XCTFail("no flag \(key)"); continue }
            let x = try c["context"].need().fields(["appId", "platform", "channel", "appVersion", "installationId", "attributes"])
            guard case .object(let attrs) = try x["attributes"].need() else { throw Fail("parse") }
            let ctx = FlagEvaluator.Context(
                appId: try x["appId"].need().str(), platform: try x["platform"].need().str(), channel: try x["channel"].need().str(),
                appVersion: try x["appVersion"].need().str(), installationId: try x["installationId"].need().str(),
                attributes: try attrs.mapValues { try $0.str() })
            if let b = JSON.optional(c["bucket"]) {
                XCTAssertEqual(FlagEvaluator.bucket(appId: ctx.appId, key: key, seed: flag.seed, installationId: ctx.installationId), try b.int(), name)
            }
            XCTAssertEqual(FlagEvaluator.evaluate(flag, ctx), try c["expect"].need().str(), name)
        }
        XCTAssertEqual(ran, 95)
        XCTAssertEqual(cases.count, 34)
        print("swift data sdk: \(ran) data vectors, \(cases.count) flag cases")
    }

    func testUpdateRootAndBucketVectors() throws {
        let f = try file("update-protocol-v1.json")
        var ran = 0
        for raw in try f["vectors"].need().list() {
            guard case .object(let v) = raw, try v["kind"].need().str() == "root" else { continue }
            ran += 1
            let got: String
            do {
                let now = try Codec.time(try v["now"].need().str())
                let trusted = try JSON.optional(v["trustedRoot"]).map {
                    try UpdateProtocol.parseRoot(try UpdateProtocol.envelope($0, limit: UpdateProtocol.rootEnvelopeLimit).payload)
                }
                _ = try UpdateProtocol.verifyRoot(trusted, try UpdateProtocol.envelope(try v["document"].need(), limit: UpdateProtocol.rootEnvelopeLimit), now: now)
                got = "ok"
            } catch let fail as Fail {
                got = fail.code
            }
            let expect = try v["expect"].need().str(), name = try v["name"].need().str()
            XCTAssertEqual(got, expect, name)
        }
        let buckets = try f["buckets"].need().list()
        for raw in buckets {
            let b = try raw.fields(["appId", "channel", "seed", "installationId", "bucket"])
            let got = UpdateProtocol.bucket(appId: try b["appId"].need().str(), channel: try b["channel"].need().str(),
                                            seed: try b["seed"].need().str(), installationId: try b["installationId"].need().str())
            XCTAssertEqual(Int64(got), try b["bucket"].need().int())
        }
        XCTAssertEqual(ran, 10)
        XCTAssertEqual(buckets.count, 7)
        print("swift data sdk: \(ran) root vectors, \(buckets.count) buckets")
    }

    func testTypedValueAndVersionUnits() throws {
        func value(_ type: String, _ raw: String) -> Bool {
            let doc = #"{"value":"# + raw + "}"
            guard let (tree, raws) = try? JSONReader.parseKeepingValues(Data(doc.utf8), maxDepth: 64),
                  case .object(let o) = tree else { return false }
            return (try? DataSpec.checkValue(.init(type: type, raw: raws["value"]!, value: o["value"]!))) != nil
        }
        XCTAssertTrue(value("double", "1e-400"), "underflow is finite")
        XCTAssertFalse(value("double", "1e400"))
        XCTAssertTrue(value("double", "-0"))
        XCTAssertTrue(value("json", "null"), "null is a json value")
        XCTAssertFalse(value("bool", "null"))
        XCTAssertTrue(value("json", String(repeating: "[", count: 32) + String(repeating: "]", count: 32)))
        XCTAssertFalse(value("json", String(repeating: "[", count: 33) + String(repeating: "]", count: 33)))
        XCTAssertTrue(value("int", "9223372036854775807"))
        XCTAssertFalse(value("int", "9223372036854775808"))
        XCTAssertNil(try? JSONReader.parse(Data("01".utf8)))
        XCTAssertNil(try? JSONReader.parse(Data("1.".utf8)))
        XCTAssertEqual(AppVersion("1.2"), AppVersion("1.2.0"))
        XCTAssertTrue(AppVersion("7")! < AppVersion("7.0.1")!)
        XCTAssertTrue(AppVersion("2.9.0")! < AppVersion("2.10.0")!)
        XCTAssertNil(AppVersion("1.2.3.4"))
        XCTAssertNil(AppVersion("01.2"))
        XCTAssertNil(AppVersion("1.2.3-beta"))
        XCTAssertNil(AppVersion("1234567890"))
        XCTAssertNil(AppVersion(""))
    }
}
