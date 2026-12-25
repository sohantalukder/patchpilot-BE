import Foundation

/// An app version in the subset flag conditions compare: MAJOR[.MINOR[.PATCH]], each 0 to 999,999,999 without
/// leading zeros, missing parts 0 (so "1.2" equals "1.2.0").
struct AppVersion: Comparable {
    let parts: [Int]

    init?(_ s: String) {
        let segs = s.split(separator: ".", omittingEmptySubsequences: false)
        guard (1...3).contains(segs.count) else { return nil }
        var parts: [Int] = []
        for seg in segs {
            let b = Array(seg.utf8)
            guard (1...9).contains(b.count), b.allSatisfy({ (0x30...0x39).contains($0) }), b.count == 1 || b[0] != 0x30,
                  let n = Int(seg) else { return nil }
            parts.append(n)
        }
        self.parts = parts + Array(repeating: 0, count: 3 - parts.count)
    }

    static func < (a: AppVersion, b: AppVersion) -> Bool { a.parts.lexicographicallyPrecedes(b.parts) }
}

/// Flag evaluation (data protocol v1, "Flag evaluation"): the first rule whose conditions all match decides, a split
/// picks by the installation's bucket, and no match serves the default. It never fails.
enum FlagEvaluator {
    struct Context {
        var appId: String, platform: String, channel: String, appVersion: String, installationId: String
        var attributes: [String: String]
    }

    static func evaluate(_ f: DataSpec.Flag, _ ctx: Context) -> String {
        for r in f.rules where r.conditions.allSatisfy({ matches($0, ctx) }) {
            if let v = r.variant { return v }
            let b = bucket(appId: ctx.appId, key: f.key, seed: f.seed, installationId: ctx.installationId)
            var acc: Int64 = 0
            for s in r.split ?? [] {
                acc += s.basisPoints
                if b < acc { return s.variant }
            }
        }
        return f.defaultVariant
    }

    /// The rollout bucket with "flag:" + key in the channel's place.
    static func bucket(appId: String, key: String, seed: String, installationId: String) -> Int64 {
        Int64(UpdateProtocol.bucket(appId: appId, channel: "flag:" + key, seed: seed, installationId: installationId))
    }

    /// Byte-for-byte comparison: Swift's String equality would treat canonically equivalent strings as equal.
    private static func same(_ a: String, _ b: String) -> Bool { a.utf8.elementsEqual(b.utf8) }

    private static func matches(_ c: DataSpec.Condition, _ ctx: Context) -> Bool {
        let got: String
        switch c.field {
        case "platform": got = ctx.platform
        case "channel": got = ctx.channel
        case "attribute":
            guard let name = c.name, let v = ctx.attributes.first(where: { same($0.key, name) })?.value else { return false }
            got = v
        case "appVersion":
            guard let have = AppVersion(ctx.appVersion), let want = c.value.flatMap(AppVersion.init) else { return false }
            return c.op == "gte" ? have >= want : have < want
        default:
            return false
        }
        if c.op == "in" { return (c.values ?? []).contains { same($0, got) } }
        return c.value.map { same($0, got) } ?? false
    }
}
