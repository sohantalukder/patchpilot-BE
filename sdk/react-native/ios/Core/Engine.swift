import CryptoKit
import Foundation

/// The network, behind a protocol so the engine runs (and is tested) without URLSession.
public protocol HTTPClient {
    /// POSTs a JSON body; returns the status and at most maxBytes of the body.
    func postJSON(_ url: String, body: Data, maxBytes: Int) throws -> (Int, Data)
    /// GETs url and streams the body into `chunk`; throws on any status but 200.
    func get(_ url: String, chunk: (Data) throws -> Void) throws
}

/// The build-time configuration from PatchPilot.embedded.json (ADR-0016 §3).
public struct Embedded {
    let deliveryUrl: String, organizationId: String, appId: String, platform: String, runtimeId: String, channel: String
    let root: UpdateProtocol.Envelope
    /// SHA-256 of the file, part of the binary identity.
    let digest: String
    /// Whether the build may send events (ADR-0017 §4); off when the field is missing.
    var telemetry = false

    public static func parse(_ data: Data) throws -> Embedded {
        let o = try JSONReader.parse(data).fields(
            ["schema", "deliveryUrl", "organizationId", "appId", "platform", "runtimeId", "fingerprint", "channel", "telemetry", "root"],
            required: ["schema", "deliveryUrl", "organizationId", "appId", "platform", "runtimeId", "fingerprint", "channel", "root"])
        var telemetry = false
        if let t = o["telemetry"] {
            guard case .bool(let b) = t else { throw Fail("parse") }
            telemetry = b
        }
        guard try o["schema"].need().int() == 1 else { throw Fail("parse") }
        let ids = try ["organizationId", "appId", "runtimeId"].map { try o[$0].need().str() }
        guard ids.allSatisfy(Codec.isUUID) else { throw Fail("parse") }
        let platform = try o["platform"].need().str()
        guard platform == "android" || platform == "ios" else { throw Fail("parse") }
        var url = try o["deliveryUrl"].need().str()
        while url.hasSuffix("/") { url.removeLast() }
        try Engine.checkURL(url)
        return Embedded(deliveryUrl: url, organizationId: ids[0], appId: ids[1], platform: platform, runtimeId: ids[2],
                        channel: try o["channel"].need().str(), root: try UpdateProtocol.envelope(try o["root"].need()),
                        digest: Codec.hex(Codec.sha256(data)), telemetry: telemetry)
    }
}

/// What a check did.
public struct CheckResult: Equatable {
    public let status: String
    public var updateId: String? = nil
    public var error: String? = nil
}

/// The update engine (ADR-0016 §5–§7): state, startup recovery, check, download, withdrawal and promotion.
///
/// Layout under `base`: state.json, state.lock, updates/<updateId>/<artifact paths>, tmp/. Every state change happens
/// under an in-process lock plus flock on state.lock, and is written atomically (temp file, fsync, rename).
public final class Engine {
    public static let maxAttempts = 2
    private static let loopback: Set<String> = ["127.0.0.1", "localhost", "::1"]

    /// https, or plain http only to this device's loopback (local testing on a simulator).
    public static func checkURL(_ url: String) throws {
        guard let u = URLComponents(string: url), let host = u.host, !host.isEmpty, u.user == nil, u.password == nil,
              u.scheme == "https" || (u.scheme == "http" && loopback.contains(host)) else { throw Fail("url") }
    }

    private let base: URL
    let embedded: Embedded
    private let binary: String
    private let http: HTTPClient
    private let now: () -> Int64
    private let lock = NSRecursiveLock()
    private let fm = FileManager.default
    private var updates: URL { base.appendingPathComponent("updates", isDirectory: true) }
    private var tmp: URL { base.appendingPathComponent("tmp", isDirectory: true) }
    private var stateURL: URL { base.appendingPathComponent("state.json") }
    private let events: Events

    /// The update this process launched, if any.
    public private(set) var launched: Installed?

    private let device: DeviceInfo

    public init(base: URL, embedded: Embedded, binaryVersion: String, http: HTTPClient,
                now: @escaping () -> Int64 = { Int64(Date().timeIntervalSince1970) }, device: DeviceInfo = DeviceInfo()) {
        self.device = device
        self.base = base
        self.embedded = embedded
        self.binary = "\(embedded.runtimeId):\(embedded.digest):\(binaryVersion)"
        self.http = http
        self.now = now
        self.events = Events(base: base, allowed: embedded.telemetry)
    }

    // MARK: startup

    /// Picks the bundle to start, before React exists. Returns a verified entry file, or nil for the embedded bundle.
    public func launchBundle() -> URL? {
        do {
            return try locked {
                var st = load()
                try? fm.removeItem(at: tmp)
                var pick: Installed?
                let t = now()
                if var c = st.candidate {
                    if c.attempts >= Engine.maxAttempts {
                        st.candidate = nil
                        st.quarantine(c.updateId, "update \(c.updateId) wasn't confirmed healthy after \(Engine.maxAttempts) starts")
                        events.add("update_rolled_back", time: t, updateId: c.updateId, error: "unhealthy")
                    } else if !intact(c) {
                        st.candidate = nil
                        st.quarantine(c.updateId, "update \(c.updateId) files changed on disk")
                        events.add("update_rolled_back", time: t, updateId: c.updateId, error: "files_changed")
                    } else {
                        c.attempts += 1
                        st.candidate = c
                        pick = c
                        if c.attempts == 1 { events.add("update_started", time: t, updateId: c.updateId) }
                    }
                }
                if pick == nil, let c = st.current {
                    if intact(c) {
                        pick = c
                    } else {
                        st.current = nil
                        st.quarantine(c.updateId, "update \(c.updateId) files changed on disk")
                        events.add("update_rolled_back", time: t, updateId: c.updateId, error: "files_changed")
                    }
                }
                events.add("session_start", time: t, updateId: pick?.updateId)
                try save(st)
                let keep = Set([st.current?.updateId, st.candidate?.updateId].compactMap { $0 })
                for d in (try? fm.contentsOfDirectory(atPath: updates.path)) ?? [] where !keep.contains(d) {
                    try? fm.removeItem(at: updates.appendingPathComponent(d))
                }
                launched = pick
                return pick.map { dir($0.updateId).appendingPathComponent($0.entry) }
            }
        } catch {
            launched = nil
            return nil
        }
    }

    /// Promotes the launched candidate to current after JavaScript reported health and the stability window passed.
    public func promote() {
        try? locked {
            var st = load()
            guard let c = st.candidate, let running = launched, c.updateId == running.updateId else { return }
            let old = st.current
            var promoted = c
            promoted.attempts = 0
            st.current = promoted
            st.candidate = nil
            st.lastError = nil
            try save(st)
            events.add("update_healthy", time: now(), updateId: c.updateId)
            if let o = old, o.updateId != c.updateId { try? fm.removeItem(at: dir(o.updateId)) }
        }
    }

    // MARK: check and download

    /// Asks the delivery API for an update and stages it for the next launch, then sends queued events. Never throws.
    public func check() -> CheckResult {
        defer { sendEvents() }
        do {
            return try doCheck()
        } catch let f as Fail {
            record("check failed: \(f.code)")
            return CheckResult(status: "error", error: f.code)
        } catch {
            record("check failed: network")
            return CheckResult(status: "error", error: "network")
        }
    }

    /// Turns events on or off for this installation; off deletes queued events.
    public func setTelemetry(_ on: Bool) {
        try? locked { events.setEnabled(on) }
    }

    /// Sends the oldest queued events (ADR-0017 §1). A stored (202) or unfixable (400, 413) batch leaves the queue;
    /// anything else keeps it for the next check. Never throws.
    private func sendEvents() {
        guard let (installationId, batch) = try? locked({ (load().installationId, events.peek()) }), !batch.isEmpty else { return }
        var fields: [(String, Any?)] = [
            ("protocol", Int64(1)), ("organizationId", embedded.organizationId), ("appId", embedded.appId), ("platform", embedded.platform),
            ("runtimeId", embedded.runtimeId), ("channel", embedded.channel), ("installationId", installationId),
        ]
        if let os = DeviceInfo.majorMinor(device.osVersion) { fields.append(("osVersion", os)) }
        if let sdk = device.sdkVersion { fields.append(("sdkVersion", sdk)) }
        fields.append(("events", batch.map { $0.pairs as Any? }))
        let body = JSONWriter.write(fields)
        guard let (status, _) = try? http.postJSON("\(embedded.deliveryUrl)/v1/events", body: body, maxBytes: 4096) else { return }
        if status == 202 || status == 400 || status == 413 { try? locked { events.remove(Set(batch.map(\.id))) } }
    }

    private func doCheck() throws -> CheckResult {
        let st0 = try locked { load() }
        let trusted = try trustedRoot(st0)
        let body = JSONWriter.write([
            ("protocol", Int64(1)), ("organizationId", embedded.organizationId), ("appId", embedded.appId), ("platform", embedded.platform),
            ("runtimeId", embedded.runtimeId), ("channel", embedded.channel), ("installationId", st0.installationId),
            ("generation", st0.generation), ("rootVersion", trusted.version),
        ] as [(String, Any?)])
        let (status, data) = try http.postJSON("\(embedded.deliveryUrl)/v1/check", body: body, maxBytes: 4 * 1024 * 1024)
        if status == 503 || status == 429 { record(nil); return CheckResult(status: "temporarily_unavailable") }
        guard status == 200 else { throw Fail("http_\(status)") }
        let r = try JSONReader.parse(data).fields(["status", "deployment", "content", "roots", "downloads"], required: ["status"])
        let kind = try r["status"].need().str()
        guard kind == "update_available" || kind == "withdrawn" else { record(nil); return CheckResult(status: kind) }

        var root = trusted
        let newRoots = try (JSON.optional(r["roots"])?.list() ?? []).map(UpdateProtocol.envelope)
        for env in newRoots { root = try UpdateProtocol.verifyRoot(root, env, now: now()) }
        let d = try UpdateProtocol.verifyDeployment(root, try UpdateProtocol.envelope(try r["deployment"].need()), now: now())
        return kind == "withdrawn" ? try withdraw(d, newRoots) : try stage(d, r, root, newRoots)
    }

    private func withdraw(_ d: UpdateProtocol.Deployment, _ newRoots: [UpdateProtocol.Envelope]) throws -> CheckResult {
        guard d.withdraw else { throw Fail("parse") }
        return try locked {
            var st = load()
            try UpdateProtocol.checkDevice(d, appId: embedded.appId, platform: embedded.platform, runtimeId: embedded.runtimeId,
                                           channel: embedded.channel, stored: st.generation, contentPayload: nil)
            let hit = { (i: Installed?) -> Bool in i.map { $0.updateId == d.updateId || $0.contentDigest == d.contentDigest } ?? false }
            let gone = [st.current, st.candidate].compactMap { $0 }.filter { hit($0) }
            if hit(st.current) { st.current = nil }
            if hit(st.candidate) { st.candidate = nil }
            st.generation = d.generation
            st.roots += newRoots
            st.lastError = nil
            st.lastCheck = now()
            try save(st)
            for g in gone where g.updateId != launched?.updateId { try? fm.removeItem(at: dir(g.updateId)) }
            return CheckResult(status: "withdrawn", updateId: d.updateId)
        }
    }

    private func stage(_ d: UpdateProtocol.Deployment, _ r: [String: JSON], _ root: UpdateProtocol.Root,
                       _ newRoots: [UpdateProtocol.Envelope]) throws -> CheckResult {
        guard !d.withdraw else { throw Fail("parse") }
        let content = try UpdateProtocol.envelope(try r["content"].need())
        let st0 = try locked { load() }
        try UpdateProtocol.checkDevice(d, appId: embedded.appId, platform: embedded.platform, runtimeId: embedded.runtimeId,
                                       channel: embedded.channel, stored: st0.generation, contentPayload: content.payload)
        let m = try UpdateProtocol.verifyContent(root, content, now: now())
        try UpdateProtocol.checkTarget(m, appId: embedded.appId, platform: embedded.platform, runtimeId: embedded.runtimeId)
        guard m.updateId == d.updateId else { throw Fail("digest") }
        if UpdateProtocol.bucket(appId: embedded.appId, channel: embedded.channel, seed: d.rolloutSeed, installationId: st0.installationId) >= d.rolloutBasisPoints {
            record(nil)
            return CheckResult(status: "no_update")
        }
        if st0.quarantined.contains(m.updateId) { record(nil); return CheckResult(status: "quarantined", updateId: m.updateId) }
        if ![st0.current, st0.candidate].contains(where: { $0?.updateId == m.updateId }) {
            do {
                try download(m, r)
            } catch {
                try? locked { events.add("update_download_failed", time: now(), updateId: m.updateId, error: events.downloadError((error as? Fail)?.code ?? "network")) }
                throw error
            }
            try? locked { events.add("update_downloaded", time: now(), updateId: m.updateId) }
        }

        let installed = Installed(updateId: m.updateId, generation: d.generation, contentDigest: d.contentDigest, entry: m.entry, artifacts: m.artifacts)
        try locked {
            var st = load()
            guard d.generation > st.generation else { throw Fail("generation") }
            let replaced = st.candidate
            if st.current?.updateId == m.updateId {
                st.current = installed
                st.candidate = nil
            } else if let c = st.candidate, c.updateId == m.updateId {
                var next = installed
                next.attempts = c.attempts
                st.candidate = next
            } else {
                st.candidate = installed
            }
            if let old = replaced, old.updateId != m.updateId, old.updateId != launched?.updateId { try? fm.removeItem(at: dir(old.updateId)) }
            st.generation = d.generation
            st.roots += newRoots
            st.lastError = nil
            st.lastCheck = now()
            try save(st)
        }
        return CheckResult(status: "update_available", updateId: m.updateId)
    }

    /// Downloads every file into tmp/, checking size and SHA-256 while streaming, then moves the folder into place.
    private func download(_ m: UpdateProtocol.Manifest, _ r: [String: JSON]) throws {
        var urls: [String: String] = [:]
        for item in try r["downloads"].need().list() {
            let o = try item.fields(["path", "url", "sha256", "sizeBytes", "expireTime"])
            urls[try o["path"].need().str()] = try o["url"].need().str()
        }
        let total = m.artifacts.reduce(Int64(0)) { $0 + $1.sizeBytes }
        try fm.createDirectory(at: base, withIntermediateDirectories: true)
        let free = (try? base.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey]))?.volumeAvailableCapacityForImportantUsage ?? 0
        guard free >= total + 16 * 1024 * 1024 else { throw Fail("storage") }
        let work = tmp.appendingPathComponent("\(m.updateId)-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: work, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: work) }
        for a in m.artifacts {
            guard let url = urls[a.path] else { throw Fail("parse") }
            try Engine.checkURL(url)
            let dest = work.appendingPathComponent(a.path)
            try fm.createDirectory(at: dest.deletingLastPathComponent(), withIntermediateDirectories: true)
            fm.createFile(atPath: dest.path, contents: nil)
            let out = try FileHandle(forWritingTo: dest)
            var hash = SHA256()
            var n: Int64 = 0
            do {
                try http.get(url) { chunk in
                    n += Int64(chunk.count)
                    guard n <= a.sizeBytes else { throw Fail("digest") }
                    hash.update(data: chunk)
                    out.write(chunk)
                }
                out.synchronizeFile()
                out.closeFile()
            } catch {
                out.closeFile()
                throw error
            }
            guard n == a.sizeBytes, Codec.hex(Data(hash.finalize())) == a.sha256 else { throw Fail("digest") }
        }
        let final = dir(m.updateId)
        try? fm.removeItem(at: final)
        try fm.createDirectory(at: updates, withIntermediateDirectories: true)
        try fm.moveItem(at: work, to: final)
    }

    // MARK: status

    public func status() -> [String: Any?] {
        let st = (try? locked { load() })
        return [
            "running": launched?.updateId ?? "embedded", "currentUpdateId": st?.current?.updateId, "pendingUpdateId": st?.candidate?.updateId,
            "generation": st?.generation ?? 0, "channel": embedded.channel, "runtimeId": embedded.runtimeId,
            "installationId": st?.installationId, "quarantined": st?.quarantined ?? [], "lastError": st?.lastError, "lastCheck": st?.lastCheck,
            "telemetry": events.enabled,
        ]
    }

    // MARK: internals

    private func trustedRoot(_ st: State) throws -> UpdateProtocol.Root {
        var root = try UpdateProtocol.embeddedRoot(embedded.root, appId: embedded.appId)
        for env in st.roots { root = try UpdateProtocol.verifyRoot(root, env, now: now()) }
        return root
    }

    private func intact(_ i: Installed) -> Bool {
        i.artifacts.allSatisfy { a in
            let url = dir(i.updateId).appendingPathComponent(a.path)
            guard let h = try? FileHandle(forReadingFrom: url) else { return false }
            defer { h.closeFile() }
            var hash = SHA256()
            var n: Int64 = 0
            while true {
                let chunk = h.readData(ofLength: 64 * 1024)
                if chunk.isEmpty { break }
                n += Int64(chunk.count)
                hash.update(data: chunk)
            }
            return n == a.sizeBytes && Codec.hex(Data(hash.finalize())) == a.sha256
        }
    }

    private func dir(_ updateId: String) -> URL { updates.appendingPathComponent(updateId, isDirectory: true) }

    private func record(_ error: String?) {
        try? locked {
            var st = load()
            st.lastError = error
            st.lastCheck = now()
            try save(st)
        }
    }

    /// Missing, unreadable or from another store build: a fresh state (keeping a readable installation ID), and
    /// downloaded updates are deleted.
    private func load() -> State {
        let old = (try? Data(contentsOf: stateURL)).flatMap { try? State.parse($0) }
        if var o = old, o.binary == binary {
            if (try? trustedRoot(o)) == nil { o.roots = [] }
            return o
        }
        try? fm.removeItem(at: updates)
        return State(binary: binary, installationId: old?.installationId ?? Engine.newInstallationId())
    }

    private func save(_ st: State) throws {
        try fm.createDirectory(at: base, withIntermediateDirectories: true)
        let t = base.appendingPathComponent("state.json.tmp")
        fm.createFile(atPath: t.path, contents: nil)
        let h = try FileHandle(forWritingTo: t)
        h.write(st.data)
        h.synchronizeFile()
        h.closeFile()
        guard rename(t.path, stateURL.path) == 0 else { throw Fail("storage") }
    }

    private static func newInstallationId() -> String {
        var b = [UInt8](repeating: 0, count: 24)
        _ = SecRandomCopyBytes(kSecRandomDefault, b.count, &b)
        return Data(b).base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
    }

    private func locked<T>(_ body: () throws -> T) throws -> T {
        lock.lock()
        defer { lock.unlock() }
        try fm.createDirectory(at: base, withIntermediateDirectories: true)
        let fd = open(base.appendingPathComponent("state.lock").path, O_RDWR | O_CREAT, 0o600)
        guard fd >= 0 else { throw Fail("storage") }
        defer { close(fd) }
        guard flock(fd, LOCK_EX) == 0 else { throw Fail("storage") }
        defer { flock(fd, LOCK_UN) }
        return try body()
    }
}
