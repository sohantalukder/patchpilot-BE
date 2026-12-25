import Foundation

/// Data protocol v1 (docs/spec/data-protocol-v1.md): data manifests, data deployment steps and their checks, in the
/// order and with the failure classes of the Go verifier (internal/signing data*.go).
enum DataSpec {
    static let dataType = "application/vnd.patchpilot.data.v1+json"
    static let dataDeployType = "application/vnd.patchpilot.datadeploy.v1+json"
    static let dataEnvelopeLimit = 1 << 20
    static let dataDeployEnvelopeLimit = 16 << 10
    static let maxResourceBytes: Int64 = 10 << 20
    static let maxResourcesTotal: Int64 = 50 << 20
    private static let clockSkew: Int64 = 300
    private static let maxWindow: Int64 = 366 * 86400
    /// Deep enough for a json value nested 32 deep inside a flag variant; the typed value check enforces 32.
    private static let documentDepth = 64

    static let contentTypes: Set<String> = ["application/json", "text/plain", "image/png", "image/jpeg", "image/webp", "image/svg+xml"]
    private static let executableExts: Set<String> = [".js", ".mjs", ".so", ".dex", ".dylib", ".wasm", ".jar", ".apk", ".ipa", ".class", ".bin", ".exe", ".sh"]

    // MARK: types

    struct SchemaRef: Equatable { let name: String; let major: Int64 }

    /// A config value or a flag variant: a type and the exact bytes of its value in the payload.
    struct TypedValue: Equatable {
        let type: String
        let raw: Data
        let value: JSON
    }

    struct Condition { let field: String, name: String?, op: String, value: String?, values: [String]? }
    struct Split { let variant: String; let basisPoints: Int64 }
    struct Rule { let conditions: [Condition]; let variant: String?; let split: [Split]? }

    struct Flag {
        let key: String
        let variants: [String: TypedValue]
        let defaultVariant: String
        let seed: String
        let rules: [Rule]
    }

    struct Resource: Equatable { let path: String, sha256: String, sizeBytes: Int64, contentType: String }

    struct Manifest {
        let appId: String, platform: String, revisionId: String
        let schema: SchemaRef
        let config: [String: TypedValue]
        let flags: [Flag]
        let resources: [Resource]
    }

    struct Deployment {
        let appId: String, platform: String, channel: String
        let schema: SchemaRef
        let generation: Int64
        let withdraw: Bool
        let revisionId: String, contentDigest: String
        let rolloutBasisPoints: Int
        let rolloutSeed: String
        let notBefore: Int64, expires: Int64
    }

    // MARK: patterns

    private static func ascii(_ s: String, first: (UInt8) -> Bool, rest: (UInt8) -> Bool, max: Int) -> Bool {
        let b = Array(s.utf8)
        return (1...max).contains(b.count) && first(b[0]) && b.dropFirst().allSatisfy(rest)
    }
    private static func lower(_ c: UInt8) -> Bool { (0x61...0x7A).contains(c) }
    private static func alnum(_ c: UInt8) -> Bool { lower(c) || (0x41...0x5A).contains(c) || (0x30...0x39).contains(c) }

    /// Config keys and flag keys: `^[a-z][a-zA-Z0-9_.]{0,63}$`.
    static func isKey(_ s: String) -> Bool { ascii(s, first: lower, rest: { alnum($0) || $0 == 0x5F || $0 == 0x2E }, max: 64) }
    static func isVariant(_ s: String) -> Bool { ascii(s, first: lower, rest: { alnum($0) || $0 == 0x5F || $0 == 0x2D }, max: 32) }
    static func isAttribute(_ s: String) -> Bool { ascii(s, first: lower, rest: { alnum($0) || $0 == 0x5F }, max: 32) }
    static func isSeed(_ s: String) -> Bool { (16...128).contains(s.utf8.count) && s.utf8.allSatisfy { alnum($0) || $0 == 0x5F || $0 == 0x2D } }
    static func isSchema(_ s: SchemaRef) -> Bool { UpdateProtocol.isChannel(s.name) && (1...1_000_000).contains(s.major) }

    // MARK: typed values

    static func typedValue(_ v: JSON, raws: [String: Data], at path: [String]) throws -> TypedValue {
        let o = try v.fields(["type", "value"])
        let t = TypedValue(type: try o["type"].need().str(), raw: raws[JSONReader.path(path + ["value"])] ?? Data(), value: try o["value"].need())
        try checkValue(t)
        return t
    }

    /// The typed value rules: int64 literals, finite doubles, strings of 4 KiB, json of 64 KiB and depth 32.
    static func checkValue(_ t: TypedValue) throws {
        let ok: Bool
        switch t.type {
        case "bool":
            if case .bool = t.value { ok = true } else { ok = false }
        case "int":
            if case .int = t.value { ok = true } else { ok = false }
        case "double":
            switch t.value {
            case .int, .number: ok = Double(String(decoding: t.raw, as: UTF8.self))?.isFinite ?? false
            default: ok = false
            }
        case "string":
            if case .string(let s) = t.value { ok = s.utf8.count <= 4096 } else { ok = false }
        case "json":
            ok = t.raw.count <= 65536 && t.value.depth <= 32
        default:
            ok = false
        }
        guard ok else { throw Fail("parse") }
    }

    // MARK: manifest

    static func parseManifest(_ payload: Data) throws -> Manifest {
        let (tree, raws) = try JSONReader.parseKeepingValues(payload, maxDepth: documentDepth)
        let m = try tree.fields(["dataVersion", "appId", "platform", "revisionId", "schema", "config", "flags", "resources", "createdAt"])
        let dataVersion = try m["dataVersion"].need().int()
        let appId = try m["appId"].need().str(), revisionId = try m["revisionId"].need().str(), platform = try m["platform"].need().str()
        let schema = try schemaRef(m["schema"].need())
        guard case .object(let rawConfig) = try m["config"].need() else { throw Fail("parse") }
        let rawFlags = try m["flags"].need().list(), rawResources = try m["resources"].need().list()
        let createdAt = try m["createdAt"].need().str()

        guard dataVersion == 1, Codec.isUUID(appId), Codec.isUUID(revisionId), platform == "android" || platform == "ios",
              isSchema(schema), rawConfig.count <= 500, rawFlags.count <= 200, rawResources.count <= 200 else { throw Fail("parse") }
        _ = try Codec.time(createdAt)

        var config: [String: TypedValue] = [:]
        for k in rawConfig.keys.sorted(by: { Array($0.utf8).lexicographicallyPrecedes(Array($1.utf8)) }) {
            guard isKey(k) else { throw Fail("parse") }
            config[k] = try typedValue(rawConfig[k]!, raws: raws, at: ["config", k])
        }
        var flags: [Flag] = []
        for (n, raw) in rawFlags.enumerated() {
            let f = try parseFlag(raw, raws: raws, at: ["flags", String(n)])
            if let prev = flags.last, !Array(prev.key.utf8).lexicographicallyPrecedes(Array(f.key.utf8)) { throw Fail("parse") }
            flags.append(f)
        }
        return Manifest(appId: appId, platform: platform, revisionId: revisionId, schema: schema, config: config, flags: flags,
                        resources: try parseResources(rawResources))
    }

    private static func schemaRef(_ v: JSON) throws -> SchemaRef {
        let s = try v.fields(["name", "major"])
        return SchemaRef(name: try s["name"].need().str(), major: try s["major"].need().int())
    }

    private static func parseFlag(_ v: JSON, raws: [String: Data], at path: [String]) throws -> Flag {
        let o = try v.fields(["key", "variants", "default", "seed", "rules"])
        let key = try o["key"].need().str(), def = try o["default"].need().str(), seed = try o["seed"].need().str()
        guard case .object(let rawVariants) = try o["variants"].need() else { throw Fail("parse") }
        let rules = try o["rules"].need().list().map(parseRule)
        guard isKey(key), (1...20).contains(rawVariants.count), let defRaw = rawVariants[def], isSeed(seed), rules.count <= 20 else { throw Fail("parse") }
        let defType = try defRaw.fields(["type", "value"])["type"].need().str()
        var variants: [String: TypedValue] = [:]
        for (name, raw) in rawVariants {
            guard isVariant(name) else { throw Fail("parse") }
            let t = try typedValue(raw, raws: raws, at: path + ["variants", name])
            guard t.type == defType else { throw Fail("parse") }
            variants[name] = t
        }
        for r in rules {
            guard r.conditions.count <= 10 else { throw Fail("parse") }
            try r.conditions.forEach(checkCondition)
            guard (r.split == nil) != (r.variant == nil) else { throw Fail("parse") }
            if let name = r.variant {
                guard variants[name] != nil else { throw Fail("parse") }
                continue
            }
            let split = r.split!
            guard (1...20).contains(split.count), Set(split.map(\.variant)).count == split.count,
                  split.allSatisfy({ variants[$0.variant] != nil && (1...10000).contains($0.basisPoints) }),
                  split.reduce(0, { $0 + $1.basisPoints }) == 10000 else { throw Fail("parse") }
        }
        return Flag(key: key, variants: variants, defaultVariant: def, seed: seed, rules: rules)
    }

    private static func parseRule(_ v: JSON) throws -> Rule {
        let o = try v.fields(["conditions", "variant", "split"], required: ["conditions"])
        let conditions = try o["conditions"].need().list().map { c -> Condition in
            let f = try c.fields(["field", "name", "op", "value", "values"], required: ["field", "op"])
            return Condition(field: try f["field"].need().str(), name: try JSON.optional(f["name"])?.str(), op: try f["op"].need().str(),
                             value: try JSON.optional(f["value"])?.str(), values: try JSON.optional(f["values"])?.list().map { try $0.str() })
        }
        let split = try JSON.optional(o["split"])?.list().map { s -> Split in
            let f = try s.fields(["variant", "basisPoints"])
            return Split(variant: try f["variant"].need().str(), basisPoints: try f["basisPoints"].need().int())
        }
        return Rule(conditions: conditions, variant: try JSON.optional(o["variant"])?.str(), split: split)
    }

    private static func checkCondition(_ c: Condition) throws {
        let valid: (String) -> Bool
        var ops = ["eq", "in"]
        switch c.field {
        case "platform": valid = { $0 == "android" || $0 == "ios" }
        case "channel": valid = UpdateProtocol.isChannel
        case "appVersion": valid = { AppVersion($0) != nil }; ops = ["gte", "lt"]
        case "attribute": valid = { $0.utf8.count <= 256 }
        default: throw Fail("parse")
        }
        guard (c.field == "attribute") == (c.name != nil), c.name.map(isAttribute) ?? true, ops.contains(c.op) else { throw Fail("parse") }
        if c.op == "in" {
            guard c.value == nil, let vs = c.values, (1...50).contains(vs.count), Set(vs.map { Array($0.utf8) }).count == vs.count,
                  vs.allSatisfy(valid) else { throw Fail("parse") }
        } else {
            guard let v = c.value, c.values == nil, valid(v) else { throw Fail("parse") }
        }
    }

    private static func parseResources(_ raw: [JSON]) throws -> [Resource] {
        let rs = try raw.map { item -> Resource in
            let o = try item.fields(["path", "sha256", "sizeBytes", "contentType"])
            return Resource(path: try o["path"].need().str(), sha256: try o["sha256"].need().str(), sizeBytes: try o["sizeBytes"].need().int(),
                            contentType: try o["contentType"].need().str())
        }
        var folded = Set<[UInt8]>()
        var total: Int64 = 0
        for (n, r) in rs.enumerated() {
            try UpdateProtocol.checkPath(r.path)
            if n > 0, !Array(rs[n - 1].path.utf8).lexicographicallyPrecedes(Array(r.path.utf8)) { throw Fail("parse") }
            guard folded.insert(Array(r.path.lowercased().utf8)).inserted else { throw Fail("path") }
            let last = r.path.split(separator: "/").last.map(String.init) ?? r.path
            if let dot = last.lastIndex(of: "."), executableExts.contains(last[dot...].lowercased()) { throw Fail("path") }
            guard contentTypes.contains(r.contentType), Codec.isHex64(r.sha256), (1...maxResourceBytes).contains(r.sizeBytes) else { throw Fail("parse") }
            total += r.sizeBytes
            guard total <= maxResourcesTotal else { throw Fail("parse") }
        }
        return rs
    }

    /// Against the current root: payload type, root not expired, content key threshold, parse, app.
    static func verifyData(_ root: UpdateProtocol.Root, _ env: UpdateProtocol.Envelope, now: Int64) throws -> Manifest {
        guard env.payloadType == dataType else { throw Fail("payload_type") }
        guard now < root.expires else { throw Fail("expired") }
        try UpdateProtocol.threshold(env, root, root.content)
        let m = try parseManifest(env.payload)
        guard m.appId == root.appId else { throw Fail("app") }
        return m
    }

    static func checkTarget(_ m: Manifest, appId: String, platform: String, schema: SchemaRef) throws {
        guard m.appId == appId, m.platform == platform, m.schema == schema else { throw Fail("target") }
    }

    /// A downloaded resource has exactly the signed length and SHA-256.
    static func checkBytes(_ r: Resource, _ data: Data) throws {
        guard Int64(data.count) == r.sizeBytes, Codec.hex(Codec.sha256(data)) == r.sha256 else { throw Fail("digest") }
    }

    // MARK: data deployment

    static func parseDeployment(_ payload: Data) throws -> Deployment {
        let d = try JSONReader.parse(payload).fields([
            "deploymentVersion", "deploymentId", "appId", "platform", "schema", "channel", "generation", "action", "revisionId",
            "contentDigest", "rolloutBasisPoints", "rolloutSeed", "notBefore", "expiresAt", "policyVersion", "approvalDigest",
        ])
        let version = try d["deploymentVersion"].need().int()
        let ids = try ["deploymentId", "appId", "revisionId"].map { try d[$0].need().str() }
        let platform = try d["platform"].need().str(), channel = try d["channel"].need().str(), action = try d["action"].need().str()
        let schema = try schemaRef(d["schema"].need())
        let generation = try d["generation"].need().int(), bp = try d["rolloutBasisPoints"].need().int()
        let contentDigest = try d["contentDigest"].need().str(), approval = try d["approvalDigest"].need().str()
        let seed = try d["rolloutSeed"].need().str(), policy = try d["policyVersion"].need().int()
        let nbText = try d["notBefore"].need().str(), expText = try d["expiresAt"].need().str()

        guard version == 1, ids.allSatisfy(Codec.isUUID), platform == "android" || platform == "ios", isSchema(schema),
              UpdateProtocol.isChannel(channel), generation >= 1, generation < Int64.max,
              action == "activate" || action == "withdraw",
              action == "withdraw" ? bp == 10000 : (1...10000).contains(bp),
              Codec.isHex64(contentDigest), Codec.isHex64(approval), isSeed(seed), policy >= 1 else { throw Fail("parse") }
        let nb = try Codec.time(nbText), exp = try Codec.time(expText)
        guard nb < exp, exp - nb <= maxWindow else { throw Fail("parse") }
        return Deployment(appId: ids[1], platform: platform, channel: channel, schema: schema, generation: generation,
                          withdraw: action == "withdraw", revisionId: ids[2], contentDigest: contentDigest,
                          rolloutBasisPoints: Int(bp), rolloutSeed: seed, notBefore: nb, expires: exp)
    }

    /// Against the current root: payload type, root not expired, deployment key threshold, parse, app, channel scope, window.
    static func verifyDeployment(_ root: UpdateProtocol.Root, _ env: UpdateProtocol.Envelope, now: Int64) throws -> Deployment {
        guard env.payloadType == dataDeployType else { throw Fail("payload_type") }
        guard now < root.expires else { throw Fail("expired") }
        try UpdateProtocol.threshold(env, root, root.deployment)
        let d = try parseDeployment(env.payload)
        guard d.appId == root.appId else { throw Fail("app") }
        guard root.channels.contains(d.channel) else { throw Fail("scope") }
        guard now + clockSkew >= d.notBefore, now < d.expires else { throw Fail("expired") }
        return d
    }

    /// What the device checks next: its own target, a generation above its stored one, and the named data payload.
    static func checkDevice(_ d: Deployment, appId: String, platform: String, schema: SchemaRef, channel: String,
                            stored: Int64, dataPayload: Data?) throws {
        guard d.appId == appId, d.platform == platform, d.schema == schema, d.channel == channel else { throw Fail("target") }
        guard d.generation > stored else { throw Fail("generation") }
        if let p = dataPayload, Codec.hex(Codec.sha256(p)) != d.contentDigest { throw Fail("digest") }
    }
}
