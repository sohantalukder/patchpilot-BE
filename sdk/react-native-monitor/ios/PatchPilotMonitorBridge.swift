import CryptoKit
import Foundation
import PatchPilotMonitor

/// Forwards the TurboModule to the PatchPilot Swift monitor core; redaction and limits happen there.
@objc(PatchPilotMonitorBridge)
public final class PatchPilotMonitorBridge: NSObject {
    @MainActor private static var started: Bool?

    /// Once per process: a reloaded React instance must not add the lifecycle observers again.
    ///
    /// A first start also names the session's code (`BundleCode`) off the main thread and calls `done` once it is saved.
    @MainActor @objc public static func start(sendDebug: Bool, sdkVersion: String, accessibilityContext: Bool, integrations: [Any], runtime: [AnyHashable: Any],
                                              done: @escaping (Bool) -> Void) {
        if let s = started { return done(s) }
        #if DEBUG
        let debugBuild = true
        #else
        let debugBuild = false
        #endif
        let s = PatchPilotMonitor.start(options: MonitorOptions(
            sendDebug: sendDebug, debugBuild: debugBuild, sdkName: "react-native", sdkVersion: sdkVersion, accessibilityContext: accessibilityContext,
            integrations: integrations.compactMap { $0 as? String },
            runtime: runtime.reduce(into: [String: String]()) { out, kv in
                if let k = kv.key as? String, let v = kv.value as? String { out[k] = v }
            }))
        started = s
        guard s else { return done(false) }
        DispatchQueue.global(qos: .utility).async {
            if let c = BundleCode.current() { PatchPilotMonitor.setCode(updateId: c.updateId, bundleDigest: c.digest) }
            done(true)
        }
    }

    @objc public static func setConsent(_ consent: String) {
        if let c = Consent(rawValue: consent) { PatchPilotMonitor.setConsent(c) }
    }

    @objc public static func log(_ severity: String, body: String, attributes: [String: Any]) {
        guard let s = Severity(rawValue: severity) else { return }
        PatchPilotMonitor.log(s, body, attributes: attributes.compactMap { k, v in
            switch v {
            case let s as String: return (k, s)
            // An NSNumber of 1 would also cast to Bool, so tell booleans apart by their CF type.
            case let n as NSNumber: return (k, CFGetTypeID(n) == CFBooleanGetTypeID() ? n.boolValue as Any : n.doubleValue)
            default: return nil
            }
        })
    }

    @objc public static func addStep(_ body: String) { PatchPilotMonitor.addStep(body) }

    @objc public static func captureMessage(_ message: String, level: String) { PatchPilotMonitor.captureMessage(message, level: level) }

    @objc public static func captureFeedback(_ message: String, name: String?, email: String?, errorId: String?) {
        PatchPilotMonitor.captureFeedback(message, name: name, email: email, errorId: errorId)
    }

    @objc public static func lastErrorId() -> String? { PatchPilotMonitor.lastErrorId() }

    /// Tag values that aren't strings are left out.
    @objc public static func metric(_ type: String, name: String, value: Double, unit: String?, tags: [String: Any]) {
        let t = tags.compactMapValues { $0 as? String }
        switch type {
        case "counter": PatchPilotMonitor.increment(name, by: value, tags: t)
        case "distribution": PatchPilotMonitor.distribution(name, value, unit: unit, tags: t)
        default: PatchPilotMonitor.gauge(name, value, unit: unit, tags: t)
        }
    }

    /// The bytes arrive as base64; false when they don't decode or the core didn't keep the file.
    @objc public static func addAttachment(_ name: String, base64: String, contentType: String) -> Bool {
        guard let data = Data(base64Encoded: base64) else { return false }
        return PatchPilotMonitor.addAttachment(name: name, data: data, contentType: contentType)
    }

    /// JavaScript numbers arrive as NSNumber; a boolean is kept as one.
    @objc public static func setExtra(_ key: String, value: Any?) {
        switch value {
        case let n as NSNumber where CFGetTypeID(n) == CFBooleanGetTypeID(): PatchPilotMonitor.setExtra(key, n.boolValue)
        case let n as NSNumber: PatchPilotMonitor.setExtra(key, n.doubleValue)
        case let s as String: PatchPilotMonitor.setExtra(key, s)
        default: PatchPilotMonitor.setExtra(key, nil)
        }
    }

    @objc public static func addScreen(_ name: String) { PatchPilotMonitor.addScreen(name) }

    @objc public static func addTap(_ target: String?) { PatchPilotMonitor.addTap(target) }

    @objc public static func recordHttp(_ method: String, host: String?, path: String, status: Double, startMs: Double, durationMs: Double, failure: String?) {
        PatchPilotMonitor.recordHttp(method: method, host: host, path: path, status: status >= 0 ? Int(status) : nil,
                                     startMs: Int64(startMs), durationMs: Int64(durationMs), failure: failure)
    }

    /// Called synchronously on the JavaScript thread: with `fatal` the core writes the error and the crashed session before returning.
    @objc public static func captureException(_ exceptions: [[String: Any]], handled: Bool, mechanism: String, rawTrace: String?, fatal: Bool) {
        let list = exceptions.map { e in
            MonitorException(type: e["type"] as? String ?? "Error", message: e["message"] as? String, language: e["language"] as? String ?? "javascript",
                             frames: (e["frames"] as? [[String: Any]] ?? []).map { f in
                                 MonitorFrame(function: f["function"] as? String, file: f["file"] as? String,
                                              line: (f["line"] as? NSNumber)?.int64Value, column: (f["column"] as? NSNumber)?.int64Value,
                                              inApp: (f["inApp"] as? NSNumber)?.boolValue ?? false)
                             })
        }
        PatchPilotMonitor.captureException(list, handled: handled, mechanism: mechanism, rawTrace: rawTrace, fatal: fatal)
    }

    @objc public static func setUser(_ id: String?) { PatchPilotMonitor.setUser(id) }

    @objc public static func sendTestError() { PatchPilotMonitor.sendTestError() }

    @objc public static func flush() { PatchPilotMonitor.flush() }

    @objc public static func deleteData() { PatchPilotMonitor.deleteData() }

    @objc public static func setCapture(_ on: Bool) { on ? PatchPilotMonitor.startCapture() : PatchPilotMonitor.stopCapture() }
}

/// The JavaScript code this process runs: the OTA update ID (or nil) and the bundle's lowercase hex SHA-256.
enum BundleCode {
    /// The update the PatchPilot OTA SDK started, else the embedded `main.jsbundle`, else nil.
    ///
    /// A debug build loads from Metro, so it names no embedded bundle. The embedded digest is cached per binary
    /// (version, build and the bundle file's size and date), so only the first start of a binary reads the bundle.
    static func current() -> (updateId: String?, digest: String)? {
        if let u = otaUpdate(), let digest = u["bundleSha256"] { return (u["updateId"], digest) }
        #if DEBUG
        return nil
        #else
        guard let url = Bundle.main.url(forResource: "main", withExtension: "jsbundle") else { return nil }
        let info = Bundle.main.infoDictionary ?? [:]
        let a = (try? FileManager.default.attributesOfItem(atPath: url.path)) ?? [:]
        let key = "\(info["CFBundleShortVersionString"] ?? "")(\(info["CFBundleVersion"] ?? ""))-\(a[.size] ?? "")-\((a[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0)"
        let defaults = UserDefaults.standard
        if defaults.string(forKey: "dev.patchpilot.rn.monitor.binary") == key, let d = defaults.string(forKey: "dev.patchpilot.rn.monitor.bundleDigest") {
            return (nil, d)
        }
        guard let d = sha256Hex(url) else { return nil }
        defaults.set(key, forKey: "dev.patchpilot.rn.monitor.binary")
        defaults.set(d, forKey: "dev.patchpilot.rn.monitor.bundleDigest")
        return (nil, d)
        #endif
    }

    /// Through the Objective-C runtime, so apps without `@sohantalukder/patchpilot-react-native` link nothing extra.
    private static func otaUpdate() -> [String: String]? {
        let shared = NSSelectorFromString("shared"), launched = NSSelectorFromString("launchedUpdate")
        guard let cls = NSClassFromString("PatchPilot") as AnyObject?, cls.responds(to: shared),
              let ota = cls.perform(shared)?.takeUnretainedValue() as? NSObject, ota.responds(to: launched) else { return nil }
        return ota.perform(launched)?.takeUnretainedValue() as? [String: String]
    }

    static func sha256Hex(_ url: URL) -> String? {
        guard let file = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? file.close() }
        var hash = SHA256()
        while let chunk = try? file.read(upToCount: 64 * 1024), !chunk.isEmpty { hash.update(data: chunk) }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }
}
