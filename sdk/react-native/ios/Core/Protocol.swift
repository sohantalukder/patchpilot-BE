import CryptoKit
import Foundation

/// Update protocol v1 (docs/spec/update-protocol-v1.md) on CryptoKit. Checks run in the spec's order with the
/// spec's failure classes, so the shared vectors compare this implementation with the Go and Kotlin ones.
public enum UpdateProtocol {
    public static let rootType = "application/vnd.patchpilot.root.v1+json"
    public static let contentType = "application/vnd.patchpilot.content.v1+json"
    public static let deploymentType = "application/vnd.patchpilot.deployment.v1+json"
    static let format = "rn-hermes-bundle-v1"
    static let maxArtifactBytes: Int64 = 64 * 1024 * 1024
    private static let clockSkew: Int64 = 300
    private static let maxWindow: Int64 = 366 * 86400

    // MARK: envelopes

    public struct Envelope {
        public let payloadType: String
        public let payload: Data
        public let signatures: [(keyid: String, sig: String)]

        /// The envelope as sent, for persisting trusted roots exactly.
        var json: [(String, Any?)] {
            [("payloadType", payloadType), ("payload", Codec.base64Encode(payload)),
             ("signatures", signatures.map { [("keyid", $0.keyid), ("sig", $0.sig)] as [(String, Any?)] } as [Any?])]
        }
    }

    public static func envelope(_ v: JSON) throws -> Envelope {
        let o = try v.fields(["payloadType", "payload", "signatures"])
        let sigs = try o["signatures"].need().list()
        guard (1...4).contains(sigs.count) else { throw Fail("parse") }
        let pairs = try sigs.map { s -> (keyid: String, sig: String) in
            let f = try s.fields(["keyid", "sig"])
            let id = try f["keyid"].need().str(), sig = try f["sig"].need().str()
            guard Codec.isHex64(id), !sig.isEmpty, sig.utf8.count <= 128 else { throw Fail("parse") }
            return (id, sig)
        }
        let type = try o["payloadType"].need().str()
        guard type.utf8.count <= 100 else { throw Fail("parse") }
        return Envelope(payloadType: type, payload: try Codec.base64(try o["payload"].need().str()), signatures: pairs)
    }

    public static func pae(_ type: String, _ body: Data) -> Data {
        Data("DSSEv1 \(type.utf8.count) \(type) \(body.count) ".utf8) + body
    }

    private static func threshold(_ env: Envelope, _ root: Root, _ role: Role) throws {
        let msg = pae(env.payloadType, env.payload)
        var ok = Set<String>()
        for (id, sig) in env.signatures where role.keyIds.contains(id) {
            let good: Bool
            if let der = try? Codec.base64(sig), let s = try? P256.Signing.ECDSASignature(derRepresentation: der), let key = root.keys[id] {
                good = key.isValidSignature(s, for: msg)
            } else {
                good = false
            }
            guard good else { throw Fail("signature") }
            ok.insert(id)
        }
        guard ok.count >= role.threshold else { throw Fail("threshold") }
    }

    // MARK: roots

    public struct Role { let keyIds: [String]; let threshold: Int }

    public struct Root {
        public let version: Int64
        public let appId: String
        public let expires: Int64
        let keys: [String: P256.Signing.PublicKey]
        let root: Role, content: Role, deployment: Role
        let channels: [String]
    }

    public static func parseRoot(_ payload: Data) throws -> Root {
        let r = try JSONReader.parse(payload).fields(["schema", "version", "appId", "expiresAt", "keys", "roles"])
        guard try r["schema"].need().int() == 1 else { throw Fail("parse") }
        let version = try r["version"].need().int()
        guard version >= 1 else { throw Fail("parse") }
        let appId = try r["appId"].need().str()
        guard Codec.isUUID(appId) else { throw Fail("parse") }
        let expires = try Codec.time(try r["expiresAt"].need().str())
        guard case .object(let raw) = try r["keys"].need(), (1...32).contains(raw.count) else { throw Fail("parse") }
        var keys: [String: P256.Signing.PublicKey] = [:]
        for (id, k) in raw {
            let o = try k.fields(["alg", "publicKey"])
            guard try o["alg"].need().str() == "ecdsa-p256-sha256" else { throw Fail("parse") }
            let der = try Codec.base64(try o["publicKey"].need().str())
            guard Codec.isHex64(id), Codec.hex(Codec.sha256(der)) == id,
                  let key = try? P256.Signing.PublicKey(derRepresentation: der) else { throw Fail("parse") }
            keys[id] = key
        }
        let roles = try r["roles"].need().fields(["root", "content", "deployment"])
        func role(_ name: String, extra: Set<String> = []) throws -> (Role, [String: JSON]) {
            let o = try roles[name].need().fields(Set(["keyids", "threshold"]).union(extra))
            let ids = try o["keyids"].need().list().map { try $0.str() }
            guard !ids.isEmpty, Set(ids).count == ids.count, ids.allSatisfy({ keys[$0] != nil }) else { throw Fail("parse") }
            let t = try o["threshold"].need().int()
            guard t >= 1, t <= ids.count else { throw Fail("parse") }
            return (Role(keyIds: ids, threshold: Int(t)), o)
        }
        let rootRole = try role("root").0, contentRole = try role("content").0
        let (deploymentRole, d) = try role("deployment", extra: ["channels"])
        guard !rootRole.keyIds.contains(where: { contentRole.keyIds.contains($0) || deploymentRole.keyIds.contains($0) }) else { throw Fail("parse") }
        let channels = try d["channels"].need().list().map { try $0.str() }
        guard (1...32).contains(channels.count), Set(channels).count == channels.count, channels.allSatisfy(isChannel) else { throw Fail("parse") }
        return Root(version: version, appId: appId, expires: expires, keys: keys, root: rootRole, content: contentRole,
                    deployment: deploymentRole, channels: channels)
    }

    static func isChannel(_ s: String) -> Bool {
        let b = Array(s.utf8)
        func ok(_ c: UInt8) -> Bool { (0x61...0x7A).contains(c) || (0x30...0x39).contains(c) }
        return (1...39).contains(b.count) && ok(b[0]) && b.dropFirst().allSatisfy { ok($0) || $0 == UInt8(ascii: "-") }
    }

    public static func verifyRoot(_ trusted: Root?, _ env: Envelope, now: Int64) throws -> Root {
        guard env.payloadType == rootType else { throw Fail("payload_type") }
        if let t = trusted { try threshold(env, t, t.root) }
        let next = try parseRoot(env.payload)
        if trusted == nil, next.version != 1 { throw Fail("version") }
        if let t = trusted, next.appId != t.appId { throw Fail("app") }
        if let t = trusted, next.version != t.version + 1 { throw Fail("version") }
        try threshold(env, next, next.root)
        guard now < next.expires else { throw Fail("expired") }
        return next
    }

    /// The root embedded in the store binary: signed by a threshold of its own root keys and for the embedded app.
    public static func embeddedRoot(_ env: Envelope, appId: String) throws -> Root {
        guard env.payloadType == rootType else { throw Fail("payload_type") }
        let root = try parseRoot(env.payload)
        guard root.appId == appId else { throw Fail("app") }
        try threshold(env, root, root.root)
        return root
    }

    // MARK: content

    public struct Artifact: Equatable { public let path: String; public let sha256: String; public let sizeBytes: Int64 }

    public struct Manifest {
        public let appId: String, platform: String, runtimeId: String, updateId: String, entry: String
        public let artifacts: [Artifact]
    }

    public static func parseManifest(_ payload: Data) throws -> Manifest {
        let m = try JSONReader.parse(payload).fields(
            ["manifestVersion", "appId", "platform", "runtimeId", "updateId", "format", "entry", "dataSchema", "artifacts", "createdAt"])
        guard try m["manifestVersion"].need().int() == 1 else { throw Fail("parse") }
        let appId = try m["appId"].need().str(), runtimeId = try m["runtimeId"].need().str(), updateId = try m["updateId"].need().str()
        guard Codec.isUUID(appId), Codec.isUUID(runtimeId), Codec.isUUID(updateId) else { throw Fail("parse") }
        let platform = try m["platform"].need().str()
        guard platform == "android" || platform == "ios" else { throw Fail("parse") }
        guard try m["format"].need().str() == format else { throw Fail("parse") }
        let ds = try m["dataSchema"].need().fields(["from", "to"])
        let from = try ds["from"].need().int(), to = try ds["to"].need().int()
        guard from >= 0, from <= to, to <= 1_000_000 else { throw Fail("parse") }
        let raw = try m["artifacts"].need().list()
        guard (1...2000).contains(raw.count) else { throw Fail("parse") }
        _ = try Codec.time(try m["createdAt"].need().str())
        let entry = try m["entry"].need().str()
        var folded = Set<[UInt8]>()
        var prev: [UInt8] = []
        var artifacts: [Artifact] = []
        for (n, item) in raw.enumerated() {
            let a = try item.fields(["path", "sha256", "sizeBytes"])
            let path = try a["path"].need().str()
            try checkPath(path)
            let bytes = Array(path.utf8)
            if n > 0, !prev.lexicographicallyPrecedes(bytes) { throw Fail("parse") }
            prev = bytes
            guard folded.insert(Array(path.lowercased().utf8)).inserted else { throw Fail("path") }
            let sha = try a["sha256"].need().str(), size = try a["sizeBytes"].need().int()
            guard Codec.isHex64(sha), size >= 1, size <= maxArtifactBytes else { throw Fail("parse") }
            artifacts.append(Artifact(path: path, sha256: sha, sizeBytes: size))
        }
        guard artifacts.contains(where: { Array($0.path.utf8) == Array(entry.utf8) }) else { throw Fail("parse") }
        return Manifest(appId: appId, platform: platform, runtimeId: runtimeId, updateId: updateId, entry: entry, artifacts: artifacts)
    }

    /// Relative, "/"-separated, NFC (compared as bytes), at most 512 bytes, no empty/./.. segment, backslash or control character.
    public static func checkPath(_ p: String) throws {
        let bytes = Array(p.utf8)
        guard !bytes.isEmpty, bytes.count <= 512, Array(p.precomposedStringWithCanonicalMapping.utf8) == bytes,
              !bytes.contains(UInt8(ascii: "\\")) else { throw Fail("path") }
        guard !p.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7F }) else { throw Fail("path") }
        for seg in p.split(separator: "/", omittingEmptySubsequences: false) where seg.isEmpty || seg == "." || seg == ".." {
            throw Fail("path")
        }
    }

    public static func verifyContent(_ root: Root, _ env: Envelope, now: Int64) throws -> Manifest {
        guard env.payloadType == contentType else { throw Fail("payload_type") }
        guard now < root.expires else { throw Fail("expired") }
        try threshold(env, root, root.content)
        let m = try parseManifest(env.payload)
        guard m.appId == root.appId else { throw Fail("app") }
        return m
    }

    public static func checkTarget(_ m: Manifest, appId: String, platform: String, runtimeId: String) throws {
        guard m.appId == appId, m.platform == platform, m.runtimeId == runtimeId else { throw Fail("target") }
    }

    public static func checkBytes(_ a: Artifact, _ data: Data) throws {
        guard Int64(data.count) == a.sizeBytes, Codec.hex(Codec.sha256(data)) == a.sha256 else { throw Fail("digest") }
    }

    // MARK: deployments

    public struct Deployment {
        public let appId: String, platform: String, runtimeId: String, channel: String
        public let generation: Int64
        public let withdraw: Bool
        public let updateId: String, contentDigest: String
        public let rolloutBasisPoints: Int
        public let rolloutSeed: String
        let notBefore: Int64, expires: Int64
    }

    public static func parseDeployment(_ payload: Data) throws -> Deployment {
        let d = try JSONReader.parse(payload).fields([
            "deploymentVersion", "deploymentId", "appId", "platform", "runtimeId", "channel", "generation", "action", "updateId",
            "contentDigest", "rolloutBasisPoints", "rolloutSeed", "notBefore", "expiresAt", "policyVersion", "approvalDigest",
        ])
        guard try d["deploymentVersion"].need().int() == 1 else { throw Fail("parse") }
        let ids = try ["deploymentId", "appId", "runtimeId", "updateId"].map { try d[$0].need().str() }
        guard ids.allSatisfy(Codec.isUUID) else { throw Fail("parse") }
        let platform = try d["platform"].need().str()
        guard platform == "android" || platform == "ios" else { throw Fail("parse") }
        let channel = try d["channel"].need().str()
        guard isChannel(channel) else { throw Fail("parse") }
        let generation = try d["generation"].need().int()
        guard generation >= 1, generation < Int64.max else { throw Fail("parse") }
        let action = try d["action"].need().str()
        guard action == "activate" || action == "withdraw" else { throw Fail("parse") }
        let bp = try d["rolloutBasisPoints"].need().int()
        if action == "activate", !(1...10000).contains(bp) { throw Fail("parse") }
        if action == "withdraw", bp != 10000 { throw Fail("parse") }
        let contentDigest = try d["contentDigest"].need().str()
        guard Codec.isHex64(contentDigest), Codec.isHex64(try d["approvalDigest"].need().str()) else { throw Fail("parse") }
        let seed = try d["rolloutSeed"].need().str()
        let seedOK = (16...128).contains(seed.utf8.count) && seed.utf8.allSatisfy {
            (0x30...0x39).contains($0) || (0x41...0x5A).contains($0) || (0x61...0x7A).contains($0) || $0 == UInt8(ascii: "_") || $0 == UInt8(ascii: "-")
        }
        guard seedOK, try d["policyVersion"].need().int() >= 1 else { throw Fail("parse") }
        let nb = try Codec.time(try d["notBefore"].need().str()), exp = try Codec.time(try d["expiresAt"].need().str())
        guard nb < exp, exp - nb <= maxWindow else { throw Fail("parse") }
        return Deployment(appId: ids[1], platform: platform, runtimeId: ids[2], channel: channel, generation: generation,
                          withdraw: action == "withdraw", updateId: ids[3], contentDigest: contentDigest,
                          rolloutBasisPoints: Int(bp), rolloutSeed: seed, notBefore: nb, expires: exp)
    }

    public static func verifyDeployment(_ root: Root, _ env: Envelope, now: Int64) throws -> Deployment {
        guard env.payloadType == deploymentType else { throw Fail("payload_type") }
        guard now < root.expires else { throw Fail("expired") }
        try threshold(env, root, root.deployment)
        let d = try parseDeployment(env.payload)
        guard d.appId == root.appId else { throw Fail("app") }
        guard root.channels.contains(d.channel) else { throw Fail("scope") }
        guard now + clockSkew >= d.notBefore, now < d.expires else { throw Fail("expired") }
        return d
    }

    public static func checkDevice(_ d: Deployment, appId: String, platform: String, runtimeId: String, channel: String,
                                   stored: Int64, contentPayload: Data?) throws {
        guard d.appId == appId, d.platform == platform, d.runtimeId == runtimeId, d.channel == channel else { throw Fail("target") }
        guard d.generation > stored else { throw Fail("generation") }
        if let c = contentPayload, Codec.hex(Codec.sha256(c)) != d.contentDigest { throw Fail("digest") }
    }

    /// uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000.
    public static func bucket(appId: String, channel: String, seed: String, installationId: String) -> Int {
        var h = SHA256()
        for p in [appId, channel, seed, installationId] {
            let b = Data(p.utf8)
            var len = UInt32(b.count).bigEndian
            h.update(data: Data(bytes: &len, count: 4))
            h.update(data: b)
        }
        let first = Data(h.finalize()).prefix(8).reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
        return Int(first % 10000)
    }
}
