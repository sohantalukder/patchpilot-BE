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
            integrations: ["appLifecycle", "deviceEvents"] + (options.nativeScreenshots ? ["screenshots", "frames"] : [])
        )
        guard start(env, options: options) else { return false }
        watchUIKitDevice { event($0, $1, $2, $3) }
        let center = NotificationCenter.default
        center.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in onForeground() }
        center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in onBackground() }
        return true
    }
}
#endif
