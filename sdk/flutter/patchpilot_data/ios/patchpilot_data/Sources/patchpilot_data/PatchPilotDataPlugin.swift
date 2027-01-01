import Flutter
import PatchPilotData

/// Forwards the Pigeon host API to the PatchPilot Swift data SDK; all verification happens there.
public final class PatchPilotDataPlugin: NSObject, FlutterPlugin, PatchPilotDataHostApi {
    public static func register(with registrar: FlutterPluginRegistrar) {
        let plugin = PatchPilotDataPlugin()
        PatchPilotDataHostApiSetup.setUp(binaryMessenger: registrar.messenger(), api: plugin)
        PatchPilotStoreHostApiSetup.setUp(binaryMessenger: registrar.messenger(), api: StoreHost(configure: plugin.ready))
    }

    /// Configures the shared SDK from the main bundle on first use; a failure is retried on the next call.
    func ready() throws -> PatchPilotData {
        try Self.configureOnce()
        return PatchPilotData.shared
    }

    private static let lock = NSLock()
    private static var configured = false

    private static func configureOnce() throws {
        lock.lock()
        defer { lock.unlock() }
        if configured { return }
        do {
            try PatchPilotData.shared.configure()
        } catch {
            throw PigeonError(code: "configure", message: "\(error)", details: nil)
        }
        configured = true
    }

    func getBool(key: String) throws -> Bool? { try ready().bool(key) }

    func getInt(key: String) throws -> Int64? { try ready().int(key) }

    func getDouble(key: String) throws -> Double? { try ready().double(key) }

    func getString(key: String) throws -> String? { try ready().string(key) }

    func getJson(key: String) throws -> String? { try ready().json(key).map { String(decoding: $0, as: UTF8.self) } }

    func flag(key: String, attributes: [String: String]) throws -> FlagMessage? {
        guard let f = try ready().flag(key, context: FlagContext(attributes: attributes)) else { return nil }
        switch f.value {
        case .bool(let b): return FlagMessage(variant: f.variant, type: "bool", value: b)
        case .int(let n): return FlagMessage(variant: f.variant, type: "int", value: n)
        case .double(let d): return FlagMessage(variant: f.variant, type: "double", value: d)
        case .string(let s): return FlagMessage(variant: f.variant, type: "string", value: s)
        case .json(let d): return FlagMessage(variant: f.variant, type: "json", value: String(decoding: d, as: UTF8.self))
        }
    }

    func resource(path: String) throws -> String? { try ready().resource(path)?.path }

    func revisionId() throws -> String? { try ready().revisionId }

    func screen(id: String) throws -> ScreenMessage {
        let sdk = try ready()
        guard let s = sdk.screen(id) else { return ScreenMessage(failure: sdk.screenFailure(id) ?? "missing") }
        return ScreenMessage(json: String(decoding: s.json(), as: UTF8.self))
    }

    func refresh() async throws -> RefreshMessage {
        let r = await (try ready()).refresh()
        return RefreshMessage(status: r.status, revisionId: r.revisionId, error: r.error)
    }

    func reportSession() async throws -> Bool { await (try ready()).reportSession() }

    func changes() -> AsyncThrowingStream<ChangeMessage, Error> {
        AsyncThrowingStream { c in
            let task = Task {
                do {
                    for await id in try self.ready().changes { c.yield(ChangeMessage(revisionId: id)) }
                    c.finish()
                } catch {
                    c.finish(throwing: error)
                }
            }
            c.onTermination = { _ in task.cancel() }
        }
    }
}
