import Foundation
import PatchPilotMonitor

/// Forwards the TurboModule to the PatchPilot Swift monitor core; redaction and limits happen there.
@objc(PatchPilotMonitorBridge)
public final class PatchPilotMonitorBridge: NSObject {
    @MainActor private static var started: Bool?

    /// Once per process: a reloaded React instance must not add the lifecycle observers again.
    @MainActor @objc public static func start(sendDebug: Bool, sdkVersion: String) -> Bool {
        if let s = started { return s }
        #if DEBUG
        let debugBuild = true
        #else
        let debugBuild = false
        #endif
        let s = PatchPilotMonitor.start(options: MonitorOptions(sendDebug: sendDebug, debugBuild: debugBuild, sdkName: "react-native", sdkVersion: sdkVersion))
        started = s
        return s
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

    @objc public static func addScreen(_ name: String) { PatchPilotMonitor.addScreen(name) }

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
}
