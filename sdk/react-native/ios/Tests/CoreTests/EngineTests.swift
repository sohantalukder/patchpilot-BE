import CryptoKit
import Foundation
import XCTest
@testable import PatchPilotCore

/// The same engine scenarios as the Android EngineCheck: real signatures, a fake network, a temp directory.
final class EngineTests: XCTestCase {
    let app = "11111111-1111-4111-8111-111111111111"
    let org = "22222222-2222-4222-8222-222222222222"
    let runtime = "33333333-3333-4333-8333-333333333333"
    let seed = "seed-for-engine-tests"
    let rootKey = P256.Signing.PrivateKey(), contentKey = P256.Signing.PrivateKey(), deployKey = P256.Signing.PrivateKey()

    func kid(_ k: P256.Signing.PrivateKey) -> String { Codec.hex(Codec.sha256(k.publicKey.derRepresentation)) }

    func sign(_ type: String, _ payload: String, _ keys: P256.Signing.PrivateKey...) -> [(String, Any?)] {
        let body = Data(payload.utf8)
        let sigs: [Any?] = keys.map { k in
            let s = try! k.signature(for: UpdateProtocol.pae(type, body))
            return [("keyid", kid(k)), ("sig", s.derRepresentation.base64EncodedString())] as [(String, Any?)]
        }
        return [("payloadType", type), ("payload", body.base64EncodedString()), ("signatures", sigs)]
    }

    func rootDoc() -> [(String, Any?)] {
        let keys: [(String, Any?)] = [rootKey, contentKey, deployKey].map {
            (kid($0), [("alg", "ecdsa-p256-sha256"), ("publicKey", $0.publicKey.derRepresentation.base64EncodedString())] as [(String, Any?)])
        }
        let role = { (k: P256.Signing.PrivateKey) -> [(String, Any?)] in [("keyids", [self.kid(k)]), ("threshold", Int64(1))] }
        let payload = String(decoding: JSONWriter.write([
            ("schema", Int64(1)), ("version", Int64(1)), ("appId", app), ("expiresAt", "2099-01-01T00:00:00Z"), ("keys", keys),
            ("roles", [("root", role(rootKey)), ("content", role(contentKey)),
                       ("deployment", role(deployKey) + [("channels", ["production", "staging"])])] as [(String, Any?)]),
        ] as [(String, Any?)]), as: UTF8.self)
        return sign(UpdateProtocol.rootType, payload, rootKey)
    }

    struct Update {
        let id: String
        let files: [String: Data]
        func manifest(_ t: EngineTests) -> String {
            let arts: [Any?] = files.keys.sorted().map { p in
                [("path", p), ("sha256", Codec.hex(Codec.sha256(files[p]!))), ("sizeBytes", Int64(files[p]!.count))] as [(String, Any?)]
            }
            return String(decoding: JSONWriter.write([
                ("manifestVersion", Int64(1)), ("appId", t.app), ("platform", "ios"), ("runtimeId", t.runtime), ("updateId", id),
                ("format", "rn-hermes-bundle-v1"), ("entry", "main.jsbundle"), ("dataSchema", [("from", Int64(0)), ("to", Int64(0))] as [(String, Any?)]),
                ("artifacts", arts), ("createdAt", "2026-12-25T00:00:00Z"),
            ] as [(String, Any?)]), as: UTF8.self)
        }
    }

    func deployment(_ u: Update, _ gen: Int64, action: String = "activate", bp: Int64 = 10000) -> String {
        String(decoding: JSONWriter.write([
            ("deploymentVersion", Int64(1)), ("deploymentId", "44444444-4444-4444-8444-444444444444"), ("appId", app), ("platform", "ios"),
            ("runtimeId", runtime), ("channel", "production"), ("generation", gen), ("action", action), ("updateId", u.id),
            ("contentDigest", Codec.hex(Codec.sha256(Data(u.manifest(self).utf8)))), ("rolloutBasisPoints", bp), ("rolloutSeed", seed),
            ("notBefore", "2026-01-01T00:00:00Z"), ("expiresAt", "2026-12-31T00:00:00Z"), ("policyVersion", Int64(1)),
            ("approvalDigest", String(repeating: "ab", count: 32)),
        ] as [(String, Any?)]), as: UTF8.self)
    }

    final class FakeHTTP: HTTPClient {
        var check: () throws -> (Int, String) = { (200, #"{"status":"no_update"}"#) }
        var blobs: [String: Data] = [:]
        var events: () -> Int = { 202 }
        var lastBody = ""
        var eventBodies: [String] = []
        func postJSON(_ url: String, body: Data, maxBytes: Int) throws -> (Int, Data) {
            if url.hasSuffix("/v1/events") {
                eventBodies.append(String(decoding: body, as: UTF8.self))
                return (events(), Data())
            }
            lastBody = String(decoding: body, as: UTF8.self)
            let (s, b) = try check()
            return (s, Data(b.utf8))
        }
        func get(_ url: String, chunk: (Data) throws -> Void) throws {
            guard let b = blobs[url] else { throw URLError(.fileDoesNotExist) }
            try chunk(b)
        }
    }

    func offer(_ http: FakeHTTP, _ u: Update, gen: Int64, bp: Int64 = 10000, signer: P256.Signing.PrivateKey? = nil, base: String = "https://cdn.test") {
        let downloads: [Any?] = u.files.keys.sorted().map { p in
            http.blobs["\(base)/\(u.id)/\(p)"] = u.files[p]!
            return [("path", p), ("url", "\(base)/\(u.id)/\(p)"), ("sha256", Codec.hex(Codec.sha256(u.files[p]!))),
                    ("sizeBytes", Int64(u.files[p]!.count)), ("expireTime", "2026-12-25T01:00:00Z")] as [(String, Any?)]
        }
        let body = String(decoding: JSONWriter.write([
            ("status", "update_available"), ("deployment", sign(UpdateProtocol.deploymentType, deployment(u, gen, bp: bp), signer ?? deployKey)),
            ("content", sign(UpdateProtocol.contentType, u.manifest(self), contentKey)), ("downloads", downloads),
        ] as [(String, Any?)]), as: UTF8.self)
        http.check = { (200, body) }
    }

    func testScenarios() throws {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("pp-engine-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: base) }
        let embeddedData = JSONWriter.write([
            ("schema", Int64(1)), ("deliveryUrl", "https://updates.test"), ("organizationId", org), ("appId", app), ("platform", "ios"),
            ("runtimeId", runtime), ("fingerprint", "rn1-" + String(repeating: "0", count: 64)), ("channel", "production"), ("root", rootDoc()),
        ] as [(String, Any?)])
        let embedded = try Embedded.parse(embeddedData)
        let http = FakeHTTP()
        let now = try Codec.time("2026-12-25T00:00:00Z")
        func engine(_ binary: String = "1") -> Engine { Engine(base: base, embedded: embedded, binaryVersion: binary, http: http, now: { now }) }
        func text(_ u: URL?) -> String? { u.flatMap { try? String(contentsOf: $0, encoding: .utf8) } }

        var e = engine()
        XCTAssertNil(e.launchBundle(), "fresh install launches the embedded bundle")
        XCTAssertEqual(e.check().status, "no_update")
        XCTAssertTrue(http.lastBody.contains(#""runtimeId":"\#(runtime)""#) && http.lastBody.contains(#""generation":0"#))

        let u1 = Update(id: "55555555-5555-4555-8555-555555555555", files: ["main.jsbundle": Data("bundle-one".utf8), "assets/logo.png": Data([1, 2, 3])])
        offer(http, u1, gen: 1)
        XCTAssertEqual(e.check(), CheckResult(status: "update_available", updateId: u1.id))
        XCTAssertEqual(e.status()["running"] as? String, "embedded", "the running process keeps the embedded bundle")

        e = engine()
        let f1 = e.launchBundle()
        XCTAssertEqual(text(f1), "bundle-one")
        XCTAssertTrue(FileManager.default.fileExists(atPath: f1!.deletingLastPathComponent().appendingPathComponent("assets/logo.png").path))
        e.promote()
        XCTAssertEqual(e.status()["currentUpdateId"] as? String, u1.id)

        XCTAssertEqual(e.check().error, "generation", "replayed generation is refused")

        let u2 = Update(id: "66666666-6666-4666-8666-666666666666", files: ["main.jsbundle": Data("bundle-two".utf8)])
        offer(http, u2, gen: 2)
        http.blobs["https://cdn.test/\(u2.id)/main.jsbundle"] = Data("bundle-twX".utf8)
        XCTAssertEqual(e.check().error, "digest", "altered download is refused")
        XCTAssertNil(e.status()["pendingUpdateId"] as? String)

        offer(http, u2, gen: 2, signer: contentKey)
        XCTAssertEqual(e.check().error, "threshold", "deployment signed by the wrong role")
        offer(http, u2, gen: 2, base: "http://cdn.test")
        XCTAssertEqual(e.check().error, "url", "plain http download outside loopback")

        offer(http, u2, gen: 2)
        XCTAssertEqual(e.check().updateId, u2.id)
        XCTAssertEqual(text(engine().launchBundle()), "bundle-two", "start 1")
        XCTAssertEqual(text(engine().launchBundle()), "bundle-two", "start 2")
        e = engine()
        XCTAssertEqual(text(e.launchBundle()), "bundle-one", "start 3 quarantines u2 and runs u1")
        XCTAssertTrue((e.status()["quarantined"] as? [String] ?? []).contains(u2.id))
        offer(http, u2, gen: 3)
        XCTAssertEqual(e.check().status, "quarantined")

        try Data("evil".utf8).write(to: base.appendingPathComponent("updates/\(u1.id)/main.jsbundle"))
        e = engine()
        XCTAssertNil(e.launchBundle(), "tampered update falls back to embedded")

        let u3 = Update(id: "77777777-7777-4777-8777-777777777777", files: ["main.jsbundle": Data("bundle-three".utf8)])
        offer(http, u3, gen: 4)
        XCTAssertEqual(e.check().updateId, u3.id)
        e = engine(); _ = e.launchBundle(); e.promote()
        let w = String(decoding: JSONWriter.write([
            ("status", "withdrawn"), ("deployment", sign(UpdateProtocol.deploymentType, deployment(u3, 5, action: "withdraw"), deployKey)),
        ] as [(String, Any?)]), as: UTF8.self)
        http.check = { (200, w) }
        XCTAssertEqual(e.check().status, "withdrawn")
        XCTAssertNil(engine().launchBundle(), "after withdrawal the embedded bundle runs")

        http.check = { (503, "") }
        XCTAssertEqual(engine().check().status, "temporarily_unavailable")
        http.check = { throw URLError(.notConnectedToInternet) }
        XCTAssertEqual(engine().check().error, "network")

        let inst = engine().status()["installationId"] as! String
        let b = UpdateProtocol.bucket(appId: app, channel: "production", seed: seed, installationId: inst)
        if b > 0 {
            offer(http, u3, gen: 6, bp: Int64(b))
            XCTAssertEqual(engine().check().status, "no_update", "outside the rollout")
        }

        offer(http, u3, gen: 7)
        _ = engine().check()
        e = engine("2")
        XCTAssertNil(e.launchBundle(), "store upgrade launches embedded")
        XCTAssertEqual(e.status()["installationId"] as? String, inst)
        XCTAssertEqual(e.status()["generation"] as? Int64, 0)
    }

    /// Telemetry (ADR-0017): off unless the build turns it on; lifecycle events are queued and sent after a check.
    func testDeviceInfo() throws {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("pp-device-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: base) }
        let fields: [(String, Any?)] = [
            ("schema", Int64(1)), ("deliveryUrl", "https://updates.test"), ("organizationId", org), ("appId", app), ("platform", "ios"),
            ("runtimeId", runtime), ("fingerprint", "rn1-" + String(repeating: "0", count: 64)), ("channel", "production"), ("telemetry", true),
        ]
        let http = FakeHTTP()
        let now = try Codec.time("2026-12-25T00:00:00Z")
        let on = try Embedded.parse(JSONWriter.write(fields + [("root", rootDoc())]))
        let e = Engine(base: base, embedded: on, binaryVersion: "1", http: http, now: { now }, device: DeviceInfo(osVersion: "18.2.1", sdkVersion: sdkVersion))
        _ = e.launchBundle()
        _ = e.check()
        let body = try XCTUnwrap(http.eventBodies.last)
        XCTAssertTrue(body.contains(#""osVersion":"18.2""#), body)
        XCTAssertTrue(body.contains(#""sdkVersion":"\#(sdkVersion)""#), body)
        XCTAssertEqual(DeviceInfo.majorMinor("17"), "17")
        XCTAssertNil(DeviceInfo.majorMinor("beta"))
        let pkg = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../package.json"), encoding: .utf8)
        XCTAssertTrue(pkg.contains(#""version": "\#(sdkVersion)""#), "sdkVersion must match package.json")
    }

    func testTelemetry() throws {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("pp-telemetry-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: base) }
        let fields: [(String, Any?)] = [
            ("schema", Int64(1)), ("deliveryUrl", "https://updates.test"), ("organizationId", org), ("appId", app), ("platform", "ios"),
            ("runtimeId", runtime), ("fingerprint", "rn1-" + String(repeating: "0", count: 64)), ("channel", "production"),
        ]
        let http = FakeHTTP()
        let now = try Codec.time("2026-12-25T00:00:00Z")
        let off = try Embedded.parse(JSONWriter.write(fields + [("root", rootDoc())]))
        _ = Engine(base: base, embedded: off, binaryVersion: "1", http: http, now: { now }).launchBundle()
        _ = Engine(base: base, embedded: off, binaryVersion: "1", http: http, now: { now }).check()
        XCTAssertTrue(http.eventBodies.isEmpty, "no events without telemetry in the embedded config")
        XCTAssertThrowsError(try Embedded.parse(JSONWriter.write(fields + [("telemetry", "yes"), ("root", rootDoc())])), "telemetry must be a boolean")

        let on = try Embedded.parse(JSONWriter.write(fields + [("telemetry", true), ("root", rootDoc())]))
        func engine() -> Engine { Engine(base: base, embedded: on, binaryVersion: "1", http: http, now: { now }) }
        func sent() -> [String] {
            http.eventBodies.flatMap { b in
                b.components(separatedBy: "\"type\":\"").dropFirst().map { String($0.prefix { $0 != "\"" }) }
            }
        }
        var e = engine()
        _ = e.launchBundle()
        let u1 = Update(id: "55555555-5555-4555-8555-555555555555", files: ["main.jsbundle": Data("bundle-one".utf8)])
        offer(http, u1, gen: 1)
        _ = e.check()
        XCTAssertEqual(sent(), ["session_start", "update_downloaded"])
        XCTAssertFalse(http.eventBodies.last!.contains("deliveryUrl"))

        e = engine(); _ = e.launchBundle(); e.promote()
        http.check = { (200, #"{"status":"no_update"}"#) }
        http.events = { 503 }
        _ = e.check()
        http.events = { 202 }
        http.eventBodies = []
        _ = e.check()
        XCTAssertEqual(sent(), ["update_started", "session_start", "update_healthy"], "a refused batch is sent again")
        http.eventBodies = []
        _ = e.check()
        XCTAssertTrue(http.eventBodies.isEmpty, "a stored batch is not sent twice")

        let u2 = Update(id: "66666666-6666-4666-8666-666666666666", files: ["main.jsbundle": Data("bundle-two".utf8)])
        offer(http, u2, gen: 2)
        http.blobs["https://cdn.test/\(u2.id)/main.jsbundle"] = Data("bundle-twX".utf8)
        _ = e.check()
        XCTAssertTrue(http.eventBodies.last!.contains(#""type":"update_download_failed""#) && http.eventBodies.last!.contains(#""error":"digest""#))

        http.check = { (200, #"{"status":"no_update"}"#) }
        http.events = { 400 }
        _ = engine().launchBundle()
        _ = e.check()
        http.events = { 202 }
        http.eventBodies = []
        _ = e.check()
        XCTAssertTrue(http.eventBodies.isEmpty, "a malformed batch (400) is dropped")

        _ = e.launchBundle()
        e.setTelemetry(false)
        _ = e.check()
        XCTAssertTrue(http.eventBodies.isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: base.appendingPathComponent("events.json").path), "off deletes queued events")
        XCTAssertEqual(e.status()["telemetry"] as? Bool, false)
        e.setTelemetry(true)
        _ = engine().launchBundle()
        _ = e.check()
        XCTAssertEqual(sent(), ["session_start"], "turning it back on records again")

        for _ in 0..<250 { _ = engine().launchBundle() }
        let queued = try JSONReader.parse(Data(contentsOf: base.appendingPathComponent("events.json"))).list().count
        XCTAssertEqual(queued, Events.maxQueued)
    }
}
