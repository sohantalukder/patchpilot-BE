import CryptoKit
import Foundation

/// The network, behind a protocol so the engine runs (and is tested) without URLSession.
protocol DataHTTP: Sendable {
    /// POSTs a JSON body; returns the status and at most maxBytes of the body.
    func post(_ url: URL, body: Data, maxBytes: Int) async throws -> (Int, Data)
    /// Writes the body of url into `file`; throws on any status but 200, and with Fail("digest") past maxBytes.
    func download(_ url: URL, to file: URL, maxBytes: Int64) async throws
}

/// The build-time file (PatchPilotData.embedded.json): where to ask, who is asking, the trusted root and the defaults.
struct Embedded {
    let deliveryUrl: String, organizationId: String, appId: String, platform: String, channel: String
    let schema: DataSpec.SchemaRef
    let defaults: [String: DataSpec.TypedValue]
    let root: UpdateProtocol.Envelope
    /// The app's numeric App Store ID (optional), for PatchPilotStore's store page.
    let appStoreId: String?

    /// The data target this build reads: app, platform, channel, schema name and major.
    var target: String { [appId, platform, channel, schema.name, String(schema.major)].joined(separator: "|") }

    static func parse(_ data: Data) throws -> Embedded {
        let (tree, raws) = try JSONReader.parseKeepingValues(data, maxDepth: 64)
        let required: Set<String> = ["format", "deliveryUrl", "organizationId", "appId", "platform", "channel", "schema", "defaults", "root"]
        let o = try tree.fields(required.union(["appStoreId"]), required: required)
        guard try o["format"].need().int() == 1 else { throw Fail("parse") }
        let org = try o["organizationId"].need().str(), app = try o["appId"].need().str()
        let platform = try o["platform"].need().str(), channel = try o["channel"].need().str()
        let s = try o["schema"].need().fields(["name", "major"])
        let schema = DataSpec.SchemaRef(name: try s["name"].need().str(), major: try s["major"].need().int())
        guard Codec.isUUID(org), Codec.isUUID(app), platform == "android" || platform == "ios", UpdateProtocol.isChannel(channel),
              DataSpec.isSchema(schema), case .object(let rawDefaults) = try o["defaults"].need(), rawDefaults.count <= 500 else { throw Fail("parse") }
        var defaults: [String: DataSpec.TypedValue] = [:]
        for (k, v) in rawDefaults {
            guard DataSpec.isKey(k) else { throw Fail("parse") }
            defaults[k] = try DataSpec.typedValue(v, raws: raws, at: ["defaults", k])
        }
        var url = try o["deliveryUrl"].need().str()
        while url.hasSuffix("/") { url.removeLast() }
        try Engine.checkURL(url)
        let root = try UpdateProtocol.envelope(try o["root"].need(), limit: UpdateProtocol.rootEnvelopeLimit)
        _ = try UpdateProtocol.embeddedRoot(root, appId: app)
        let appStoreId = try o["appStoreId"].map { try $0.str() }
        if let id = appStoreId, id.range(of: "^[1-9][0-9]{0,19}$", options: .regularExpression) == nil { throw Fail("parse") }
        return Embedded(deliveryUrl: url, organizationId: org, appId: app, platform: platform, channel: channel, schema: schema,
                        defaults: defaults, root: root, appStoreId: appStoreId)
    }
}

/// The values the app reads: the active signed revision, or the embedded defaults when there is none.
struct Snapshot {
    var revisionId: String?
    var config: [String: DataSpec.TypedValue] = [:]
    var flags: [String: DataSpec.Flag] = [:]
    var resources: [String: DataSpec.Resource] = [:]
    var files: URL?
}

/// What a refresh did.
public struct RefreshResult: Equatable, Sendable {
    /// data_available, withdrawn, no_update, temporarily_unavailable or error.
    public let status: String
    /// The active revision after the refresh; nil means the embedded defaults.
    public var revisionId: String? = nil
    /// The failure class when status is error (for example signature, generation, digest, network).
    public var error: String? = nil
}

/// Everything the SDK remembers for one installation. Generations are kept per data target and survive a new embedded
/// file, because data targets aren't tied to the binary: resetting them would let older unexpired steps replay.
struct State {
    struct Active: Equatable { let revisionId: String, contentDigest: String, target: String }

    let installationId: String
    /// The embedded file's data target; not stored, set on load.
    var target: String
    var generations: [String: Int64] = [:]
    /// Roots newer than the embedded one, oldest first; re-verified from the embedded root on every load and check.
    var roots: [UpdateProtocol.Envelope] = []
    var active: Active?

    /// The highest accepted generation for the current target.
    var generation: Int64 {
        get { generations[target] ?? 0 }
        set { generations[target] = newValue }
    }

    var data: Data {
        JSONWriter.write([
            ("format", Int64(1)), ("installationId", installationId),
            ("generations", generations.keys.sorted().map { [("target", $0), ("generation", generations[$0]!)] as [(String, Any?)] } as [Any?]),
            ("roots", roots.map { $0.json } as [Any?]),
            ("active", active.map { [("revisionId", $0.revisionId), ("contentDigest", $0.contentDigest), ("target", $0.target)] as [(String, Any?)] }),
        ] as [(String, Any?)])
    }

    static func parse(_ data: Data, target: String) throws -> State {
        let o = try JSONReader.parse(data).fields(["format", "installationId", "generations", "roots", "active"],
                                                  required: ["format", "installationId", "generations", "roots"])
        guard try o["format"].need().int() == 1 else { throw Fail("parse") }
        let active = try JSON.optional(o["active"]).map { a -> Active in
            let f = try a.fields(["revisionId", "contentDigest", "target"])
            let id = try f["revisionId"].need().str(), digest = try f["contentDigest"].need().str()
            // The revision ID names a directory, so a tampered state file must not point anywhere else.
            guard Codec.isUUID(id), Codec.isHex64(digest) else { throw Fail("parse") }
            return Active(revisionId: id, contentDigest: digest, target: try f["target"].need().str())
        }
        var generations: [String: Int64] = [:]
        for g in try o["generations"].need().list() {
            let f = try g.fields(["target", "generation"])
            generations[try f["target"].need().str()] = try f["generation"].need().int()
        }
        return State(installationId: try o["installationId"].need().str(), target: target, generations: generations,
                     roots: try o["roots"].need().list().map { try UpdateProtocol.envelope($0, limit: UpdateProtocol.rootEnvelopeLimit) },
                     active: active)
    }
}

/// The data engine: check, verify, download, switch. Any failure keeps the values the app has.
///
/// Layout under `base`: state.json, revisions/<revisionId>/{data.json, files/<resource paths>}, tmp/. The active
/// revision and its generation change in one atomic write of state.json.
actor Engine {
    private static let loopback: Set<String> = ["127.0.0.1", "localhost", "::1"]

    /// https, or plain http only to this device's loopback (local testing on a simulator).
    static func checkURL(_ url: String) throws {
        guard let u = URLComponents(string: url), let host = u.host, !host.isEmpty, u.user == nil, u.password == nil,
              u.scheme == "https" || (u.scheme == "http" && loopback.contains(host)) else { throw Fail("url") }
    }

    private let base: URL
    private let embedded: Embedded
    private let http: DataHTTP
    private let now: @Sendable () -> Int64
    private var state: State
    private var running: Task<(RefreshResult, Snapshot?), Never>?
    /// What the engine found on disk when it started.
    nonisolated let initial: Snapshot

    private var revisions: URL { base.appendingPathComponent("revisions", isDirectory: true) }
    private var tmp: URL { base.appendingPathComponent("tmp", isDirectory: true) }
    private var stateURL: URL { base.appendingPathComponent("state.json") }

    init(base: URL, embedded: Embedded, http: DataHTTP, now: @escaping @Sendable () -> Int64 = { Int64(Date().timeIntervalSince1970) }) {
        self.base = base
        self.embedded = embedded
        self.http = http
        self.now = now
        (state, initial) = Engine.load(base: base, embedded: embedded, now: now())
        installationId = state.installationId
    }

    /// Random, app-scoped and stable for the installation; fixed for the engine's life.
    nonisolated let installationId: String
    var generation: Int64 { state.generation }

    // MARK: startup

    /// Reads the state and the active revision. A missing or unreadable state starts fresh. A new embedded file keeps
    /// the installation ID and every target's generation, keeps the active revision only if it is for the new target,
    /// and keeps only the stored roots that still verify from the new embedded root.
    private static func load(base: URL, embedded: Embedded, now: Int64) -> (State, Snapshot) {
        let fm = FileManager.default
        let revisions = base.appendingPathComponent("revisions", isDirectory: true)
        try? fm.removeItem(at: base.appendingPathComponent("tmp"))
        let raw = try? Data(contentsOf: base.appendingPathComponent("state.json"))
        var st = raw.flatMap { try? State.parse($0, target: embedded.target) }
            ?? State(installationId: newInstallationId(), target: embedded.target)
        st.roots = verifiedRoots(embedded, st.roots, now: now).1
        if st.active?.target != embedded.target { st.active = nil }
        var snap = Snapshot(config: embedded.defaults)
        if let a = st.active {
            if let s = try? activeSnapshot(revisions.appendingPathComponent(a.revisionId, isDirectory: true), a, embedded) {
                snap = s
            } else {
                // shortcut: a damaged revision falls back to defaults and keeps its generation, so the same step is not
                // taken again; the next deployment step brings data back.
                st.active = nil
            }
        }
        for d in (try? fm.contentsOfDirectory(atPath: revisions.path)) ?? [] where d != st.active?.revisionId {
            try? fm.removeItem(at: revisions.appendingPathComponent(d))
        }
        if raw != st.data { try? save(st, base: base) }
        return (st, snap)
    }

    /// The embedded root, then the longest prefix of `roots` that still verifies from it.
    private static func verifiedRoots(_ e: Embedded, _ roots: [UpdateProtocol.Envelope], now: Int64) -> (UpdateProtocol.Root?, [UpdateProtocol.Envelope]) {
        guard var root = try? UpdateProtocol.embeddedRoot(e.root, appId: e.appId) else { return (nil, []) }
        var kept: [UpdateProtocol.Envelope] = []
        for env in roots {
            guard let next = try? UpdateProtocol.verifyRoot(root, env, now: now) else { break }
            root = next
            kept.append(env)
        }
        return (root, kept)
    }

    /// The stored payload must still be the one the step named, for this target, and every file the signed size.
    /// Files were hashed when they were downloaded.
    private static func activeSnapshot(_ dir: URL, _ a: State.Active, _ e: Embedded) throws -> Snapshot {
        let payload = try Data(contentsOf: dir.appendingPathComponent("data.json"))
        guard Codec.hex(Codec.sha256(payload)) == a.contentDigest else { throw Fail("digest") }
        let m = try DataSpec.parseManifest(payload)
        try DataSpec.checkTarget(m, appId: e.appId, platform: e.platform, schema: e.schema)
        guard m.revisionId == a.revisionId else { throw Fail("digest") }
        let files = dir.appendingPathComponent("files", isDirectory: true)
        for r in m.resources {
            let size = try FileManager.default.attributesOfItem(atPath: files.appendingPathComponent(r.path).path)[.size] as? Int64
            guard size == r.sizeBytes else { throw Fail("digest") }
        }
        return snapshot(m, files)
    }

    private static func snapshot(_ m: DataSpec.Manifest, _ files: URL) -> Snapshot {
        Snapshot(revisionId: m.revisionId, config: m.config, flags: Dictionary(uniqueKeysWithValues: m.flags.map { ($0.key, $0) }),
                 resources: Dictionary(uniqueKeysWithValues: m.resources.map { ($0.path, $0) }), files: files)
    }

    // MARK: check

    /// Asks the delivery API for data and switches to it when everything verifies. Concurrent calls share one check.
    /// Returns the new snapshot when the active values changed.
    func refresh() async -> (RefreshResult, Snapshot?) {
        if let r = running { return await r.value }
        let task = Task { await self.check() }
        running = task
        let out = await task.value
        running = nil
        return out
    }

    private func check() async -> (RefreshResult, Snapshot?) {
        do {
            return try await doCheck()
        } catch let f as Fail {
            return (RefreshResult(status: "error", revisionId: state.active?.revisionId, error: f.code), nil)
        } catch {
            return (RefreshResult(status: "error", revisionId: state.active?.revisionId, error: "network"), nil)
        }
    }

    /// The embedded root and the stored newer ones that still verify.
    private func trustedRoot() throws -> UpdateProtocol.Root {
        let (root, kept) = Engine.verifiedRoots(embedded, state.roots, now: now())
        guard let root else { throw Fail("root") }
        state.roots = kept
        return root
    }

    private func doCheck() async throws -> (RefreshResult, Snapshot?) {
        let trusted = try trustedRoot()
        let body = JSONWriter.write([
            ("protocol", Int64(1)), ("organizationId", embedded.organizationId), ("appId", embedded.appId), ("platform", embedded.platform),
            ("channel", embedded.channel), ("schema", [("name", embedded.schema.name), ("major", embedded.schema.major)] as [(String, Any?)]),
            ("installationId", state.installationId), ("generation", state.generation), ("rootVersion", trusted.version),
        ] as [(String, Any?)])
        guard let url = URL(string: "\(embedded.deliveryUrl)/v1/data/check") else { throw Fail("url") }
        let (status, data) = try await http.post(url, body: body, maxBytes: 4 << 20)
        let current = state.active?.revisionId
        if status == 503 || status == 429 { return (RefreshResult(status: "temporarily_unavailable", revisionId: current), nil) }
        guard status == 200 else { throw Fail("http_\(status)") }
        let r = try JSONReader.parse(data).fields(["status", "deployment", "data", "roots", "resources"], required: ["status"])
        let kind = try r["status"].need().str()
        guard kind == "data_available" || kind == "withdrawn" else { return (RefreshResult(status: kind, revisionId: current), nil) }

        var root = trusted
        let newRoots = try (JSON.optional(r["roots"])?.list() ?? []).map { try UpdateProtocol.envelope($0, limit: UpdateProtocol.rootEnvelopeLimit) }
        for env in newRoots { root = try UpdateProtocol.verifyRoot(root, env, now: now()) }
        let d = try DataSpec.verifyDeployment(root, try UpdateProtocol.envelope(try r["deployment"].need(), limit: DataSpec.dataDeployEnvelopeLimit), now: now())
        return kind == "withdrawn" ? try withdraw(d, newRoots) : try await activate(d, r, root, newRoots)
    }

    private func withdraw(_ d: DataSpec.Deployment, _ newRoots: [UpdateProtocol.Envelope]) throws -> (RefreshResult, Snapshot?) {
        guard d.withdraw else { throw Fail("parse") }
        try DataSpec.checkDevice(d, appId: embedded.appId, platform: embedded.platform, schema: embedded.schema, channel: embedded.channel,
                                 stored: state.generation, dataPayload: nil)
        var st = state
        let hit = st.active.map { $0.revisionId == d.revisionId || $0.contentDigest == d.contentDigest } ?? false
        if hit { st.active = nil }
        st.generation = d.generation
        st.roots += newRoots
        try commit(st)
        if hit { try? FileManager.default.removeItem(at: revisions.appendingPathComponent(d.revisionId)) }
        return (RefreshResult(status: "withdrawn", revisionId: st.active?.revisionId), hit ? Snapshot(config: embedded.defaults) : nil)
    }

    private func activate(_ d: DataSpec.Deployment, _ r: [String: JSON], _ root: UpdateProtocol.Root,
                          _ newRoots: [UpdateProtocol.Envelope]) async throws -> (RefreshResult, Snapshot?) {
        guard !d.withdraw else { throw Fail("parse") }
        let env = try UpdateProtocol.envelope(try r["data"].need(), limit: DataSpec.dataEnvelopeLimit)
        try DataSpec.checkDevice(d, appId: embedded.appId, platform: embedded.platform, schema: embedded.schema, channel: embedded.channel,
                                 stored: state.generation, dataPayload: env.payload)
        let m = try DataSpec.verifyData(root, env, now: now())
        try DataSpec.checkTarget(m, appId: embedded.appId, platform: embedded.platform, schema: embedded.schema)
        guard m.revisionId == d.revisionId else { throw Fail("digest") }
        let current = state.active?.revisionId
        if UpdateProtocol.bucket(appId: embedded.appId, channel: embedded.channel, seed: d.rolloutSeed, installationId: state.installationId) >= d.rolloutBasisPoints {
            return (RefreshResult(status: "no_update", revisionId: current), nil)
        }
        let dir = revisions.appendingPathComponent(m.revisionId, isDirectory: true)
        let fresh = current != m.revisionId
        if fresh { try await download(m, env.payload, r, into: dir) }

        var st = state
        // Another refresh can't run meanwhile, but check again: the stored generation is what stops a replay.
        guard d.generation > st.generation else { throw Fail("generation") }
        st.active = State.Active(revisionId: m.revisionId, contentDigest: d.contentDigest, target: embedded.target)
        st.generation = d.generation
        st.roots += newRoots
        try commit(st)
        if fresh, let old = current { try? FileManager.default.removeItem(at: revisions.appendingPathComponent(old)) }
        return (RefreshResult(status: "data_available", revisionId: m.revisionId),
                fresh ? Engine.snapshot(m, dir.appendingPathComponent("files", isDirectory: true)) : nil)
    }

    /// Downloads every resource into tmp/, refusing more bytes than signed and checking each SHA-256, then moves the
    /// whole revision into place.
    private func download(_ m: DataSpec.Manifest, _ payload: Data, _ r: [String: JSON], into final: URL) async throws {
        let fm = FileManager.default
        var urls: [String: String] = [:]
        for item in try JSON.optional(r["resources"])?.list() ?? [] {
            let o = try item.fields(["path", "url", "sha256", "sizeBytes", "expireTime"], required: ["path", "url"])
            urls[try o["path"].need().str()] = try o["url"].need().str()
        }
        try prepareBase()
        let total = m.resources.reduce(Int64(0)) { $0 + $1.sizeBytes }
        if total > 0 {
            let free = (try? base.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey]))?.volumeAvailableCapacityForImportantUsage ?? 0
            guard free >= total + 16 << 20 else { throw Fail("storage") }
        }
        let work = tmp.appendingPathComponent("\(m.revisionId)-\(UUID().uuidString)", isDirectory: true)
        defer { try? fm.removeItem(at: work) }
        let files = work.appendingPathComponent("files", isDirectory: true)
        try fm.createDirectory(at: files, withIntermediateDirectories: true)
        for res in m.resources {
            guard let s = urls[res.path] else { throw Fail("parse") }
            try Engine.checkURL(s)
            guard let url = URL(string: s) else { throw Fail("url") }
            let dest = files.appendingPathComponent(res.path)
            try fm.createDirectory(at: dest.deletingLastPathComponent(), withIntermediateDirectories: true)
            try await http.download(url, to: dest, maxBytes: res.sizeBytes)
            guard try Engine.fileDigest(dest) == (res.sizeBytes, res.sha256) else { throw Fail("digest") }
        }
        try payload.write(to: work.appendingPathComponent("data.json"), options: .atomic)
        try? fm.removeItem(at: final)
        try fm.createDirectory(at: revisions, withIntermediateDirectories: true)
        try fm.moveItem(at: work, to: final)
    }

    static func fileDigest(_ url: URL) throws -> (Int64, String) {
        let h = try FileHandle(forReadingFrom: url)
        defer { try? h.close() }
        var hash = SHA256()
        var n: Int64 = 0
        while let chunk = try h.read(upToCount: 64 << 10), !chunk.isEmpty {
            n += Int64(chunk.count)
            hash.update(data: chunk)
        }
        return (n, Codec.hex(Data(hash.finalize())))
    }

    // MARK: storage

    private func commit(_ st: State) throws {
        try prepareBase()
        try Engine.save(st, base: base)
        state = st
    }

    private func prepareBase() throws {
        try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        // Downloaded data comes back from the server; it doesn't belong in device backups.
        var u = base
        var v = URLResourceValues()
        v.isExcludedFromBackup = true
        try? u.setResourceValues(v)
    }

    private static func save(_ st: State, base: URL) throws {
        try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        try st.data.write(to: base.appendingPathComponent("state.json"), options: .atomic)
    }

    private static func newInstallationId() -> String {
        var b = [UInt8](repeating: 0, count: 24)
        guard SecRandomCopyBytes(kSecRandomDefault, b.count, &b) == errSecSuccess else { return UUID().uuidString.lowercased() }
        return Data(b).base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
    }
}
