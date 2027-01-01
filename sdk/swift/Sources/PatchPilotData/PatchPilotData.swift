import Foundation
#if canImport(Observation)
import Observation
#endif

/// A config value or the value of a flag variant.
public enum PatchPilotValue: Equatable, Sendable {
    case bool(Bool)
    case int(Int64)
    case double(Double)
    case string(String)
    /// The exact JSON bytes the customer signed; decode them with JSONDecoder.
    case json(Data)

    init?(_ t: DataSpec.TypedValue) {
        switch (t.type, t.value) {
        case ("bool", .bool(let b)): self = .bool(b)
        case ("int", .int(let n)): self = .int(n)
        case ("double", _): guard let d = Double(String(decoding: t.raw, as: UTF8.self)) else { return nil }; self = .double(d)
        case ("string", .string(let s)): self = .string(s)
        case ("json", _): self = .json(t.raw)
        default: return nil
        }
    }
}

/// What the app knows about this user and build when it evaluates a flag. Attributes never leave the device.
public struct FlagContext: Sendable {
    public var appVersion: String
    public var attributes: [String: String]

    /// `appVersion` defaults to the main bundle's CFBundleShortVersionString.
    public init(appVersion: String? = nil, attributes: [String: String] = [:]) {
        self.appVersion = appVersion ?? (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
        self.attributes = attributes
    }
}

/// The variant a flag serves and its value.
public struct FlagValue: Equatable, Sendable {
    public let variant: String
    public let value: PatchPilotValue
}

/// Signed remote config, feature flags and resource files (data protocol v1).
///
/// Call `configure()` once at launch, then read values anywhere. Reads never block on the network: they return the
/// active signed revision, or the defaults built into the app until one arrives. `refresh()` checks for new data.
public final class PatchPilotData: @unchecked Sendable {
    public static let shared = PatchPilotData()

    private let lock = NSLock()
    private var engine: Engine?
    private var embedded: Embedded?
    private var http: DataHTTP?
    private var snapshot = Snapshot()
    private var installationId = ""
    private var listeners: [UUID: AsyncStream<String?>.Continuation] = [:]

    public init() {}

    public enum ConfigureError: Error {
        /// The embedded file isn't in the bundle.
        case missingEmbeddedFile
        /// The embedded file failed a check (the failure class, for example parse, url or signature).
        case invalidEmbeddedFile(String)
    }

    /// Reads `PatchPilotData.embedded.json` from `bundle` and loads the last verified revision from Application Support.
    public func configure(bundle: Bundle = .main) throws {
        guard let url = bundle.url(forResource: "PatchPilotData.embedded", withExtension: "json"),
              let data = try? Data(contentsOf: url) else { throw ConfigureError.missingEmbeddedFile }
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try configure(embeddedFile: data, directory: support.appendingPathComponent("PatchPilotData", isDirectory: true))
    }

    /// Configures from the embedded file's bytes, keeping state under `directory`.
    public func configure(embeddedFile: Data, directory: URL) throws {
        try configure(embeddedFile: embeddedFile, directory: directory, http: URLSessionHTTP(), now: { Int64(Date().timeIntervalSince1970) })
    }

    func configure(embeddedFile: Data, directory: URL, http: DataHTTP, now: @escaping @Sendable () -> Int64) throws {
        let e: Embedded
        do { e = try Embedded.parse(embeddedFile) } catch let f as Fail { throw ConfigureError.invalidEmbeddedFile(f.code) }
        let engine = Engine(base: directory.appendingPathComponent(e.appId, isDirectory: true), embedded: e, http: http, now: now)
        lock.lock()
        self.engine = engine
        self.embedded = e
        self.http = http
        snapshot = engine.initial
        installationId = engine.installationId
        lock.unlock()
        publish(engine.initial.revisionId)
    }

    /// The embedded file and HTTP client, once configured (for the store check).
    func configuredStore() -> (Embedded, DataHTTP)? {
        locked { embedded.flatMap { e in http.map { (e, $0) } } }
    }

    /// The embedded file, HTTP client and installation ID, once configured (for the session report).
    func configuredSession() -> (Embedded, DataHTTP, String)? {
        locked { embedded.flatMap { e in http.map { (e, $0, installationId) } } }
    }

    private func locked<T>(_ body: () -> T) -> T {
        lock.lock()
        defer { lock.unlock() }
        return body()
    }

    // MARK: config

    /// The value for `key` with the requested type: from the active revision, else the embedded defaults, else nil.
    public func value(_ key: String) -> PatchPilotValue? {
        locked { snapshot.config[key] ?? embedded?.defaults[key] }.flatMap(PatchPilotValue.init)
    }

    private func typed<T>(_ key: String, _ pick: (PatchPilotValue) -> T?) -> T? {
        if let v = value(key).flatMap(pick) { return v }
        return locked { embedded?.defaults[key] }.flatMap(PatchPilotValue.init).flatMap(pick)
    }

    public func bool(_ key: String) -> Bool? { typed(key) { if case .bool(let b) = $0 { return b }; return nil } }
    public func int(_ key: String) -> Int64? { typed(key) { if case .int(let n) = $0 { return n }; return nil } }
    public func double(_ key: String) -> Double? { typed(key) { if case .double(let d) = $0 { return d }; return nil } }
    public func string(_ key: String) -> String? { typed(key) { if case .string(let s) = $0 { return s }; return nil } }
    /// The signed JSON bytes of a `json` value.
    public func json(_ key: String) -> Data? { typed(key) { if case .json(let d) = $0 { return d }; return nil } }

    // MARK: flags and resources

    /// Evaluates a flag of the active revision on the device. nil when no revision is active or it has no such flag.
    public func flag(_ key: String, context: FlagContext = FlagContext()) -> FlagValue? {
        let (f, e, inst) = locked { (snapshot.flags[key], embedded, installationId) }
        guard let f, let e else { return nil }
        let ctx = FlagEvaluator.Context(appId: e.appId, platform: e.platform, channel: e.channel, appVersion: context.appVersion,
                                        installationId: inst, attributes: context.attributes)
        let name = FlagEvaluator.evaluate(f, ctx)
        return f.variants[name].flatMap(PatchPilotValue.init).map { FlagValue(variant: name, value: $0) }
    }

    /// The local file of a resource of the active revision. Treat SVG as an image file; never load it as HTML.
    public func resource(_ path: String) -> URL? {
        locked {
            guard snapshot.resources[path] != nil, let files = snapshot.files else { return nil }
            return files.appendingPathComponent(path)
        }
    }

    /// The active revision ID, or nil while the embedded defaults are in use.
    public var revisionId: String? { locked { snapshot.revisionId } }

    // MARK: screens

    /// The signed UI screen `id` (ADR-0035, `ui/<id>.json` in the active revision), parsed and resolved for catalog
    /// `Screens.catalog`, or nil. nil means show the app's built-in screen: there is no such screen, or it failed a
    /// check; `screenFailure(_:)` says which. The file was checked against the signed manifest when it was downloaded.
    public func screen(_ id: String) -> SignedScreen? { try? loadScreen(id) }

    /// Why `screen(_:)` returns nil for `id` ("missing", or a ui-v1 failure class), or nil when it returns a screen.
    public func screenFailure(_ id: String) -> String? {
        do { _ = try loadScreen(id); return nil } catch let f as Fail { return f.code } catch { return "missing" }
    }

    private func loadScreen(_ id: String) throws -> SignedScreen {
        let snap = locked { snapshot }
        guard let files = snap.files, let r = snap.resources["ui/\(id).json"] else { throw Fail("missing") }
        guard r.sizeBytes <= Screens.maxBytes else { throw Fail("limit") }
        guard let doc = try? Data(contentsOf: files.appendingPathComponent(r.path)) else { throw Fail("missing") }
        let s = try Screens.parse(doc)
        guard s.id == id else { throw Fail("parse") }
        return try Screens.resolve(s, config: snap.config, contentTypes: snap.resources.mapValues(\.contentType)) { files.appendingPathComponent($0) }
    }

    // MARK: refresh and changes

    /// Checks for new data. On success the new values replace the old ones at once and `changes` reports it; any
    /// failure keeps the current values.
    @discardableResult
    public func refresh() async -> RefreshResult {
        guard let engine = locked({ self.engine }) else { return RefreshResult(status: "error", error: "not_configured") }
        let (result, next) = await engine.refresh()
        if let next {
            locked { snapshot = next }
            publish(next.revisionId)
        }
        return result
    }

    /// The active revision ID each time the values change (nil: back to the embedded defaults). Each access is a new
    /// stream that starts with the current revision.
    public var changes: AsyncStream<String?> {
        AsyncStream { c in
            let id = UUID()
            locked {
                listeners[id] = c
                c.yield(snapshot.revisionId)
            }
            c.onTermination = { [weak self] _ in self?.locked { _ = self?.listeners.removeValue(forKey: id) } }
        }
    }

    private func publish(_ revisionId: String?) {
        for c in locked({ Array(listeners.values) }) { c.yield(revisionId) }
    }
}

#if canImport(Observation)
/// A SwiftUI-friendly view of PatchPilotData: views that read through it update when new data arrives.
@available(iOS 17.0, macOS 14.0, *)
@MainActor
@Observable
public final class PatchPilotDataModel {
    /// The active revision ID, or nil while the embedded defaults are in use.
    public private(set) var revisionId: String?
    @ObservationIgnored private let sdk: PatchPilotData
    @ObservationIgnored private var task: Task<Void, Never>?

    public init(_ sdk: PatchPilotData = .shared) {
        self.sdk = sdk
        revisionId = sdk.revisionId
        task = Task { [weak self] in
            for await id in sdk.changes { self?.revisionId = id }
        }
    }

    deinit { task?.cancel() }

    // Each getter reads revisionId so SwiftUI re-renders when it changes.
    public func bool(_ key: String) -> Bool? { _ = revisionId; return sdk.bool(key) }
    public func int(_ key: String) -> Int64? { _ = revisionId; return sdk.int(key) }
    public func double(_ key: String) -> Double? { _ = revisionId; return sdk.double(key) }
    public func string(_ key: String) -> String? { _ = revisionId; return sdk.string(key) }
    public func json(_ key: String) -> Data? { _ = revisionId; return sdk.json(key) }
    public func flag(_ key: String, context: FlagContext = FlagContext()) -> FlagValue? { _ = revisionId; return sdk.flag(key, context: context) }
    public func resource(_ path: String) -> URL? { _ = revisionId; return sdk.resource(path) }
    public func screen(_ id: String) -> SignedScreen? { _ = revisionId; return sdk.screen(id) }
    public func refresh() async { await sdk.refresh() }
}
#endif
