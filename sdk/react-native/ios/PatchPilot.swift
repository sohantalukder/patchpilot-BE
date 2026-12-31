import Foundation

/// The iOS entry point. The host's React Native factory delegate returns `PatchPilot.shared.bundleURL()` from
/// `bundleURL()` in release builds, falling back to the embedded `main.jsbundle` when it is nil.
@objc(PatchPilot)
public final class PatchPilot: NSObject {
    @objc public static let shared = PatchPilot()

    private static let embeddedResource = "PatchPilot.embedded"
    /// How long the app must keep running after JavaScript reports health before an update becomes current.
    private static let stabilityWindow: TimeInterval = 5

    let queue = DispatchQueue(label: "dev.patchpilot.engine")
    private var healthScheduled = false
    lazy var engine: Engine? = makeEngine()

    /// The verified bundle to start, or nil for the embedded one. Call it once, before React starts. Never throws.
    @objc public func bundleURL() -> URL? {
        let t0 = Date()
        let url = engine?.launchBundle()
        NSLog("PatchPilot: start: %@ chosen in %.0f ms", url == nil ? "embedded bundle" : "update", Date().timeIntervalSince(t0) * 1000)
        return url
    }

    /// The update this process started, as `updateId` and `bundleSha256` (its entry file, verified at launch), or nil
    /// for the embedded bundle. The monitor SDK reads it to name the code each session ran.
    @objc public func launchedUpdate() -> [String: String]? {
        guard let u = engine?.launched, let a = u.artifacts.first(where: { $0.path == u.entry }) else { return nil }
        return ["updateId": u.updateId, "bundleSha256": a.sha256]
    }

    private func makeEngine() -> Engine? {
        guard let url = Bundle.main.url(forResource: PatchPilot.embeddedResource, withExtension: "json") else {
            NSLog("PatchPilot: PatchPilot.embedded.json is not in the app bundle; updates are off. Run `patchpilot embed`.")
            return nil
        }
        do {
            let embedded = try Embedded.parse(Data(contentsOf: url))
            var base = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
                .appendingPathComponent("PatchPilot", isDirectory: true)
            try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            try base.setResourceValues(values)
            let os = ProcessInfo.processInfo.operatingSystemVersion
            return Engine(base: base, embedded: embedded, binaryVersion: PatchPilot.binaryVersion(), http: URLSessionHTTP(),
                          device: DeviceInfo(osVersion: "\(os.majorVersion).\(os.minorVersion)", sdkVersion: sdkVersion))
        } catch {
            NSLog("PatchPilot: PatchPilot.embedded.json is invalid (%@); updates are off.", String(describing: error))
            return nil
        }
    }

    /// The store build: version, build number and the executable's size and date, so any new binary counts as new.
    private static func binaryVersion() -> String {
        let info = Bundle.main.infoDictionary ?? [:]
        var exe = ""
        if let path = Bundle.main.executablePath, let a = try? FileManager.default.attributesOfItem(atPath: path) {
            exe = "\((a[.size] as? NSNumber)?.int64Value ?? 0)-\(Int64((a[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0))"
        }
        return "\(info["CFBundleShortVersionString"] ?? "")(\(info["CFBundleVersion"] ?? ""))-\(exe)"
    }

    @objc public func check(completion: @escaping ([String: Any]) -> Void) {
        guard let e = engine else { return completion(["status": "disabled", "updateId": NSNull(), "error": NSNull()]) }
        queue.async {
            let r = e.check()
            completion(["status": r.status, "updateId": r.updateId ?? NSNull(), "error": r.error ?? NSNull()])
        }
    }

    @objc public func status() -> [String: Any] {
        guard let e = engine else { return ["running": "embedded", "quarantined": [String](), "generation": 0, "lastError": "updates are off: no valid PatchPilot.embedded.json"] }
        return e.status().mapValues { $0 ?? NSNull() }
    }

    /// Turns events on or off for this installation; off deletes events not yet sent.
    @objc public func setTelemetry(_ on: Bool) {
        guard let e = engine else { return }
        queue.async { e.setTelemetry(on) }
    }

    /// JavaScript says the app works; if it keeps running through the stability window, the update becomes current.
    @objc public func markHealthy() {
        guard let e = engine else { return }
        queue.async {
            guard !self.healthScheduled else { return }
            self.healthScheduled = true
            self.queue.asyncAfter(deadline: .now() + PatchPilot.stabilityWindow) { e.promote() }
        }
    }
}
