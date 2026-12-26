import CryptoKit
import Foundation
import XCTest
@testable import PatchPilotData

/// Engine scenarios through the public API: real signatures, a fake network, a temp directory.
final class EngineTests: XCTestCase {
    let app = "11111111-1111-4111-8111-111111111111"
    let org = "22222222-2222-4222-8222-222222222222"
    let seed = "seed-for-engine-tests"
    let rootKey = P256.Signing.PrivateKey(), contentKey = P256.Signing.PrivateKey(), deployKey = P256.Signing.PrivateKey()
    let now = try! Codec.time("2026-12-25T00:00:00Z")
    var base: URL!
    var http: FakeHTTP!

    override func setUp() {
        base = FileManager.default.temporaryDirectory.appendingPathComponent("pp-data-\(UUID().uuidString)")
        http = FakeHTTP()
    }

    override func tearDown() { try? FileManager.default.removeItem(at: base) }

    final class FakeHTTP: DataHTTP, @unchecked Sendable {
        var check: () throws -> (Int, String) = { (200, #"{"status":"no_update"}"#) }
        var blobs: [String: Data] = [:]
        /// URL whose download stops with a network error after its first byte.
        var interrupt: String?
        var lastBody = ""

        func post(_ url: URL, body: Data, maxBytes: Int) async throws -> (Int, Data) {
            precondition(url.absoluteString.hasSuffix("/v1/data/check"))
            lastBody = String(decoding: body, as: UTF8.self)
            let (s, b) = try check()
            return (s, Data(b.utf8))
        }

        func download(_ url: URL, to file: URL, maxBytes: Int64) async throws {
            guard let b = blobs[url.absoluteString] else { throw URLError(.fileDoesNotExist) }
            if interrupt == url.absoluteString {
                try b.prefix(1).write(to: file)
                throw URLError(.networkConnectionLost)
            }
            guard Int64(b.count) <= maxBytes else { throw Fail("digest") }
            try b.write(to: file)
        }
    }

    // MARK: signed documents

    func kid(_ k: P256.Signing.PrivateKey) -> String { Codec.hex(Codec.sha256(k.publicKey.derRepresentation)) }

    func sign(_ type: String, _ payload: String, _ key: P256.Signing.PrivateKey) -> [(String, Any?)] {
        let body = Data(payload.utf8)
        let s = try! key.signature(for: UpdateProtocol.pae(type, body))
        return [("payloadType", type), ("payload", body.base64EncodedString()),
                ("signatures", [[("keyid", kid(key)), ("sig", s.derRepresentation.base64EncodedString())] as [(String, Any?)]] as [Any?])]
    }

    func text(_ v: [(String, Any?)]) -> String { String(decoding: JSONWriter.write(v), as: UTF8.self) }

    /// ECDSA signatures are randomized, so the root is signed once: the embedded file must be the same bytes on every start.
    lazy var root: [(String, Any?)] = rootDoc()

    func rootDoc() -> [(String, Any?)] {
        let keys: [(String, Any?)] = [rootKey, contentKey, deployKey].map {
            (kid($0), [("alg", "ecdsa-p256-sha256"), ("publicKey", $0.publicKey.derRepresentation.base64EncodedString())] as [(String, Any?)])
        }
        let role = { (k: P256.Signing.PrivateKey) -> [(String, Any?)] in [("keyids", [self.kid(k)]), ("threshold", Int64(1))] }
        return sign(UpdateProtocol.rootType, text([
            ("schema", Int64(1)), ("version", Int64(1)), ("appId", app), ("expiresAt", "2099-01-01T00:00:00Z"), ("keys", keys),
            ("roles", [("root", role(rootKey)), ("content", role(contentKey)),
                       ("deployment", role(deployKey) + [("channels", ["production"])])] as [(String, Any?)]),
        ]), rootKey)
    }

    func embedded(major: Int64 = 2, title: String = "Default title", appStoreId: String? = nil) -> Data {
        JSONWriter.write([
            ("format", Int64(1)), ("deliveryUrl", "https://data.test/"), ("organizationId", org), ("appId", app), ("platform", "ios"),
            ("channel", "production"), ("schema", [("name", "main"), ("major", major)] as [(String, Any?)]),
            ("defaults", [("title", [("type", "string"), ("value", title)] as [(String, Any?)]),
                          ("limit", [("type", "int"), ("value", Int64(5))] as [(String, Any?)])] as [(String, Any?)]),
            ("root", root),
        ] + (appStoreId.map { [("appStoreId", $0)] } ?? []) as [(String, Any?)])
    }

    struct Revision {
        let id: String
        let title: String
        let files: [String: Data]
        var major: Int64 = 2

        func manifest(_ t: EngineTests) -> String {
            let resources: [Any?] = files.keys.sorted().map { p in
                [("path", p), ("sha256", Codec.hex(Codec.sha256(files[p]!))), ("sizeBytes", Int64(files[p]!.count)),
                 ("contentType", "application/json")] as [(String, Any?)]
            }
            let flag: [(String, Any?)] = [
                ("key", "checkout"),
                ("variants", [("off", [("type", "bool"), ("value", false)] as [(String, Any?)]),
                              ("on", [("type", "bool"), ("value", true)] as [(String, Any?)])] as [(String, Any?)]),
                ("default", "off"), ("seed", "seed-checkout-flag"),
                ("rules", [[("conditions", [[("field", "attribute"), ("name", "tier"), ("op", "eq"), ("value", "gold")] as [(String, Any?)]] as [Any?]),
                            ("variant", "on")] as [(String, Any?)]] as [Any?]),
            ]
            return t.text([
                ("dataVersion", Int64(1)), ("appId", t.app), ("platform", "ios"), ("revisionId", id),
                ("schema", [("name", "main"), ("major", major)] as [(String, Any?)]),
                ("config", [("title", [("type", "string"), ("value", title)] as [(String, Any?)]),
                            ("ratio", [("type", "double"), ("value", JSON.number("0.25"))] as [(String, Any?)]),
                            ("theme", [("type", "json"), ("value", JSON.object(["accent": .string("#0a84ff")]))] as [(String, Any?)])] as [(String, Any?)]),
                ("flags", [flag] as [Any?]), ("resources", resources), ("createdAt", "2026-12-24T00:00:00Z"),
            ])
        }
    }

    func step(_ r: Revision, _ gen: Int64, action: String = "activate", bp: Int64 = 10000, major: Int64 = 2,
              expires: String = "2027-03-01T00:00:00Z") -> String {
        text([
            ("deploymentVersion", Int64(1)), ("deploymentId", "44444444-4444-4444-8444-444444444444"), ("appId", app), ("platform", "ios"),
            ("schema", [("name", "main"), ("major", major)] as [(String, Any?)]), ("channel", "production"), ("generation", gen),
            ("action", action), ("revisionId", r.id), ("contentDigest", Codec.hex(Codec.sha256(Data(r.manifest(self).utf8)))),
            ("rolloutBasisPoints", bp), ("rolloutSeed", seed), ("notBefore", "2026-12-01T00:00:00Z"), ("expiresAt", expires),
            ("policyVersion", Int64(1)), ("approvalDigest", String(repeating: "ab", count: 32)),
        ])
    }

    func offer(_ r: Revision, gen: Int64, bp: Int64 = 10000, expires: String = "2027-03-01T00:00:00Z", base cdn: String = "https://cdn.test") {
        let resources: [Any?] = r.files.keys.sorted().map { p in
            http.blobs["\(cdn)/\(r.id)/\(p)"] = r.files[p]!
            return [("path", p), ("url", "\(cdn)/\(r.id)/\(p)"), ("sha256", Codec.hex(Codec.sha256(r.files[p]!))),
                    ("sizeBytes", Int64(r.files[p]!.count))] as [(String, Any?)]
        }
        let body = text([
            ("status", "data_available"),
            ("deployment", sign(DataSpec.dataDeployType, step(r, gen, bp: bp, major: r.major, expires: expires), deployKey)),
            ("data", sign(DataSpec.dataType, r.manifest(self), contentKey)), ("resources", resources),
        ])
        http.check = { (200, body) }
    }

    func sdk(major: Int64 = 2, title: String = "Default title") throws -> PatchPilotData {
        let s = PatchPilotData()
        let t = now
        try s.configure(embeddedFile: embedded(major: major, title: title), directory: base, http: http, now: { t })
        return s
    }

    let r1 = Revision(id: "55555555-5555-4555-8555-555555555555", title: "Hello", files: ["strings/en.json": Data(#"{"hi":"Hello"}"#.utf8)])
    let r2 = Revision(id: "66666666-6666-4666-8666-666666666666", title: "Second", files: ["strings/en.json": Data(#"{"hi":"Hi"}"#.utf8),
                                                                                         "img/a.json": Data("[1,2,3]".utf8)])

    // MARK: scenarios

    func testHappyPathAndRestart() async throws {
        let s = try sdk()
        XCTAssertNil(s.revisionId)
        XCTAssertEqual(s.string("title"), "Default title")
        XCTAssertEqual(s.int("limit"), 5)
        XCTAssertNil(s.flag("checkout"), "no revision, no flags")

        let noUpdate = await s.refresh()
        XCTAssertEqual(noUpdate.status, "no_update")
        XCTAssertTrue(http.lastBody.contains(#""schema":{"name":"main","major":2}"#) && http.lastBody.contains(#""generation":0"#))
        XCTAssertFalse(http.lastBody.contains("tier"), "attributes never leave the device")

        var changes = s.changes.makeAsyncIterator()
        _ = await changes.next()
        offer(r1, gen: 1)
        let ok = await s.refresh()
        XCTAssertEqual(ok, RefreshResult(status: "data_available", revisionId: r1.id))
        let changed = await changes.next()
        XCTAssertEqual(changed, .some(r1.id))
        XCTAssertEqual(s.string("title"), "Hello")
        XCTAssertEqual(s.double("ratio"), 0.25)
        XCTAssertEqual(s.json("theme"), Data(##"{"accent":"#0a84ff"}"##.utf8))
        XCTAssertEqual(s.int("limit"), 5, "keys the revision lacks fall back to the defaults")
        XCTAssertNil(s.bool("title"), "wrong type")
        XCTAssertEqual(s.flag("checkout", context: FlagContext(appVersion: "1.0", attributes: ["tier": "gold"])), FlagValue(variant: "on", value: .bool(true)))
        XCTAssertEqual(s.flag("checkout", context: FlagContext(appVersion: "1.0"))?.variant, "off")
        XCTAssertEqual(try String(contentsOf: XCTUnwrap(s.resource("strings/en.json")), encoding: .utf8), #"{"hi":"Hello"}"#)
        XCTAssertNil(s.resource("../state.json"))

        let again = try sdk()
        XCTAssertEqual(again.revisionId, r1.id, "a restart loads the verified revision")
        XCTAssertEqual(again.string("title"), "Hello")

        offer(r2, gen: 2)
        let second = await again.refresh()
        XCTAssertTrue(http.lastBody.contains(#""generation":1"#), "the restarted engine reports its stored generation")
        XCTAssertEqual(second.revisionId, r2.id)
        XCTAssertEqual(again.string("title"), "Second")
        XCTAssertFalse(FileManager.default.fileExists(atPath: base.appendingPathComponent("\(app)/revisions/\(r1.id)").path), "old revision removed")
    }

    func testFailuresKeepLastGood() async throws {
        let s = try sdk()
        offer(r1, gen: 1)
        _ = await s.refresh()
        XCTAssertEqual(s.revisionId, r1.id)

        func expect(_ code: String, _ why: String) async {
            let r = await s.refresh()
            XCTAssertEqual(r.error, code, why)
            XCTAssertEqual(s.revisionId, r1.id, why)
            XCTAssertEqual(s.string("title"), "Hello", why)
        }

        offer(r2, gen: 2)
        http.blobs["https://cdn.test/\(r2.id)/img/a.json"] = Data("[1,2,4]".utf8)
        await expect("digest", "tampered resource")

        offer(r2, gen: 2)
        http.blobs["https://cdn.test/\(r2.id)/img/a.json"] = Data("[1,2,3] ".utf8)
        await expect("digest", "resource longer than signed")

        offer(r2, gen: 2)
        http.interrupt = "https://cdn.test/\(r2.id)/strings/en.json"
        await expect("network", "interrupted download")
        http.interrupt = nil
        XCTAssertEqual((try? FileManager.default.contentsOfDirectory(atPath: base.appendingPathComponent("\(app)/tmp").path))?.count ?? 0, 0,
                       "no partial download left")

        offer(r2, gen: 2, expires: "2026-12-24T00:00:00Z")
        await expect("expired", "expired step")

        offer(r2, gen: 1)
        await expect("generation", "same generation replayed")
        offer(r2, gen: 0)
        await expect("parse", "generation zero")

        var other = r2
        other.major = 3
        offer(other, gen: 2)
        await expect("target", "schema major mismatch")

        offer(r2, gen: 2, base: "http://cdn.test")
        await expect("url", "plain http outside loopback")

        http.check = { (500, "") }
        await expect("http_500", "server error")
        http.check = { throw URLError(.notConnectedToInternet) }
        await expect("network", "offline")
        http.check = { (503, "") }
        let busy = await s.refresh()
        XCTAssertEqual(busy, RefreshResult(status: "temporarily_unavailable", revisionId: r1.id))

        offer(r2, gen: 2)
        let ok = await s.refresh()
        XCTAssertEqual(ok.revisionId, r2.id, "the interrupted download succeeds on retry")
    }

    func testWithdrawReturnsToDefaults() async throws {
        let s = try sdk()
        offer(r1, gen: 1)
        _ = await s.refresh()
        let w = text([("status", "withdrawn"), ("deployment", sign(DataSpec.dataDeployType, step(r1, 2, action: "withdraw"), deployKey))])
        http.check = { (200, w) }
        let r = await s.refresh()
        XCTAssertEqual(r, RefreshResult(status: "withdrawn", revisionId: nil))
        XCTAssertNil(s.revisionId)
        XCTAssertEqual(s.string("title"), "Default title")
        XCTAssertNil(s.resource("strings/en.json"))
        XCTAssertNil(try sdk().revisionId, "the withdrawal persists")
        let replay = await s.refresh()
        XCTAssertEqual(replay.error, "generation")
    }

    func testRolloutAndNewEmbeddedFile() async throws {
        let s = try sdk()
        _ = await s.refresh()
        let id = try XCTUnwrap(http.lastBody.components(separatedBy: #""installationId":""#).last?.prefix { $0 != "\"" }).description
        let b = UpdateProtocol.bucket(appId: app, channel: "production", seed: seed, installationId: id)
        if b > 0 {
            offer(r1, gen: 1, bp: Int64(b))
            let out = await s.refresh()
            XCTAssertEqual(out.status, "no_update", "outside the rollout")
        }
        offer(r1, gen: 1, bp: Int64(b + 1))
        let inside = await s.refresh()
        XCTAssertEqual(inside.revisionId, r1.id)

        let replayBody = http.check

        let updated = try sdk(title: "New default")
        XCTAssertEqual(updated.revisionId, r1.id, "a new embedded file for the same target keeps the active revision")
        XCTAssertEqual(updated.int("limit"), 5)
        _ = await updated.refresh()
        XCTAssertTrue(http.lastBody.contains(#""installationId":"\#(id)""#), "the installation ID survives")
        XCTAssertTrue(http.lastBody.contains(#""generation":1"#), "the generation survives")
        http.check = replayBody
        let replay = await updated.refresh()
        XCTAssertEqual(replay.error, "generation", "the old step can't replay after an embedded change")

        let major3 = try sdk(major: 3)
        XCTAssertNil(major3.revisionId, "a new schema major drops the active revision")
        XCTAssertEqual(major3.string("title"), "Default title")
        XCTAssertFalse(FileManager.default.fileExists(atPath: base.appendingPathComponent("\(app)/revisions/\(r1.id)").path))
        _ = await major3.refresh()
        XCTAssertTrue(http.lastBody.contains(#""generation":0"#), "the new major is its own data target")
        var r3 = r2
        r3.major = 3
        offer(r3, gen: 1)
        let next = await major3.refresh()
        XCTAssertEqual(next.revisionId, r3.id, "a step for the new major works")
        XCTAssertEqual(major3.string("title"), "Second")
    }

    func testEmbeddedFileChecks() throws {
        XCTAssertThrowsError(try PatchPilotData().configure(embeddedFile: Data("{}".utf8), directory: base))
        let http = String(decoding: embedded(), as: UTF8.self).replacingOccurrences(of: "https://data.test/", with: "http://data.test")
        XCTAssertThrowsError(try PatchPilotData().configure(embeddedFile: Data(http.utf8), directory: base))
        let local = String(decoding: embedded(), as: UTF8.self).replacingOccurrences(of: "https://data.test/", with: "http://127.0.0.1:8080")
        XCTAssertNoThrow(try PatchPilotData().configure(embeddedFile: Data(local.utf8), directory: base))
    }
}
