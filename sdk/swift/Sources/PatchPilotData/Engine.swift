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
    /// SHA-256 of the file: a new file (new root, schema or defaults) starts from a fresh state.
    let digest: String

    static func parse(_ data: Data) throws -> Embedded {
        let (tree, raws) = try JSONReader.parseKeepingValues(data, maxDepth: 64)
        let o = try tree.fields(["format", "deliveryUrl", "organizationId", "appId", "platform", "channel", "schema", "defaults", "root"])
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
        return Embedded(deliveryUrl: url, organizationId: org, appId: app, platform: platform, channel: channel, schema: schema,
                        defaults: defaults, root: root, digest: Codec.hex(Codec.sha256(data)))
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

/// Everything the SDK remembers for one installation.
struct State {
    struct Active: Equatable { let revisionId: String, contentDigest: String }

    let binary: String
    let installationId: String
    var generation: Int64 = 0
    /// Roots newer than the embedded one, oldest first; re-verified from the embedded root on every check.
    var roots: [UpdateProtocol.Envelope] = []
    var active: Active?

    var data: Data {
        JSONWriter.write([
            ("format", Int64(1)), ("binary", binary), ("installationId", installationId), ("generation", generation),
            ("roots", roots.map { $0.json } as [Any?]),
            ("active", active.map { [("revisionId", $0.revisionId), ("contentDigest", $0.contentDigest)] as [(String, Any?)] }),
        ] as [(String, Any?)])
    }

    static func parse(_ data: Data) throws -> State {
        let o = try JSONReader.parse(data).fields(["format", "binary", "installationId", "generation", "roots", "active"],
                                                  required: ["format", "binary", "installationId", "generation", "roots"])
        guard try o["format"].need().int() == 1 else { throw Fail("parse") }
        let active = try JSON.optional(o["active"]).map { a -> Active in
            let f = try a.fields(["revisionId", "contentDigest"])
            let id = try f["revisionId"].need().str(), digest = try f["contentDigest"].need().str()
            // The revision ID names a directory, so a tampered state file must not point anywhere else.
            guard Codec.isUUID(id), Codec.isHex64(digest) else { throw Fail("parse") }
            return Active(revisionId: id, contentDigest: digest)
        }
        return State(binary: try o["binary"].need().str(), installationId: try o["installationId"].need().str(),
                     generation: try o["generation"].need().int(),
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
        (state, initial) = Engine.load(base: base, embedded: embedded)
        installationId = state.installationId
    }

    /// Random, app-scoped and stable for the installation; fixed for the engine's life.
    nonisolated let installationId: String
    var generation: Int64 { state.generation }

    // MARK: startup

    /// Reads the state and the active revision. Anything missing, unreadable or from another embedded file gives a
    /// fresh state (keeping a readable installation ID) and the defaults.
    private static func load(base: URL, embedded: Embedded) -> (State, Snapshot) {
        let fm = FileManager.default
        let revisions = base.appendingPathComponent("revisions", isDirectory: true)
        try? fm.removeItem(at: base.appendingPathComponent("tmp"))
        let old = (try? Data(contentsOf: base.appendingPathComponent("state.json"))).flatMap { try? State.parse($0) }
        var st: State
        if let o = old, o.binary == embedded.digest {
            st = o
        } else {
            st = State(binary: embedded.digest, installationId: old?.installationId ?? newInstallationId())
        }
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
        if st.active != old?.active || old?.binary != embedded.digest { try? save(st, base: base) }
        return (st, snap)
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

    /// The embedded root and the stored newer ones; a stored chain that no longer verifies is dropped (as in the RN SDK).
    private func trustedRoot() throws -> UpdateProtocol.Root {
        let embeddedRoot = try UpdateProtocol.embeddedRoot(embedded.root, appId: embedded.appId)
        var root = embeddedRoot
        do {
            for env in state.roots { root = try UpdateProtocol.verifyRoot(root, env, now: now()) }
        } catch {
            state.roots = []
            return embeddedRoot
        }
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
        st.active = State.Active(revisionId: m.revisionId, contentDigest: d.contentDigest)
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
