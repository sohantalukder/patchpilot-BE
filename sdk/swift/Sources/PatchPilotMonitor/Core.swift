import Foundation

/// A context, state or device value the platform glue reports (monitor-v1, "Contexts").
public enum MonitorValue: Sendable, Equatable {
    case text(String), integer(Int64), number(Double), flag(Bool)

    var json: MJSON {
        switch self {
        case .text(let s): return .string(s)
        case .integer(let n): return .int(n)
        case .number(let d): return .double(d)
        case .flag(let b): return .bool(b)
        }
    }
}

/// What the platform glue knows about the app and device.
public struct MonitorEnvironment: Sendable {
    public var dir: URL
    public var embeddedJSON: Data?
    public var appVersion: String, appBuild: String, osVersion: String
    public var device: [String: String]
    public var debugBuild: Bool
    public var foregroundAtStart: Bool
    /// Captures and masks the screen for an error's screenshot and frames; nil where the platform has none.
    public var screenCapture: ScreenCapture?
    /// How often the frame ring captures; 0 runs no timer (tests and wrappers that keep their own ring).
    public var frameIntervalMs: Int
    /// Device members that aren't text: screen size, processors, memory, simulator (monitor-v1, "records").
    public var deviceDetails: [String: MonitorValue]
    /// An error's context groups, read when one is captured; the argument says whether accessibility is allowed.
    public var contexts: @Sendable (Bool) -> [String: [String: MonitorValue]]
    /// More of an error's state, read when one is captured.
    public var state: @Sendable () -> [String: MonitorValue]
    /// What the platform glue turned on, for the batch's sdk.integrations.
    public var integrations: [String]

    public init(dir: URL, embeddedJSON: Data?, appVersion: String, appBuild: String, osVersion: String, device: [String: String] = [:],
                debugBuild: Bool = false, foregroundAtStart: Bool = false, screenCapture: ScreenCapture? = nil, frameIntervalMs: Int = 0,
                deviceDetails: [String: MonitorValue] = [:], contexts: @escaping @Sendable (Bool) -> [String: [String: MonitorValue]] = { _ in [:] },
                state: @escaping @Sendable () -> [String: MonitorValue] = { [:] }, integrations: [String] = []) {
        self.dir = dir; self.embeddedJSON = embeddedJSON; self.appVersion = appVersion; self.appBuild = appBuild
        self.osVersion = osVersion; self.device = device; self.debugBuild = debugBuild; self.foregroundAtStart = foregroundAtStart
        self.screenCapture = screenCapture; self.frameIntervalMs = frameIntervalMs
        self.deviceDetails = deviceDetails; self.contexts = contexts; self.state = state; self.integrations = integrations
    }
}

/// What the app chooses at start (monitor-v1, "API"). Wrappers set `sdkName` and `sdkVersion`. iOS can't tell a
/// debug build from inside a library, so the app passes `debugBuild` (`#if DEBUG`); wrappers pass it for you.
public struct MonitorOptions: Sendable {
    public var sendDebug: Bool, debugBuild: Bool
    public var sdkName: String, sdkVersion: String
    /// Native screen capture for screenshots. The Flutter wrapper turns it off and captures in Dart.
    public var nativeScreenshots: Bool
    /// Native frame counting for traces (ADR-0050 §2). The Flutter wrapper turns it off and counts in Dart.
    public var nativeFrames: Bool
    /// Send accessibility settings with errors (monitor-v1, "Contexts"). Off unless the app turns it on.
    public var accessibilityContext: Bool
    /// What the wrapper turned on, added to the core's own in sdk.integrations.
    public var integrations: [String]
    /// The wrapper's runtime context (Flutter, React Native), sent in place of the platform's.
    public var runtime: [String: String]

    public init(sendDebug: Bool = false, debugBuild: Bool = false, sdkName: String = "ios", sdkVersion: String = PatchPilotMonitor.version,
                nativeScreenshots: Bool = true, nativeFrames: Bool = true, accessibilityContext: Bool = false, integrations: [String] = [],
                runtime: [String: String] = [:]) {
        self.sendDebug = sendDebug; self.debugBuild = debugBuild; self.sdkName = sdkName; self.sdkVersion = sdkVersion
        self.nativeScreenshots = nativeScreenshots; self.nativeFrames = nativeFrames; self.accessibilityContext = accessibilityContext
        self.integrations = integrations; self.runtime = runtime
    }
}

/// The monitor core (monitor-v1, "Device SDK"), the same engine as the Kotlin core. State changes hold `lock`; file
/// writes and network calls run on `io`, one at a time. Only a fatal error writes on the caller's thread.
final class Core: @unchecked Sendable {
    private let env: MonitorEnvironment
    private let embedded: Embedded
    private let options: MonitorOptions
    private let http: MonitorHTTP
    private let clock: () -> Int64
    private let io = DispatchQueue(label: "dev.patchpilot.monitor")
    private let lock = NSRecursiveLock()
    private let store: Store
    private var state: [String: MJSON]
    private let startedAt: Int64
    private var disabled = false
    private var session: [String: MJSON] = [:]
    private var sessionStarted = false
    private var backgroundAt: Int64?
    private var steps: [String] = []
    private var pendingTimeline: [String] = []
    private var timelineLines = 0
    private var user: String?
    private var extra: [(String, MJSON)] = []
    private var files: [(name: String, data: Data, contentType: String)] = []
    private var screen: String?
    private lazy var tracer = Tracer(
        sampleRate: { [unowned self] in
            let t = answer()?["capture"]?["traces"]
            if case .double(let d) = t { return d }
            return Double(t?.int ?? 0)
        },
        random: { Double.random(in: 0..<1) },
        newId: Tracer.hexId
    )
    private var failures = 0
    private var sinceSend = 0
    /// Bumped by `deleteData()`; a write queued on `io` before it is skipped.
    private var epoch = 0
    /// The host app allowed screenshots for this process (monitor-v1, "Screenshots").
    private var capturing = false
    private lazy var ring = FrameRing(clock: clock)
    private var frameTimer: DispatchSourceTimer?

    init(env: MonitorEnvironment, embedded: Embedded, options: MonitorOptions, http: MonitorHTTP,
         clock: @escaping () -> Int64 = { Int64(Date().timeIntervalSince1970 * 1000) }) {
        self.env = env; self.embedded = embedded; self.options = options; self.http = http; self.clock = clock
        try? FileManager.default.createDirectory(at: env.dir, withIntermediateDirectories: true)
        store = Store(dir: env.dir)
        state = store.readJSON("state.json") ?? [:]
        startedAt = clock()
    }

    private func locked<T>(_ f: () -> T) -> T {
        lock.lock()
        defer { lock.unlock() }
        return f()
    }

    var active: Bool { locked { !disabled } }

    // MARK: start

    func start() {
        if env.frameIntervalMs > 0, env.screenCapture != nil {
            let t = DispatchSource.makeTimerSource(queue: DispatchQueue(label: "dev.patchpilot.monitor.frames"))
            t.schedule(deadline: .now() + .milliseconds(env.frameIntervalMs), repeating: .milliseconds(env.frameIntervalMs))
            t.setEventHandler { [weak self] in self?.tickFrame() }
            t.resume()
            frameTimer = t
        }
        let go: Bool = locked {
            if state["installationId"]?.string == nil { state["installationId"] = .string(Store.installationId()) }
            let version = "\(env.appVersion) (\(env.appBuild))"
            let count = state["startupVersion"]?.string == version ? (state["startupCount"]?.int ?? 0) : 0
            if count >= 3 || (options.debugBuild && !options.sendDebug) {
                disabled = true
                return false
            }
            state["startupVersion"] = .string(version)
            state["startupCount"] = .int(count + 1)
            saveState()
            if monitoring() == "off" { wipe() }
            newSession()
            steps = Array(store.readTimeline().suffix(Records.maxSteps))
            timelineLines = steps.count
            store.rewriteTimeline(steps)
            return true
        }
        guard go else {
            io.async { _ = self.sendDelete() }
            return
        }
        if env.foregroundAtStart { onForeground() }
        let wait: Int64 = locked {
            state["startupCount"] = .int(0)
            saveState()
            return state["pendingCrash"] == .bool(true) ? (answer()?["launchCrashWaitMs"]?.int ?? 0) : 0
        }
        let done = DispatchSemaphore(value: 0)
        io.async {
            if self.sendDelete() {
                self.refreshConfig(force: false)
                self.send()
            }
            done.signal()
        }
        if wait > 0 { _ = done.wait(timeout: .now() + .milliseconds(Int(wait))) }
    }

    private func newSession() {
        var code: [String: MJSON] = ["appVersion": .string(Text.clean(env.appVersion, 64)), "appBuild": .string(Text.clean(env.appBuild, 64))]
        if options.debugBuild { code["debug"] = .bool(true) }
        // The code can't change within a process, so a later session names what the first one did.
        if let prev = session["code"]?.object {
            for k in ["updateId", "bundleDigest", "dartBuildId"] { if let v = prev[k] { code[k] = v } }
        }
        session = ["id": .string(Store.uuid7(clock())), "startedAt": .int(clock()), "foreground": .bool(false),
                   "channel": .string(embedded.channel), "code": .object(code)]
        sessionStarted = false
        store.writeJSON("session.json", session)
        state["recentSessions"] = .array(Array(((state["recentSessions"]?.array ?? []) + [.object(session)]).suffix(10)))
        saveState()
    }

    /// Records the crashes and hangs of past processes that MetricKit reported (ADR-0054 §1, §2): each under the
    /// newest recent session that started before the payload's end, else the current one. A crash also ends that
    /// session as `crashed`, unless a wrapper already recorded a fatal error for it.
    func takeOSReports(_ payload: Data, appBinaries: Set<String>) {
        let now = clock()
        let reports = MetricKitReports.reports(payload, appBinaries: appBinaries, now: now)
        guard !reports.isEmpty else { return }
        let took: Bool = locked {
            guard collecting() else { return false }
            let recent = (state["recentSessions"]?.array ?? []).compactMap(\.object)
            let fatal = Set((state["fatalSessions"]?.array ?? []).compactMap(\.string))
            for rep in reports {
                let owner = recent.last { ($0["startedAt"]?.int ?? .max) <= rep.time } ?? session
                if rep.mechanism == "osCrash", let id = owner["id"]?.string, fatal.contains(id) { continue }
                var r = rep.record
                let time = max(rep.time, owner["startedAt"]?.int ?? rep.time)
                r["id"] = .string(Store.uuid7(time))
                r["time"] = .int(time)
                write(.object(r), ["session": .object(owner), "record": .object(r)])
                if rep.mechanism == "osCrash" {
                    let end = Records.session(Store.uuid7(time), time, "crashed", time - (owner["startedAt"]?.int ?? time))
                    write(end, ["session": .object(owner), "record": end])
                }
            }
            return true
        }
        if took { io.async { self.send() } }
    }

    // MARK: state

    private func saveState() { store.writeJSON("state.json", state) }

    private func answer() -> [String: MJSON]? {
        guard let a = state["config"]?.object, (a["expiresAt"]?.int ?? 0) > clock() else { return nil }
        return a
    }

    /// The saved answer's state while it is valid; with none, on (monitor-v1, "config").
    private func monitoring() -> String { answer()?["monitoring"]?.string ?? "on" }

    private func consent() -> Consent { state["consent"]?.string.flatMap(Consent.init(rawValue:)) ?? .pending }

    private func collecting() -> Bool { !disabled && monitoring() == "on" && consent() != .refused }

    private func wipe() {
        store.clearQueue()
        store.clearAttachments()
        files.removeAll()
        ring.clear()
        store.clearTimeline()
        steps = []
        pendingTimeline = []
        state["pendingCrash"] = nil
        saveState()
    }

    private func drop(_ reason: String, _ n: Int) {
        guard n > 0 else { return }
        var d = state["dropped"]?.object ?? [:]
        d[reason] = .int((d[reason]?.int ?? 0) + Int64(n))
        state["dropped"] = .object(d)
        saveState()
    }

    // MARK: public calls

    func setConsent(_ c: Consent) {
        let ok: Bool = locked {
            guard !disabled else { return false }
            state["consent"] = .string(c.rawValue)
            if c == .refused {
                drop("consentRefused", store.clearQueue())
                store.clearAttachments()
                files.removeAll()
                ring.clear()
                state["pendingCrash"] = nil
            }
            saveState()
            return true
        }
        if ok && c == .granted { io.async { self.send() } }
    }

    private var lastError: String?

    /// The last error's ID in this process, else the fatal one saved before the last crash; for a feedback dialog (ADR-0057).
    func lastErrorId() -> String? { locked { lastError ?? state["lastErrorId"]?.string } }

    /// A `feedback` record: what the user wrote, the name and email they chose to give, and the error it is about.
    func captureFeedback(_ message: String, name: String?, email: String?, errorId: String?) {
        let now = clock()
        guard let r = Records.feedback(Store.uuid7(now), now, message: message, name: name, email: email, errorId: errorId) else { return }
        enqueue(r)
        flush()
    }

    /// How many metric records a core sends a minute (ADR-0053 §2).
    static let maxMetricsPerMinute = 120
    private var metricMinute: Int64 = 0
    private var metricsThisMinute = 0
    private var metricsDropped = 0

    /// A custom metric (ADR-0053): `counter`, `distribution` or `gauge`. At most `maxMetricsPerMinute` a minute; the rest
    /// are counted as `dropped.rateLimited` when the next minute starts.
    func metric(_ type: String, _ name: String, _ value: Double, unit: String?, tags: [String: String]) {
        let now = clock()
        guard let r = Records.metric(Store.uuid7(now), now, type: type, name: name, value: value, unit: unit, tags: tags) else { return }
        let allowed: Bool = locked {
            guard collecting() else { return false }
            if now / 60_000 != metricMinute {
                drop("rateLimited", metricsDropped)
                metricMinute = now / 60_000
                metricsThisMinute = 0
                metricsDropped = 0
            }
            metricsThisMinute += 1
            if metricsThisMinute > Core.maxMetricsPerMinute {
                metricsDropped += 1
                return false
            }
            return true
        }
        if allowed { enqueue(r) }
    }

    func log(_ severity: Severity, _ body: String, _ attributes: [(String, Any)]) {
        let now = clock()
        guard var r = Records.log(Store.uuid7(now), now, severity, body, attributes) else { return }
        if let t = locked({ tracer.current(now) }), case .object(var o) = r {
            o["trace"] = t
            r = .object(o)
        }
        addStep(Records.step(now, "log", ["severity": severity.rawValue, "body": body, "level": severity.rawValue]))
        enqueue(r)
    }

    func addStep(_ body: String) { addStep(Records.step(clock(), "step", ["body": body])) }

    func addScreen(_ name: String) {
        let now = clock()
        let (from, done): (String?, [MJSON]) = locked {
            defer { screen = Text.clean(name, 128) }
            return (screen, tracer.screen(name, now))
        }
        addStep(Records.step(now, "screen", ["name": name, "from": from ?? ""]))
        done.forEach(enqueue)
    }

    /// A tap on `target`: a `tap` step when the taps option allows it, and a `ui.action` span in the current trace.
    func addTap(_ target: String?) {
        let now = clock()
        let (taps, done): (Bool, [MJSON]) = locked {
            let allowed = answer()?["capture"]?["taps"] == .bool(true)
            return (allowed, tracer.tap(allowed ? target : nil, now))
        }
        if taps, let target { addStep(Records.step(now, "tap", ["target": target])) }
        done.forEach(enqueue)
    }

    /// A finished HTTP call, as an `http.client` span in the current trace when it is sampled.
    func recordHttp(_ method: String, host: String?, path: String, status: Int?, failure: String?, startMs: Int64, durationMs: Int64) {
        guard let span = locked({ tracer.http(method, host: host, path: path, status: status, failure: failure, start: startMs, durationMs: durationMs) }) else { return }
        enqueue(span)
    }

    /// Frames drawn while the current screen showed, as the platform or a wrapper counted them (ADR-0050 §2).
    func recordFrames(_ total: Int64, _ slow: Int64, _ frozen: Int64) { locked { tracer.frames(total, slow, frozen) } }

    /// An app start from `startMs` lasting `durationMs`: cold for a new process, else warm (ADR-0050 §1).
    func recordAppStart(cold: Bool, startMs: Int64, durationMs: Int64) {
        locked { tracer.appStart(cold ? "app.start.cold" : "app.start.warm", startMs, durationMs) }.forEach(enqueue)
    }

    /// A step the platform glue saw: an `orientation` or `device` change (monitor-v1, "Error", steps).
    func addEvent(_ type: String, _ member: String, _ value: String, level: String? = nil) {
        addStep(Records.step(clock(), type, [member: value, "level": level ?? ""]))
    }

    func setUser(_ id: String?) { locked { user = id } }

    func setCode(updateId: String?, bundleDigest: String?, dartBuildId: String?) {
        locked {
            guard !disabled, var code = session["code"]?.object else { return }
            code["updateId"] = updateId.map { .string(Text.clean($0, 64)) }
            let digest = bundleDigest?.lowercased()
            code["bundleDigest"] = digest.flatMap { $0.range(of: "^[0-9a-f]{64}$", options: .regularExpression) != nil ? .string($0) : nil }
            code["dartBuildId"] = dartBuildId.map { .string(Text.clean($0, 64)) }
            session["code"] = .object(code)
            store.writeJSON("session.json", session)
        }
    }

    func captureError(_ error: Error) {
        let type = String(reflecting: Swift.type(of: error))
        let message = (error as? LocalizedError)?.errorDescription ?? String(describing: error)
        capture(Records.ErrorInput(exceptions: [MonitorException(type: type, message: message, language: "native")], handled: true, mechanism: "captured"), fatal: false)
    }

    /// A message at `level` (mechanism `message`, since S6): an issue grouped by its text, with the caller's stack.
    func captureMessage(_ message: String, level: String) {
        let frames = Thread.callStackReturnAddresses.prefix(50).map { MonitorFrame(address: String(format: "0x%llx", $0.uint64Value)) }
        capture(Records.ErrorInput(exceptions: [MonitorException(type: "Message", message: message, language: "native", frames: Array(frames))],
                                   handled: true, mechanism: "message", level: Records.levels.contains(level) ? level : "info"), fatal: false)
    }

    /// Sets `key` to `value` in the extra data sent with each error; nil removes it. At most 20 keys of 1 to 64 bytes.
    func setExtra(_ key: String, _ value: MJSON?) {
        locked {
            extra.removeAll { $0.0 == key }
            guard let value, (1...64).contains(key.utf8.count), extra.count < Records.maxExtra else { return }
            switch value {
            case .string, .bool, .int, .double: extra.append((key, value))
            default: break
            }
        }
    }

    /// Attaches a file to the next error (monitor-v1 "Error", `attachments`): at most 3, each text/plain, application/json, image/png
    /// or image/jpeg of 1 byte to 256 KiB, the name 1 to 128 bytes. Returns false when the file was not kept.
    func addAttachment(_ name: String, _ data: Data, _ contentType: String) -> Bool {
        let n = Text.clean(name, 128)
        return locked {
            guard !disabled, !n.isEmpty, Core.fileTypes.contains(contentType), (1...Core.maxFileBytes).contains(data.count), files.count < 3 else { return false }
            files.append((n, data, contentType))
            return true
        }
    }

    static let fileTypes: Set<String> = ["text/plain", "application/json", "image/png", "image/jpeg"]
    static let maxFileBytes = 256 * 1024

    func captureException(_ input: Records.ErrorInput, fatal: Bool, screenshot: MonitorScreenshot? = nil, frames: [CapturedFrame]? = nil) {
        capture(input, fatal: fatal, given: screenshot, givenFrames: frames)
    }

    func setCapturing(_ on: Bool) {
        locked { capturing = on }
        if !on { ring.clear() }
    }

    /// Whether the frame ring may run now: as for a screenshot, with the video option, and in the foreground.
    func framesAllowed() -> Bool {
        locked {
            capturing && collecting() && consent() == .granted && sessionStarted && backgroundAt == nil
                && answer()?["capture"]?["video"] == .bool(true)
        }
    }

    /// One tick of the frame ring: a masked frame when frames are allowed. The timer and tests call it.
    func tickFrame() {
        guard framesAllowed(), let f = env.screenCapture?.capture(maxSide: FrameRing.maxSide) else { return }
        ring.add(f)
        addReplayFrame(f)
    }

    /// How many segments one session's replay sends: 30 minutes.
    static let maxReplaySegments = 60
    private var replayDecided = false
    private var replaying = false
    private var replaySegment = 0
    private var replayFrames: [(Int64, MonitorScreenshot)] = []

    /// Whether this session is being recorded for replay (ADR-0056 §2): frames are allowed, the session was drawn under
    /// the console's rate the first time it was asked, and it hasn't sent `maxReplaySegments` segments yet.
    func replayActive() -> Bool {
        guard framesAllowed() else { return false }
        return locked {
            if !replayDecided {
                replayDecided = true
                let rate: Double
                if case .double(let d) = answer()?["capture"]?["replays"] { rate = d } else { rate = 0 }
                replaying = rate > 0 && Double.random(in: 0..<1) < rate
            }
            return replaying && replaySegment < Core.maxReplaySegments
        }
    }

    /// A masked frame for the replay; every 30 seconds or 30 frames the segment is sent. Wrappers call it with their frames.
    func addReplayFrame(_ image: MonitorScreenshot) {
        guard replayActive() else { return }
        let full: Bool = locked {
            if replayFrames.last?.1.jpeg != image.jpeg { replayFrames.append((clock(), image)) }
            return replayFrames.count >= FrameRing.max || clock() - (replayFrames.first?.0 ?? clock()) >= FrameRing.windowMs
        }
        if full { flushReplay() }
    }

    /// Sends the frames since the last segment as a `replay` record, its bundle following like an error's frames.
    private func flushReplay() {
        let job: (MJSON, [String: MJSON], String, Data, Int)? = locked {
            guard !replayFrames.isEmpty, collecting() else { return nil }
            let now = clock()
            let frames = replayFrames.map { CapturedFrame(msBefore: now - $0.0, image: $0.1) }
            replayFrames = []
            let id = Store.uuid7(now)
            guard let member = FrameRing.member(id, frames) else { return nil }
            var r = Records.common(Store.uuid7(now), "replay", now)
            r["segment"] = .int(Int64(replaySegment))
            r["frames"] = member.0
            replaySegment += 1
            return (.object(r), ["session": .object(session), "record": .object(r)], id, member.1, epoch)
        }
        guard let (r, entry, id, bundle, e) = job else { return }
        io.async {
            self.locked {
                guard e == self.epoch else { return }
                self.write(r, entry)
                self.store.addAttachment(time: r["time"]?.int ?? 0, id: id, recordId: r["id"]?.string ?? "", data: bundle, ext: "replay")
            }
        }
    }

    /// Whether an error may carry a screenshot now: the build, the saved answer, consent and the app all allow it.
    func screenshotAllowed() -> Bool {
        locked { capturing && collecting() && consent() == .granted && answer()?["capture"]?["screenshot"] == .bool(true) }
    }

    func sendTestError() {
        let frames = Thread.callStackReturnAddresses.prefix(50).map { MonitorFrame(address: String(format: "0x%llx", $0.uint64Value)) }
        capture(Records.ErrorInput(
            exceptions: [MonitorException(type: "PatchPilotTestError", message: "Test error from the PatchPilot monitor SDK", language: "native", frames: Array(frames))],
            handled: true, mechanism: "captured", fingerprint: ["patchpilot-test-error"]), fatal: false)
    }

    /// Deletes the queue, timeline and session at once and asks the server to delete this installation's data, before
    /// any record is sent. Allowed in every consent and monitoring state; consent is kept.
    func deleteData() {
        locked {
            epoch += 1
            wipe()
            store.delete("session.json")
            state["dropped"] = nil
            if state["deletePending"] == nil {
                state["deletePending"] = .object(["installationId": state["installationId"] ?? .null, "token": token()])
            }
            saveState()
            if !disabled {
                let foreground = sessionStarted && backgroundAt == nil
                newSession()
                if foreground { beginSession() }
            }
        }
        io.async { self.send() }
    }

    func flush() {
        locked { flushTimeline() }
        io.async { self.send() }
    }

    // MARK: lifecycle

    func onForeground() {
        let ok: Bool = locked {
            guard !disabled else { return false }
            let now = clock()
            let bg = backgroundAt
            backgroundAt = nil
            if sessionStarted, let bg, now - bg > 30_000 {
                record(Records.session(Store.uuid7(now), now, "ok", bg - (session["startedAt"]?.int ?? now)))
                newSession()
            }
            if !sessionStarted { beginSession() }
            return true
        }
        guard ok else { return }
        addStep(Records.step(clock(), "lifecycle", ["event": "foreground"]))
        let done: [MJSON] = locked { screen.map { tracer.screen($0, clock()) } ?? [] }
        done.forEach(enqueue)
    }

    /// Marks the current session as reaching the foreground and records `started`. Holds `lock`.
    private func beginSession() {
        replayDecided = false
        replaying = false
        replaySegment = 0
        replayFrames = []
        sessionStarted = true
        session["foreground"] = .bool(true)
        store.writeJSON("session.json", session)
        let now = clock()
        record(Records.session(Store.uuid7(now), now, "started", nil))
    }

    func onBackground() {
        let done: [MJSON]? = locked {
            guard !disabled else { return nil }
            backgroundAt = clock()
            return tracer.end()
        }
        guard let done else { return }
        done.forEach(enqueue)
        ring.clear()
        flushReplay()
        addStep(Records.step(clock(), "lifecycle", ["event": "background"]))
        flush()
    }

    // MARK: records

    private func addStep(_ step: MJSON) {
        locked {
            guard collecting() else { return }
            let json = step.text
            steps.append(json)
            if steps.count > Records.maxSteps { steps.removeFirst(steps.count - Records.maxSteps) }
            pendingTimeline.append(json)
            if pendingTimeline.count >= 10 { flushTimeline() }
        }
    }

    private func flushTimeline() {
        guard !pendingTimeline.isEmpty else { return }
        let lines = pendingTimeline
        pendingTimeline = []
        timelineLines += lines.count
        let e = epoch
        if timelineLines > 2 * Records.maxSteps {
            let keep = steps
            timelineLines = keep.count
            io.async { self.locked { if e == self.epoch { self.store.rewriteTimeline(keep) } } }
        } else {
            io.async { self.locked { if e == self.epoch { self.store.appendTimeline(lines) } } }
        }
    }

    private func enqueue(_ r: MJSON) {
        let (entry, e): ([String: MJSON]?, Int) = locked { (collecting() ? ["session": .object(session), "record": r] : nil, epoch) }
        guard let entry else { return }
        io.async {
            let count: Int = self.locked {
                guard e == self.epoch else { return 0 }
                self.write(r, entry)
                self.sinceSend += 1
                return self.sinceSend
            }
            if count >= 30 { self.send() }
        }
    }

    /// Writes a record for the current session now; the caller holds `lock`.
    private func record(_ r: MJSON) {
        guard collecting() else { return }
        write(r, ["session": .object(session), "record": r])
    }

    private func write(_ r: MJSON, _ entry: [String: MJSON]) {
        drop("queueFull", store.enqueue(time: r["time"]?.int ?? 0, id: r["id"]?.string ?? "", kind: r["kind"]?.string ?? "", entry: entry))
    }

    private func capture(_ input: Records.ErrorInput, fatal: Bool, given: MonitorScreenshot? = nil, givenFrames: [CapturedFrame]? = nil) {
        // Outside the lock: native capture waits for the main thread.
        let allowed = screenshotAllowed()
        let shot = allowed ? (given ?? env.screenCapture?.capture(maxSide: Screenshots.maxSide)) : nil
        let views = allowed ? (env.screenCapture as? ViewHierarchySource)?.viewHierarchy() : nil
        let frames: [CapturedFrame]
        if framesAllowed() {
            frames = givenFrames ?? ring.take()
        } else {
            frames = []
            ring.clear()
        }
        var contexts = env.contexts(options.accessibilityContext).mapValues { $0.mapValues { $0.json } }
        if !options.accessibilityContext { contexts["accessibility"] = nil }
        if !options.runtime.isEmpty { contexts["runtime"] = options.runtime.mapValues { .string($0) } }
        let platformState = env.state()
        locked {
            guard collecting() else { return }
            let now = clock()
            let stepValues = steps.compactMap { try? MJSON.parse($0) }
            var st = platformState.mapValues { $0.json }
            st["foreground"] = .bool(sessionStarted && backgroundAt == nil)
            st["uptimeMs"] = .int(now - startedAt)
            let id = Store.uuid7(now)
            lastError = id
            var r = Records.error(id, now, input, steps: stepValues, state: st, user: user, screen: screen,
                                  launchCrash: now - startedAt < 5_000, contexts: contexts, extra: extra, viewHierarchy: views)
            if let t = tracer.current(now), case .object(var o) = r {
                o["trace"] = t
                r = .object(o)
            }
            let shotId = Store.uuid7(now)
            let member = shot.flatMap { Screenshots.member(shotId, $0) }
            if let member, case .object(var o) = r {
                o["screenshot"] = member
                r = .object(o)
            }
            let framesId = Store.uuid7(now)
            let bundle = FrameRing.member(framesId, frames)
            if let bundle, case .object(var o) = r {
                o["frames"] = bundle.0
                r = .object(o)
            }
            let sent = files.map { (id: Store.uuid7(now), file: $0) }
            files.removeAll()
            if !sent.isEmpty, case .object(var o) = r {
                o["attachments"] = .array(sent.map {
                    .object(["id": .string($0.id), "name": .string($0.file.name), "contentType": .string($0.file.contentType), "size": .int(Int64($0.file.data.count))])
                })
                r = .object(o)
            }
            let attach = {
                if member != nil, let shot { self.store.addAttachment(time: now, id: shotId, recordId: id, data: shot.jpeg) }
                if let bundle { self.store.addAttachment(time: now, id: framesId, recordId: id, data: bundle.1, ext: "frames") }
                for s in sent { self.store.addAttachment(time: now, id: s.id, recordId: id, data: s.file.data, ext: "file") }
            }
            if fatal {
                record(r)
                attach()
                record(Records.session(Store.uuid7(now), now, "crashed", now - (session["startedAt"]?.int ?? now)))
                state["pendingCrash"] = .bool(true)
                state["lastErrorId"] = .string(id)
                if let id = session["id"] {
                    state["fatalSessions"] = .array(Array(((state["fatalSessions"]?.array ?? []) + [id]).suffix(10)))
                }
                saveState()
                store.appendTimeline(pendingTimeline)
                pendingTimeline = []
                return
            }
            flushTimeline()
            let entry: [String: MJSON] = ["session": .object(session), "record": r]
            let e = epoch
            io.async {
                self.locked {
                    if e == self.epoch {
                        self.write(r, entry)
                        attach()
                    }
                }
                self.send()
            }
        }
    }

    // MARK: network (on io only)

    /// The batch's sdk.integrations: the core's own, the platform glue's and the wrapper's, at most 32.
    private var integrations: [String] {
        var seen = Set<String>()
        return (["uncaughtExceptions", "sessions", "timeline"] + env.integrations + options.integrations)
            .filter { $0.range(of: "^[A-Za-z][A-Za-z0-9]{0,39}$", options: .regularExpression) != nil && seen.insert($0).inserted }
            .prefix(32).map { $0 }
    }

    private func base() -> [String: MJSON] {
        ["protocol": .int(1), "organizationId": .string(embedded.organizationId), "appId": .string(embedded.appId),
         "platform": .string(embedded.platform), "installationId": state["installationId"] ?? .null,
         "sdk": .object(["name": .string(options.sdkName), "version": .string(options.sdkVersion), "integrations": .array(integrations.map { .string($0) })])]
    }

    private func token() -> MJSON { state["config"]?["token"] ?? .null }

    /// Calls config when the saved answer is missing or over an hour old, or when forced. Unforced, it waits while a
    /// delete is pending; forced, it runs even on a disabled core, for the delete's token.
    private func refreshConfig(force: Bool) {
        let body: [String: MJSON]? = locked {
            if !force && (disabled || state["deletePending"] != nil) { return nil }
            let fetched = state["configFetchedAt"]?.int ?? 0
            if !force && answer() != nil && clock() - fetched < 3_600_000 { return nil }
            var b = base()
            b["appVersion"] = .string(Text.clean(env.appVersion, 64))
            b["appBuild"] = .string(Text.clean(env.appBuild, 64))
            b["osVersion"] = .string(Text.clean(env.osVersion, 64))
            b["token"] = token()
            return b
        }
        guard let body, let a = try? http.post(embedded.ingestUrl + "/v1/monitor/config", body: MJSON.object(body).data),
              a.status == 200, let parsed = parseConfig(a.body) else { return }
        locked {
            state["config"] = .object(parsed)
            state["configFetchedAt"] = .int(clock())
            saveState()
            apply()
        }
    }

    /// A config answer in saved form, or nil when it is malformed; a malformed answer changes nothing.
    private func parseConfig(_ data: Data) -> [String: MJSON]? {
        guard let o = (try? MJSON.parse(data))?.object, let m = o["monitoring"]?.string, ["on", "paused", "off"].contains(m),
              let capture = o["capture"]?.object, let expires = o["expiresAt"]?.int, o["protocols"]?.array?.contains(.int(1)) == true
        else { return nil }
        var cap: [String: MJSON] = [:]
        for k in ["screenshot", "video", "taps"] { cap[k] = .bool(capture[k] == .bool(true) && embedded.capture[k] == true) }
        var traces = 0.0
        if case .double(let d) = capture["traces"] { traces = d } else if let n = capture["traces"]?.int { traces = Double(n) }
        cap["traces"] = .double(min(max(traces, 0), 1))
        var replays = 0.0
        if case .double(let d) = capture["replays"] { replays = d } else if let n = capture["replays"]?.int { replays = Double(n) }
        cap["replays"] = .double(min(max(replays, 0), 1))
        return ["monitoring": .string(m), "capture": .object(cap),
                "launchCrashWaitMs": .int(min(max(o["launchCrashWaitMs"]?.int ?? 0, 0), 2_000)),
                "token": o["token"]?.string.map { .string($0) } ?? .null,
                "expiresAt": .int(min(expires, clock() + 7 * 86_400_000))]
    }

    /// Off deletes everything held. Holds `lock`.
    private func apply() {
        if monitoring() == "off" { wipe() }
    }

    private func canSend() -> Bool {
        !disabled && monitoring() == "on" && consent() == .granted && clock() >= (state["notBefore"]?.int ?? 0)
    }

    private struct Batch { let body: Data, names: [String], dropped: [String: Int64] }

    /// Sends a pending delete (monitor-v1, "delete"); true when none is left, so records may follow. Without a token,
    /// or after a 401, it calls config for the old installation first, then tries once more.
    private func sendDelete() -> Bool {
        for attempt in 0..<2 {
            let next: [String: MJSON]?? = locked {
                guard let p = state["deletePending"]?.object else { return .some(nil) }
                return clock() < (state["notBefore"]?.int ?? 0) ? nil : .some(p)
            }
            guard let next else { return false }
            guard var pending = next else { return true }
            if pending["token"]?.string == nil {
                refreshConfig(force: true)
                locked {
                    pending["token"] = token()
                    state["deletePending"] = .object(pending)
                    saveState()
                }
            }
            var answer: HTTPAnswer?
            if pending["token"]?.string != nil {
                var body = base()
                body["installationId"] = pending["installationId"] ?? .null
                body["token"] = pending["token"]
                answer = try? http.post(embedded.ingestUrl + "/v1/monitor/delete", body: MJSON.object(body).data)
            }
            let status = answer?.status ?? 0
            let retry: Bool = locked {
                switch status {
                case 202, 400:
                    // A 400 can never succeed; holding it would stop monitoring for good.
                    forgetInstallation()
                    return false
                case 401 where attempt == 0:
                    pending["token"] = nil
                    state["deletePending"] = .object(pending)
                    if var c = state["config"]?.object {
                        c["token"] = nil
                        state["config"] = .object(c)
                    }
                    saveState()
                    return true
                default:
                    backoff(answer)
                    saveState()
                    return false
                }
            }
            if retry { continue }
            guard status == 202 || status == 400 else { return false }
            refreshConfig(force: false)
            return true
        }
        return false
    }

    /// A delete was accepted: a new installation ID, no saved answer or token, nothing pending. Holds `lock`.
    private func forgetInstallation() {
        state["installationId"] = .string(Store.installationId())
        for k in ["config", "configFetchedAt", "deletePending", "notBefore"] { state[k] = nil }
        failures = 0
        saveState()
        apply()
    }

    /// Sends batches until the queue is empty or a send fails, then waiting screenshots; a pending delete goes first.
    private func send() {
        guard sendDelete() else { return }
        if sendRecords() { sendAttachments() }
    }

    /// True when the queue was emptied.
    private func sendRecords() -> Bool {
        for _ in 0..<20 {
            var empty = false
            let batch: Batch? = locked {
                sinceSend = 0
                guard canSend() else { return nil }
                let b = build()
                empty = b == nil
                return b
            }
            guard let batch else { return empty }
            let answer = try? http.post(embedded.ingestUrl + "/v1/monitor/records", body: batch.body)
            guard locked({ settle(batch, answer) }) else { return false }
        }
        return false
    }

    /// Uploads screenshots whose records were accepted (monitor-v1, "attachments"), oldest first. A final answer
    /// deletes the file; a 401 asks config for a token; anything else waits for the next send.
    private func sendAttachments() {
        for name in locked({ store.attachmentNames() }) {
            let isFrames = name.hasSuffix(".frames")
            let parts = String(name.prefix(upTo: name.lastIndex(of: ".") ?? name.endIndex)).split(separator: "-", maxSplits: 1).map(String.init)
            guard parts.count == 2, parts[1].count == 73 else {
                locked { store.removeAttachment(name) }
                continue
            }
            let time = Int64(parts[0]) ?? 0, id = String(parts[1].prefix(36)), recordId = String(parts[1].suffix(36))
            enum Next { case stop, skip, send(String) }
            let next: Next = locked {
                guard canSend() else { return .stop }
                if time < clock() - 7 * 86_400_000 {
                    store.removeAttachment(name)
                    return .skip
                }
                if store.queueNames().contains(where: { $0.contains(recordId) }) { return .skip }
                guard let t = token().string else { return .stop }
                return .send(t)
            }
            guard case .send(let token) = next else {
                if case .stop = next { return }
                continue
            }
            let jpeg = store.readAttachment(name)
            let answer = jpeg.flatMap {
                try? http.upload(embedded.ingestUrl + "/v1/monitor/attachments/" + id, body: $0, token: token,
                                 contentType: isFrames ? "application/vnd.patchpilot.frames" : name.hasSuffix(".file") ? "application/vnd.patchpilot.file"
                                     : name.hasSuffix(".replay") ? "application/vnd.patchpilot.replay" : "image/jpeg")
            }
            let goOn: Bool = locked {
                switch jpeg == nil ? 400 : (answer?.status ?? 0) {
                case 202, 400, 404, 409, 413:
                    store.removeAttachment(name)
                    return true
                case 401:
                    io.async { self.refreshConfig(force: true) }
                    return false
                default:
                    backoff(answer)
                    saveState()
                    return false
                }
            }
            if !goOn { return }
        }
    }

    /// The oldest records that fit in one request, deleting expired ones on the way. Holds `lock`.
    private func build() -> Batch? {
        let now = clock()
        var sessions: [[String: MJSON]] = []
        var records: [MJSON] = []
        var names: [String] = []
        let dropped = (state["dropped"]?.object ?? [:]).compactMapValues { $0.int }.filter { $0.value > 0 }
        var head = base()
        head["batchId"] = .string(Store.uuid7(now))
        head["token"] = token()
        head["sentAt"] = .int(now)
        var device = env.device
        device["osVersion"] = env.osVersion
        var deviceJSON = device.mapValues { MJSON.string(Text.clean($0, 64)) }
        for (k, v) in env.deviceDetails { deviceJSON[k] = v.json }
        head["device"] = .object(deviceJSON)
        if !dropped.isEmpty { head["dropped"] = .object(dropped.mapValues { .int($0) }) }
        var size = MJSON.object(head).data.count + 64
        var expired = 0
        for name in store.queueNames() {
            if records.count == 100 { break }
            let entry = store.readEntry(name)
            guard let record = entry?["record"]?.object, let s = entry?["session"]?.object,
                  (record["time"]?.int ?? 0) >= now - 7 * 86_400_000 else {
                store.remove(name)
                if entry?["record"] != nil { expired += 1 }
                continue
            }
            var index = sessions.firstIndex { $0["id"] == s["id"] }
            if index == nil && sessions.count == 16 { break }
            let add = index == nil ? MJSON.object(s).data.count + 1 : 0
            var r = record
            r["session"] = .int(Int64(index ?? sessions.count))
            let rs = MJSON.object(r).data.count + 1
            if size + add + rs > 262_144 { break }
            if index == nil {
                index = sessions.count
                sessions.append(s)
            } else if s["foreground"] == .bool(true) {
                sessions[index!] = s
            }
            size += add + rs
            records.append(.object(r))
            names.append(name)
        }
        drop("expired", expired)
        guard !records.isEmpty else { return nil }
        head["sessions"] = .array(sessions.map { .object($0) })
        head["records"] = .array(records)
        return Batch(body: MJSON.object(head).data, names: names, dropped: dropped)
    }

    /// Applies a records answer; true when another batch may follow. Holds `lock`.
    private func settle(_ batch: Batch, _ answer: HTTPAnswer?) -> Bool {
        let status = answer?.status ?? 0
        switch status {
        case 202, 400, 413:
            batch.names.forEach(store.remove)
            failures = 0
            state["notBefore"] = nil
            if status == 202 {
                var d = state["dropped"]?.object ?? [:]
                for (k, v) in batch.dropped { d[k] = .int(max(0, (d[k]?.int ?? 0) - v)) }
                state["dropped"] = .object(d.filter { $0.value != .int(0) })
                if !store.queueNames().contains(where: { $0.hasSuffix("-e.json") }) { state["pendingCrash"] = nil }
                reportedState(answer!.body)
            }
            saveState()
            return true
        default:
            backoff(answer)
        }
        saveState()
        return false
    }

    /// After a failed call: `Retry-After` for a 429, else 30 s doubling to an hour. Holds `lock`.
    private func backoff(_ answer: HTTPAnswer?) {
        if let answer, answer.status == 429 {
            state["notBefore"] = .int(clock() + 1_000 * min(max(answer.retryAfterSeconds ?? 60, 1), 3_600))
        } else {
            state["notBefore"] = .int(clock() + min(3_600_000, 30_000 << Int64(min(failures, 7))))
            failures += 1
        }
    }

    /// A records answer's monitoring state is saved like config's; a change asks config again. Holds `lock`.
    private func reportedState(_ body: Data) {
        guard let m = (try? MJSON.parse(body))?["monitoring"]?.string, ["on", "paused", "off"].contains(m), m != monitoring() else { return }
        var saved = answer() ?? ["capture": .object([:]), "launchCrashWaitMs": .int(0), "expiresAt": .int(clock() + 3_600_000)]
        saved["monitoring"] = .string(m)
        state["config"] = .object(saved)
        state["configFetchedAt"] = .int(0)
        apply()
        io.async { self.refreshConfig(force: true) }
    }

    /// Waits until queued work is done; for tests.
    func drain() { for _ in 0..<3 { io.sync {} } }

    func debugState() -> [String: MJSON] {
        locked {
            var s = state
            s["queue"] = .int(Int64(store.queueCount))
            s["session"] = .object(session)
            return s
        }
    }
}
