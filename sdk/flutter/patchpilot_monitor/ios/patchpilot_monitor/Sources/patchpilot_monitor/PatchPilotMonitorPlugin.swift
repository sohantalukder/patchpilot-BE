import Flutter
import PatchPilotMonitor

/// Forwards the Pigeon host API to the PatchPilot Swift monitor core; redaction, storage and sending happen there.
public final class PatchPilotMonitorPlugin: NSObject, FlutterPlugin, PatchPilotMonitorHostApi {
    public static func register(with registrar: FlutterPluginRegistrar) {
        PatchPilotMonitorHostApiSetup.setUp(binaryMessenger: registrar.messenger(), api: PatchPilotMonitorPlugin())
    }

    /// Pigeon calls this on the main thread, which the core's start needs. The core starts once per process.
    func start(sendDebug: Bool, debugBuild: Bool, sdkVersion: String, accessibilityContext: Bool, integrations: [String], runtime: [String: String]) throws -> Bool {
        MainActor.assumeIsolated {
            PatchPilotMonitor.start(options: MonitorOptions(sendDebug: sendDebug, debugBuild: debugBuild, sdkName: "flutter", sdkVersion: sdkVersion,
                                                            nativeScreenshots: false, nativeFrames: false, accessibilityContext: accessibilityContext,
                                                            integrations: integrations, runtime: runtime))
        }
    }

    func setConsent(consent: String) throws {
        if let c = Consent(rawValue: consent) { PatchPilotMonitor.setConsent(c) }
    }

    /// The codec reads Dart numbers and booleans as NSNumber, so they are unboxed to the types the core keeps.
    func log(severity: String, body: String, attributes: [String: Any?]) throws {
        guard let s = Severity(rawValue: severity) else { return }
        let pairs = attributes.compactMap { k, v -> (String, Any)? in
            guard let n = v as? NSNumber else { return v.map { (k, $0) } }
            if CFGetTypeID(n) == CFBooleanGetTypeID() { return (k, n.boolValue) }
            return CFNumberIsFloatType(n) ? (k, n.doubleValue) : (k, n.int64Value)
        }
        PatchPilotMonitor.log(s, body, attributes: pairs)
    }

    func addStep(body: String) throws { PatchPilotMonitor.addStep(body) }

    func addScreen(name: String) throws { PatchPilotMonitor.addScreen(name) }

    func addTap(target: String?) throws { PatchPilotMonitor.addTap(target) }

    func recordFrames(total: Int64, slow: Int64, frozen: Int64) throws { PatchPilotMonitor.recordFrames(total: total, slow: slow, frozen: frozen) }

    func captureMessage(message: String, level: String) throws { PatchPilotMonitor.captureMessage(message, level: level) }

    func setExtra(key: String, value: Any?) throws { PatchPilotMonitor.setExtra(key, value is Int64 ? Int(value as! Int64) : value) }

    func metric(type: String, name: String, value: Double, unit: String?, tags: [String: String]) throws {
        switch type {
        case "counter": PatchPilotMonitor.increment(name, by: value, tags: tags)
        case "distribution": PatchPilotMonitor.distribution(name, value, unit: unit, tags: tags)
        default: PatchPilotMonitor.gauge(name, value, unit: unit, tags: tags)
        }
    }

    func captureFeedback(message: String, name: String?, email: String?, errorId: String?) throws {
        PatchPilotMonitor.captureFeedback(message, name: name, email: email, errorId: errorId)
    }

    func lastErrorId() throws -> String? { PatchPilotMonitor.lastErrorId() }

    func replayActive() throws -> Bool { PatchPilotMonitor.replayActive() }

    func addReplayFrame(png: FlutterStandardTypedData) throws {
        if let frame = PatchPilotMonitor.screenshot(of: png.data, masks: [], maxSide: 480) { PatchPilotMonitor.addReplayFrame(frame) }
    }

    func addAttachment(name: String, bytes: FlutterStandardTypedData, contentType: String) throws -> Bool {
        PatchPilotMonitor.addAttachment(name: name, data: bytes.data, contentType: contentType)
    }

    func recordHttp(method: String, host: String?, path: String, status: Int64?, startMs: Int64, durationMs: Int64, failure: String?) throws {
        PatchPilotMonitor.recordHttp(method: method, host: host, path: path, status: status.map { Int($0) }, startMs: startMs, durationMs: durationMs, failure: failure)
    }

    func captureError(type: String, message: String, frames: [DartFrame], handled: Bool, mechanism: String, rawTrace: String?,
                      fatal: Bool, screenshot: ScreenshotMessage?, ring: [FrameMessage]?) throws {
        let monitorFrames = frames.map { MonitorFrame(function: $0.function, file: $0.file, line: $0.line, column: $0.column, inApp: $0.inApp) }
        let shot = screenshot.flatMap { s in
            PatchPilotMonitor.screenshot(of: s.png.data, masks: s.masks.map { MonitorMask(x: Int($0.x), y: Int($0.y), w: Int($0.w), h: Int($0.h), kind: $0.kind) })
        }
        PatchPilotMonitor.captureException([MonitorException(type: type, message: message, language: "dart", frames: monitorFrames)],
                                           handled: handled, mechanism: mechanism, rawTrace: rawTrace, fatal: fatal, screenshot: shot,
                                           frames: ring?.compactMap { f in
                                               PatchPilotMonitor.screenshot(of: f.png.data, masks: [], maxSide: 480).map { CapturedFrame(msBefore: f.msBefore, image: $0) }
                                           })
    }

    func setCapture(on: Bool) throws { on ? PatchPilotMonitor.startCapture() : PatchPilotMonitor.stopCapture() }

    func captureAllowed() throws -> Bool { PatchPilotMonitor.captureAllowed() }

    func framesAllowed() throws -> Bool { PatchPilotMonitor.framesAllowed() }

    func setUser(id: String?) throws { PatchPilotMonitor.setUser(id) }

    func setCode(dartBuildId: String) throws { PatchPilotMonitor.setCode(dartBuildId: dartBuildId) }

    func sendTestError() throws { PatchPilotMonitor.sendTestError() }

    func flush() throws { PatchPilotMonitor.flush() }

    func deleteData() throws { PatchPilotMonitor.deleteData() }
}
