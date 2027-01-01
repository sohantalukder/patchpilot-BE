import Foundation
#if canImport(UIKit)
import UIKit
#endif

/// App monitoring for iOS apps (ADR-0036, docs/spec/monitor-v1.md). Call `PatchPilotMonitor.start()` early in
/// `application(_:didFinishLaunchingWithOptions:)`. Every call before a successful start, or after the core disabled
/// itself, does nothing.
public enum PatchPilotMonitor {
    public static let version = "0.1.0"

    private static let lock = NSLock()
    nonisolated(unsafe) private static var core: Core?

    private static var current: Core? {
        lock.lock()
        defer { lock.unlock() }
        return core
    }

    /// Starts the core once. False when the embedded file is missing or invalid, when this is a debug build without
    /// `sendDebug`, or when the last three starts of this app version died during start-up.
    @discardableResult
    public static func start(_ env: MonitorEnvironment, options: MonitorOptions = MonitorOptions(), http: MonitorHTTP? = nil) -> Bool {
        lock.lock()
        if let c = core {
            lock.unlock()
            return c.active
        }
        guard let data = env.embeddedJSON, let embedded = Embedded.parse(data) else {
            lock.unlock()
            return false
        }
        let c = Core(env: env, embedded: embedded, options: options, http: http ?? URLSessionMonitorHTTP())
        core = c
        lock.unlock()
        c.start()
        return c.active
    }

    public static func setConsent(_ consent: Consent) { current?.setConsent(consent) }

    public static func log(_ severity: Severity, _ body: String, attributes: KeyValuePairs<String, Any> = [:]) {
        current?.log(severity, body, attributes.map { ($0.key, $0.value) })
    }

    /// For wrappers: attributes built at run time, which `KeyValuePairs` can't hold.
    public static func log(_ severity: Severity, _ body: String, attributes: [(String, Any)]) {
        current?.log(severity, body, attributes)
    }

    public static func addStep(_ body: String) { current?.addStep(body) }

    public static func addScreen(_ name: String) { current?.addScreen(name) }

    /// A tap on `target` (a label, never typed text): a `tap` step when the taps option is on, and a `ui.action` span.
    public static func addTap(_ target: String?) { current?.addTap(target) }

    /// A finished HTTP call for tracing (ADR-0045). `path` is the URL path; its query and fragment are removed.
    /// `status` is nil when no response came; `failure` is then "cancelled", "timeout" or another reason.
    public static func recordHttp(method: String, host: String?, path: String, status: Int?, startMs: Int64, durationMs: Int64, failure: String? = nil) {
        current?.recordHttp(method, host: host, path: path, status: status, failure: failure, startMs: startMs, durationMs: durationMs)
    }

    /// An orientation or device step from the platform glue (monitor-v1, "Error", steps).
    static func event(_ type: String, _ member: String, _ value: String, _ level: String?) { current?.addEvent(type, member, value, level: level) }

    /// A handled error.
    public static func captureError(_ error: Error) { current?.captureError(error) }

    /// Sends `message` at `level` (`debug`, `info`, `warning`, `error` or `fatal`) as an issue grouped by its text.
    public static func captureMessage(_ message: String, level: String = "info") { current?.captureMessage(message, level: level) }

    /// Attaches a file to the next error: text/plain, application/json, image/png or image/jpeg, at most 256 KiB, at most 3 files.
    /// Returns false when it was not kept. Reading it in the console needs the sensitive-data permission.
    @discardableResult
    public static func addAttachment(name: String, data: Data, contentType: String) -> Bool {
        current?.addAttachment(name, data, contentType) ?? false
    }

    /// Sends what the user wrote: `message`, and the `name` and `email` they chose to give. Pass `errorId`
    /// (`lastErrorId()` in a crash dialog) when it is about an error.
    public static func captureFeedback(_ message: String, name: String? = nil, email: String? = nil, errorId: String? = nil) {
        current?.captureFeedback(message, name: name, email: email, errorId: errorId)
    }

    /// The last error's ID, kept across a crash, for a feedback dialog about it.
    public static func lastErrorId() -> String? { current?.lastErrorId() }

    /// For wrappers: whether this session is being recorded for replay, so they send their frames (ADR-0056).
    public static func replayActive() -> Bool { current?.replayActive() ?? false }

    /// For wrappers: a masked frame for the session replay, from `screenshot(of:masks:maxSide:)`.
    public static func addReplayFrame(_ image: MonitorScreenshot) { current?.addReplayFrame(image) }

    /// Adds `value` (1 by default) to the counter `name`, e.g. `cart.items_added`.
    public static func increment(_ name: String, by value: Double = 1, tags: [String: String] = [:]) {
        current?.metric("counter", name, value, unit: nil, tags: tags)
    }

    /// Records one measured `value` of `name`, e.g. a duration in `ms`; Explore shows its percentiles.
    public static func distribution(_ name: String, _ value: Double, unit: String? = nil, tags: [String: String] = [:]) {
        current?.metric("distribution", name, value, unit: unit, tags: tags)
    }

    /// Records the current level of `name`, e.g. a cache size in `mb`; Explore shows its last value.
    public static func gauge(_ name: String, _ value: Double, unit: String? = nil, tags: [String: String] = [:]) {
        current?.metric("gauge", name, value, unit: unit, tags: tags)
    }

    /// Sets extra data sent with each error: text, a number or a boolean; nil removes the key. At most 20 keys.
    public static func setExtra(_ key: String, _ value: Any?) {
        let v: MJSON?
        switch value {
        case let s as String: v = .string(s)
        case let b as Bool: v = .bool(b)
        case let i as Int: v = .int(Int64(i))
        case let d as Double where d.isFinite: v = .double(d)
        default: v = nil
        }
        current?.setExtra(key, v)
    }

    /// For wrappers: an error already in protocol form. With `fatal` the error and a `crashed` session record are
    /// on disk when this returns.
    public static func captureException(_ exceptions: [MonitorException], handled: Bool, mechanism: String, rawTrace: String? = nil,
                                        fatal: Bool = false, screenshot: MonitorScreenshot? = nil, frames: [CapturedFrame]? = nil) {
        current?.captureException(Records.ErrorInput(exceptions: exceptions, handled: handled, mechanism: mechanism, rawTrace: rawTrace),
                                  fatal: fatal, screenshot: screenshot, frames: frames)
    }

    /// Allows a masked screenshot with each error from now on, within what the build, the console and consent
    /// allow (monitor-v1, "Screenshots"). Off at start. Show the user that the screen may be captured.
    public static func startCapture() { current?.setCapturing(true) }

    public static func stopCapture() { current?.setCapturing(false) }

    /// For wrappers that capture themselves: whether an error may carry a screenshot now.
    public static func captureAllowed() -> Bool { current?.screenshotAllowed() ?? false }

    /// For wrappers that keep their own frame ring: whether it may run now.
    public static func framesAllowed() -> Bool { current?.framesAllowed() ?? false }

    /// Errors carry this ID (stored hashed by the server) until it is set to nil.
    public static func setUser(_ id: String?) { current?.setUser(id) }

    /// Frames drawn since the last call while the current screen showed: all, slow and frozen (ADR-0050 §2).
    public static func recordFrames(total: Int64, slow: Int64, frozen: Int64) { current?.recordFrames(total, slow, frozen) }

    /// An app start from `startMs` (milliseconds since the epoch) lasting `durationMs`; `cold` for a new process.
    public static func recordAppStart(cold: Bool, startMs: Int64, durationMs: Int64) { current?.recordAppStart(cold: cold, startMs: startMs, durationMs: durationMs) }

    /// The code the current session runs: the OTA update and bundle digest (React Native) or the Dart build ID.
    public static func setCode(updateId: String? = nil, bundleDigest: String? = nil, dartBuildId: String? = nil) {
        current?.setCode(updateId: updateId, bundleDigest: bundleDigest, dartBuildId: dartBuildId)
    }

    /// A handled `PatchPilotTestError`, sent at once, for the console's setup checklist.
    public static func sendTestError() { current?.sendTestError() }

    /// Deletes everything held on the device at once and asks the server to delete this installation's logs, sessions
    /// and kept errors. Works in every consent and monitoring state. Once the server accepts, the device gets a new
    /// installation ID; records collected meanwhile wait for that.
    public static func deleteData() { current?.deleteData() }

    public static func flush() { current?.flush() }

    /// Platform glue: the app came to the foreground or went to the background.
    public static func onForeground() { current?.onForeground() }

    public static func onBackground() { current?.onBackground() }
}

#if canImport(UIKit) && !os(watchOS)
@MainActor private var unlockObserver: NSObjectProtocol?

extension PatchPilotMonitor {
    /// Starts from the main bundle's `PatchPilotMonitor.embedded.json`, keeping files in Application Support,
    /// excluded from backup and protected until first unlock, and following the app's foreground and background.
    /// Before the device's first unlock it waits for protected data, so nothing is read or written earlier.
    @MainActor
    @discardableResult
    public static func start(options: MonitorOptions = MonitorOptions()) -> Bool {
        let app = UIApplication.shared
        guard app.isProtectedDataAvailable else {
            unlockObserver = NotificationCenter.default.addObserver(forName: UIApplication.protectedDataDidBecomeAvailableNotification, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated {
                    if let o = unlockObserver { NotificationCenter.default.removeObserver(o) }
                    unlockObserver = nil
                    _ = start(options: options)
                }
            }
            return true
        }
        var dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("patchpilot-monitor")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                 attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? dir.setResourceValues(values)
        let info = Bundle.main.infoDictionary ?? [:]
        var uts = utsname()
        uname(&uts)
        let model = withUnsafeBytes(of: &uts.machine) { String(decoding: $0.prefix(while: { $0 != 0 }), as: UTF8.self) }
        let env = MonitorEnvironment(
            dir: dir,
            embeddedJSON: Bundle.main.url(forResource: "PatchPilotMonitor.embedded", withExtension: "json").flatMap { try? Data(contentsOf: $0) },
            appVersion: info["CFBundleShortVersionString"] as? String ?? "0",
            appBuild: info["CFBundleVersion"] as? String ?? "0",
            osVersion: UIDevice.current.systemVersion,
            device: ["manufacturer": "Apple", "model": model, "arch": "arm64"],
            debugBuild: options.debugBuild,
            foregroundAtStart: app.applicationState == .active,
            screenCapture: options.nativeScreenshots ? UIKitScreens() : nil,
            frameIntervalMs: options.nativeScreenshots ? 1_000 : 0,
            deviceDetails: uikitDevice(),
            contexts: { uikitContexts($0) },
            state: { uikitState() },
            integrations: ["appLifecycle", "deviceEvents", "appStart", "metricKit"] + (options.nativeScreenshots ? ["screenshots", "frames"] : [])
                + (options.nativeFrames ? ["displayLink"] : [])
        )
        guard start(env, options: options) else { return false }
        UIKitVitals.shared.start(countFrames: options.nativeFrames)
        if #available(iOS 14.0, *) { MetricKitExits.shared.start { current?.takeOSReports($0, appBinaries: $1) } }
        watchUIKitDevice { event($0, $1, $2, $3) }
        let center = NotificationCenter.default
        center.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in onForeground() }
        center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in onBackground() }
        return true
    }
}
#endif
