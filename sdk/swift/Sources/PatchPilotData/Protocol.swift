import CryptoKit
import Foundation

/// The parts of update protocol v1 (docs/spec/update-protocol-v1.md) the data protocol reuses: envelopes, PAE,
/// signature thresholds, roots, artifact paths and the rollout bucket. Checks run in the spec's order with the spec's
/// failure classes, so the shared vectors compare this implementation with the Go and Kotlin ones.
enum UpdateProtocol {
    static let rootType = "application/vnd.patchpilot.root.v1+json"
    static let rootEnvelopeLimit = 64 * 1024

    // MARK: envelopes

    struct Envelope: Equatable {
        let payloadType: String
        let payload: Data
        let signatures: [Signature]

        struct Signature: Equatable { let keyid: String; let sig: String }

        /// The envelope as sent, for persisting trusted roots exactly and for measuring it.
        var json: [(String, Any?)] {
            [("payloadType", payloadType), ("payload", Codec.base64Encode(payload)),
             ("signatures", signatures.map { [("keyid", $0.keyid), ("sig", $0.sig)] as [(String, Any?)] } as [Any?])]
        }
    }

    /// Parses an envelope of at most `limit` bytes (measured as compact JSON).
    static func envelope(_ v: JSON, limit: Int) throws -> Envelope {
        let o = try v.fields(["payloadType", "payload", "signatures"])
        let sigs = try o["signatures"].need().list()
        guard (1...4).contains(sigs.count) else { throw Fail("parse") }
        let pairs = try sigs.map { s -> Envelope.Signature in
            let f = try s.fields(["keyid", "sig"])
            let id = try f["keyid"].need().str(), sig = try f["sig"].need().str()
            guard Codec.isHex64(id), !sig.isEmpty, sig.utf8.count <= 128 else { throw Fail("parse") }
            return Envelope.Signature(keyid: id, sig: sig)
        }
        let type = try o["payloadType"].need().str()
        guard type.utf8.count <= 100 else { throw Fail("parse") }
        let env = Envelope(payloadType: type, payload: try Codec.base64(try o["payload"].need().str()), signatures: pairs)
        guard JSONWriter.write(env.json).count <= limit else { throw Fail("parse") }
        return env
    }

    static func pae(_ type: String, _ body: Data) -> Data {
        Data("DSSEv1 \(type.utf8.count) \(type) \(body.count) ".utf8) + body
    }

    /// Every signature by a key the role lists must verify, and enough distinct listed keys must have signed.
    static func threshold(_ env: Envelope, _ root: Root, _ role: Role) throws {
        let msg = pae(env.payloadType, env.payload)
        var ok = Set<String>()
        for s in env.signatures where role.keyIds.contains(s.keyid) {
            guard let der = try? Codec.base64(s.sig), let sig = try? P256.Signing.ECDSASignature(derRepresentation: der),
                  let key = root.keys[s.keyid], key.isValidSignature(sig, for: msg) else { throw Fail("signature") }
            ok.insert(s.keyid)
        }
        guard ok.count >= role.threshold else { throw Fail("threshold") }
    }

    // MARK: roots

    struct Role { let keyIds: [String]; let threshold: Int }

    struct Root {
        let version: Int64
        let appId: String
        let expires: Int64
        let keys: [String: P256.Signing.PublicKey]
        let root: Role, content: Role, deployment: Role
        let channels: [String]
    }

    static func parseRoot(_ payload: Data) throws -> Root {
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

    /// `^[a-z0-9][a-z0-9-]{0,38}$`, also the rule for schema names.
    static func isChannel(_ s: String) -> Bool {
        let b = Array(s.utf8)
        func ok(_ c: UInt8) -> Bool { (0x61...0x7A).contains(c) || (0x30...0x39).contains(c) }
        return (1...39).contains(b.count) && ok(b[0]) && b.dropFirst().allSatisfy { ok($0) || $0 == UInt8(ascii: "-") }
    }

    static func verifyRoot(_ trusted: Root?, _ env: Envelope, now: Int64) throws -> Root {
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
    static func embeddedRoot(_ env: Envelope, appId: String) throws -> Root {
        guard env.payloadType == rootType else { throw Fail("payload_type") }
        let root = try parseRoot(env.payload)
        guard root.appId == appId else { throw Fail("app") }
        try threshold(env, root, root.root)
        return root
    }

    /// Relative, "/"-separated, NFC (compared as bytes), at most 512 bytes, no empty/./.. segment, backslash or control character.
    static func checkPath(_ p: String) throws {
        let bytes = Array(p.utf8)
        guard !bytes.isEmpty, bytes.count <= 512, Array(p.precomposedStringWithCanonicalMapping.utf8) == bytes,
              !bytes.contains(UInt8(ascii: "\\")) else { throw Fail("path") }
        guard !p.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7F }) else { throw Fail("path") }
        for seg in p.split(separator: "/", omittingEmptySubsequences: false) where seg.isEmpty || seg == "." || seg == ".." {
            throw Fail("path")
        }
    }

    /// uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000.
    static func bucket(appId: String, channel: String, seed: String, installationId: String) -> Int {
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
