import Foundation
import PatchPilotData

/// Forwards the TurboModule to the PatchPilot Swift data SDK; all verification happens there.
@objc(PatchPilotDataBridge)
public final class PatchPilotDataBridge: NSObject {
    @objc public static let shared = PatchPilotDataBridge()

    private let lock = NSLock()
    private var configured = false
    private var watcher: Task<Void, Never>?
    private var data: PatchPilotData { PatchPilotData.shared }

    /// Configures the shared SDK from the main bundle on first use and returns nil, or the failure, which the next call retries.
    @objc public func setUp() -> String? {
        lock.lock()
        defer { lock.unlock() }
        if configured { return nil }
        do {
            try data.configure()
        } catch {
            return "PatchPilotData.embedded.json: \(error)"
        }
        configured = true
        return nil
    }

    /// One read from one snapshot (`value` takes the SDK's lock once), so a refresh between calls can't mix revisions.
    private func value(_ key: String) -> PatchPilotValue? { data.value(key) }

    @objc public func getBool(_ key: String) -> NSNumber? {
        guard case .bool(let b)? = value(key) else { return nil }
        return NSNumber(value: b)
    }

    @objc public func getInt(_ key: String) -> NSNumber? {
        guard case .int(let n)? = value(key) else { return nil }
        return NSNumber(value: Double(n))
    }

    @objc public func getDouble(_ key: String) -> NSNumber? {
        guard case .double(let d)? = value(key) else { return nil }
        return NSNumber(value: d)
    }

    @objc public func getString(_ key: String) -> String? {
        guard case .string(let s)? = value(key) else { return nil }
        return s
    }

    @objc public func getJson(_ key: String) -> String? {
        guard case .json(let d)? = value(key) else { return nil }
        return String(decoding: d, as: UTF8.self)
    }

    @objc public func flag(_ key: String, attributes: [String: String]) -> [String: Any]? {
        guard let f = data.flag(key, context: FlagContext(attributes: attributes)) else { return nil }
        let pair: (String, Any)
        switch f.value {
        case .bool(let b): pair = ("bool", b)
        case .int(let n): pair = ("int", Double(n))
        case .double(let d): pair = ("double", d)
        case .string(let s): pair = ("string", s)
        case .json(let d): pair = ("json", String(decoding: d, as: UTF8.self))
        }
        return ["variant": f.variant, "type": pair.0, "value": pair.1]
    }

    @objc public func resource(_ path: String) -> String? { data.resource(path)?.path }

    @objc public func revisionId() -> String? { data.revisionId }

    @objc public func refresh(completion: @escaping ([String: Any]) -> Void) {
        let data = self.data
        Task {
            let r = await data.refresh()
            completion(["status": r.status, "revisionId": r.revisionId ?? NSNull(), "error": r.error ?? NSNull()])
        }
    }

    /// Calls onChange with each revision switch after the current one, until `stopWatching()`. Call after `setUp()`.
    @objc public func watch(_ onChange: @escaping (String?) -> Void) {
        lock.lock()
        defer { lock.unlock() }
        guard watcher == nil else { return }
        let changes = data.changes
        watcher = Task {
            var first = true
            for await id in changes {
                if !first { onChange(id) }
                first = false
            }
        }
    }

    @objc public func stopWatching() {
        lock.lock()
        defer { lock.unlock() }
        watcher?.cancel()
        watcher = nil
    }
}
