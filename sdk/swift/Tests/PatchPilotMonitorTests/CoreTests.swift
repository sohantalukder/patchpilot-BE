import Foundation
import XCTest
@testable import PatchPilotMonitor

/// A fake ingest that records what it was sent.
final class FakeIngest: MonitorHTTP, @unchecked Sendable {
    var sent: [(String, MJSON)] = []
    var config: () -> HTTPAnswer = { HTTPAnswer(status: 500, body: Data(), retryAfterSeconds: nil) }
    var records: (MJSON) -> HTTPAnswer = { _ in HTTPAnswer(status: 500, body: Data(), retryAfterSeconds: nil) }
    var delete: (MJSON) -> HTTPAnswer = { _ in HTTPAnswer(status: 202, body: Data(), retryAfterSeconds: nil) }
    var offline = false

    func post(_ url: String, body: Data) throws -> HTTPAnswer {
        if offline { throw URLError(.notConnectedToInternet) }
        let path = String(url.split(separator: "/").last!)
        let json = try MJSON.parse(body)
        sent.append((path, json))
        switch path {
        case "config": return config()
        case "delete": return delete(json)
        default: return records(json)
        }
    }
}

/// Engine scenarios against a fake ingest (monitor-v1, "Device SDK"), mirroring the Kotlin core's CoreTest.
final class CoreTests: XCTestCase {
    private var dir: URL!
    private var now: Int64 = 1_798_675_200_000
    private var ingest: FakeIngest!

    override func setUp() {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("monitor-\(UUID().uuidString)")
        ingest = FakeIngest()
        ingest.config = { [unowned self] in config("on") }
        ingest.records = { [unowned self] b in accepted(b) }
    }

    override func tearDown() { try? FileManager.default.removeItem(at: dir) }

    private func config(_ monitoring: String, wait: Int = 0, token: String = "ppmt_test") -> HTTPAnswer {
        HTTPAnswer(status: 200, body: Data("""
        {"protocols":[1],"monitoring":"\(monitoring)","capture":{"screenshot":true,"video":false,"taps":false},"launchCrashWaitMs":\(wait),"token":"\(token)","expiresAt":\(now + 86_400_000)}
        """.utf8), retryAfterSeconds: nil)
    }

    private func accepted(_ b: MJSON, _ monitoring: String = "on") -> HTTPAnswer {
        HTTPAnswer(status: 202, body: Data("""
        {"accepted":\(b["records"]?.array?.count ?? 0),"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"\(monitoring)"}
        """.utf8), retryAfterSeconds: nil)
    }

    private let embedded = Embedded.parse(Data("""
    {"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"ios","channel":"production","capture":{"screenshot":true,"video":false,"taps":false}}
    """.utf8))!

    private func core(debug: Bool = false, http: MonitorHTTP? = nil) -> Core {
        Core(env: MonitorEnvironment(dir: dir, embeddedJSON: nil, appVersion: "4.2.0", appBuild: "412", osVersion: "18.2", device: ["model": "iPhone17,1"]),
             embedded: embedded, options: MonitorOptions(debugBuild: debug), http: http ?? ingest, clock: { [unowned self] in now })
    }

    private func started() -> Core {
        let c = core()
        c.start()
        c.onForeground()
        c.drain()
        return c
    }

    private func batches() -> [MJSON] { ingest.sent.filter { $0.0 == "records" }.map(\.1) }
    private func records(_ b: MJSON) -> [MJSON] { b["records"]?.array ?? [] }
    private func allRecords() -> [MJSON] { batches().flatMap(records) }
    private func queue(_ c: Core) -> Int64 { c.debugState()["queue"]!.int! }

    func testEmbeddedFileIsStrict() {
        let good = #"{"format":1,"ingestUrl":"https://i.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"ios","channel":"production","capture":{"screenshot":false,"video":false,"taps":false}}"#
        func parse(_ s: String) -> Embedded? { Embedded.parse(Data(s.utf8)) }
        XCTAssertNotNil(parse(good))
        XCTAssertNil(parse(good.replacingOccurrences(of: "}}", with: "},\"extra\":1}")))
        XCTAssertNil(parse(good.replacingOccurrences(of: "https://i.example.com", with: "http://i.example.com")))
        XCTAssertNotNil(parse(good.replacingOccurrences(of: "https://i.example.com", with: "http://127.0.0.1:8084")))
        XCTAssertNotNil(parse(good.replacingOccurrences(of: "https://i.example.com", with: "http://[::1]:8084")))
        XCTAssertNil(parse(good.replacingOccurrences(of: "https://i.example.com", with: "https://u@i.example.com")))
    }

    func testPendingHoldsThenGrantSendsRedacted() {
        let c = started()
        XCTAssertEqual(ingest.sent.first?.0, "config")
        c.log(.warning, "paid by jane@example.com", [("authToken", "abc"), ("cart", "c-1"), ("n", 3)])
        c.drain()
        XCTAssertTrue(batches().isEmpty, "pending consent sends nothing")
        c.setConsent(.granted)
        c.drain()
        XCTAssertEqual(batches().count, 1)
        let b = batches()[0]
        XCTAssertEqual(b["token"], .string("ppmt_test"))
        XCTAssertEqual(records(b).map { $0["kind"]!.string! }, ["session", "log"])
        let log = records(b)[1]
        XCTAssertEqual(log["body"], .string("paid by [email]"))
        XCTAssertEqual(log["attributes"], .object(["authToken": .string("[redacted]"), "cart": .string("c-1"), "n": .int(3)]))
        XCTAssertEqual(b["sessions"]?.array?.first?["foreground"], .bool(true))
        XCTAssertEqual(queue(c), 0)
    }

    func testPausedCollectsNothingAndOffWipes() {
        ingest.config = { [unowned self] in config("paused") }
        let c = started()
        c.setConsent(.granted)
        let held = queue(c)
        c.log(.info, "x", [])
        c.flush()
        c.drain()
        XCTAssertEqual(queue(c), held, "paused keeps what it holds and collects nothing new")
        XCTAssertTrue(batches().isEmpty)

        try? FileManager.default.removeItem(at: dir)
        ingest.config = { [unowned self] in config("on") }
        ingest.records = { _ in HTTPAnswer(status: 503, body: Data(), retryAfterSeconds: nil) }
        let d = started()
        d.setConsent(.granted)
        d.log(.info, "kept", [])
        d.drain()
        XCTAssertGreaterThan(queue(d), 0)
        ingest.records = { [unowned self] b in accepted(b, "off") }
        ingest.config = { [unowned self] in config("off") }
        now += 3_600_000
        d.flush()
        d.drain()
        XCTAssertEqual(queue(d), 0, "off deletes the queue")
        d.log(.info, "not collected", [])
        d.drain()
        XCTAssertEqual(queue(d), 0)
    }

    func testRefusedDeletesAndCountsThenGrantResumes() {
        let c = started()
        c.log(.info, "a", [])
        c.log(.info, "b", [])
        c.drain()
        c.setConsent(.refused)
        c.log(.info, "c", [])
        c.drain()
        XCTAssertEqual(queue(c), 0)
        c.setConsent(.granted)
        c.log(.info, "d", [])
        c.flush()
        c.drain()
        XCTAssertEqual(batches().count, 1)
        XCTAssertEqual(batches()[0]["dropped"], .object(["consentRefused": .int(3)]))
        XCTAssertEqual(records(batches()[0]).map { $0["body"] }, [.string("d")])
        XCTAssertEqual(c.debugState()["dropped"], .object([:]))
    }

    func testUnavailableKeepsAndBacksOffBadRequestDrops() {
        ingest.records = { _ in HTTPAnswer(status: 503, body: Data(), retryAfterSeconds: nil) }
        let c = started()
        c.setConsent(.granted)
        c.drain()
        XCTAssertEqual(batches().count, 1)
        XCTAssertEqual(queue(c), 1)
        c.flush(); c.drain()
        XCTAssertEqual(batches().count, 1, "waits 30 s after a failure")
        now += 31_000
        ingest.records = { _ in HTTPAnswer(status: 429, body: Data(), retryAfterSeconds: 120) }
        c.flush(); c.drain()
        XCTAssertEqual(batches().count, 2)
        XCTAssertEqual(batches()[0]["records"], batches()[1]["records"])
        now += 60_000
        c.flush(); c.drain()
        XCTAssertEqual(batches().count, 2, "Retry-After is respected")
        now += 61_000
        ingest.records = { _ in HTTPAnswer(status: 400, body: Data(), retryAfterSeconds: nil) }
        c.flush(); c.drain()
        XCTAssertEqual(batches().count, 3)
        XCTAssertEqual(queue(c), 0, "a 400 drops the batch")
    }

    func testBatchesStayWithinLimits() {
        let c = started()
        for i in 0..<150 { c.log(.info, "line \(i)", []) }
        c.drain()
        c.setConsent(.granted)
        c.drain()
        XCTAssertEqual(batches().map { records($0).count }, [100, 51])
        for b in batches() { XCTAssertLessThanOrEqual(b.data.count, 262_144) }
    }

    func testFullQueueEvictsLogsFirst() {
        let c = started()
        c.captureError(URLError(.timedOut))
        for i in 0..<(Store.maxQueue + 5) { c.log(.info, "l\(i)", []) }
        c.drain()
        XCTAssertEqual(queue(c), Int64(Store.maxQueue))
        XCTAssertEqual(c.debugState()["dropped"], .object(["queueFull": .int(7)]))
        c.setConsent(.granted)
        c.drain()
        XCTAssertTrue(allRecords().contains { $0["kind"] == .string("error") })
        XCTAssertFalse(allRecords().contains { $0["body"] == .string("l0") })
    }

    func testExpiredRecordsAreDroppedAndCounted() {
        let c = started()
        c.log(.info, "old", [])
        c.drain()
        now += 8 * 86_400_000
        c.setConsent(.granted)
        c.log(.info, "new", [])
        c.flush()
        c.drain()
        XCTAssertEqual(batches().count, 1)
        XCTAssertEqual(records(batches()[0]).map { $0["body"] }, [.string("new")])
        XCTAssertEqual(batches()[0]["dropped"]?["expired"], .int(2))
    }

    func testErrorsCarryStepsUserAndCauses() {
        let c = started()
        c.setConsent(.granted)
        c.addScreen("Cart")
        c.addStep("Tapped Pay for jane@example.com")
        c.setUser("u-4821")
        c.captureException(Records.ErrorInput(exceptions: [
            MonitorException(type: "Error", message: "outer", language: "javascript", frames: [MonitorFrame(function: "pay", file: "app.js", line: 1, column: 40, inApp: true)]),
            MonitorException(type: "TypeError", message: "card 4111 1111 1111 1111", language: "javascript"),
        ], handled: true, mechanism: "captured"), fatal: false)
        c.drain()
        let e = allRecords().first { $0["kind"] == .string("error") }!
        XCTAssertEqual(e["screen"], .string("Cart"))
        XCTAssertEqual(e["user"], .object(["id": .string("u-4821")]))
        XCTAssertEqual(e["launchCrash"], .bool(true))
        XCTAssertEqual(e["exceptions"]?.array?[1]["message"], .string("card [card]"))
        XCTAssertEqual(e["exceptions"]?.array?[0]["frames"]?.array?.first?["function"], .string("pay"))
        let steps = e["steps"]?.array ?? []
        XCTAssertEqual(steps.map { $0["type"]!.string! }, ["lifecycle", "screen", "step"])
        XCTAssertEqual(steps[2]["body"], .string("Tapped Pay for [email]"))
    }

    func testErrorsCarryContextsStateLevelsAndIntegrations() {
        let env = MonitorEnvironment(
            dir: dir, embeddedJSON: nil, appVersion: "4.2.0", appBuild: "412", osVersion: "18.2", device: ["model": "iPhone17,1"],
            deviceDetails: ["processorCount": .integer(6), "simulator": .flag(true)],
            contexts: { _ in ["culture": ["locale": .text("en_BD"), "is24Hour": .flag(true)], "accessibility": ["screenReader": .flag(true)]] },
            state: { ["battery": .integer(40)] }, integrations: ["appLifecycle", "not valid!"])
        func run(_ options: MonitorOptions) -> (MJSON, MJSON) {
            ingest.sent = []
            let c = Core(env: env, embedded: embedded, options: options, http: ingest, clock: { [unowned self] in now })
            c.start(); c.onForeground(); c.drain()
            c.setConsent(.granted)
            c.addScreen("Cart")
            c.addScreen("Checkout")
            c.log(.warning, "slow", [])
            c.addEvent("device", "event", "thermalWarning", level: "warning")
            c.captureException(Records.ErrorInput(exceptions: [MonitorException(type: "Error", message: "x", language: "native")], handled: true, mechanism: "captured"), fatal: false)
            c.drain()
            let b = batches().last { records($0).contains { $0["kind"] == .string("error") } }!
            return (b, records(b).first { $0["kind"] == .string("error") }!)
        }
        let (b, e) = run(MonitorOptions())
        XCTAssertEqual(b["sdk"]?["integrations"], .array(["uncaughtExceptions", "sessions", "timeline", "appLifecycle"].map { .string($0) }))
        XCTAssertEqual(b["device"]?["processorCount"], .int(6))
        XCTAssertEqual(b["device"]?["simulator"], .bool(true))
        XCTAssertEqual(e["contexts"]?.object?.keys.sorted(), ["culture"], "accessibility only when the app allows it")
        XCTAssertEqual(e["state"]?["battery"], .int(40))
        let steps = (e["steps"]?.array ?? []).filter { $0["type"] != .string("lifecycle") }
        XCTAssertEqual(steps.filter { $0["type"] == .string("screen") }.map { $0["from"] }, [nil, .string("Cart")])
        XCTAssertEqual(steps.first { $0["type"] == .string("log") }?["level"], .string("warning"))
        XCTAssertEqual(steps.first { $0["type"] == .string("device") }, .object(["time": .int(now), "type": .string("device"), "event": .string("thermalWarning"), "level": .string("warning")]))

        try? FileManager.default.removeItem(at: dir)
        let (_, e2) = run(MonitorOptions(accessibilityContext: true, runtime: ["name": "flutter"]))
        XCTAssertEqual(e2["contexts"]?["accessibility"]?["screenReader"], .bool(true))
        XCTAssertEqual(e2["contexts"]?["runtime"], .object(["name": .string("flutter")]))
    }

    func testFatalIsOnDiskAtOnceAndSentAtNextStartWithinTheWait() throws {
        ingest.config = { [unowned self] in config("on", wait: 2_000) }
        let c = started()
        c.captureException(Records.ErrorInput(exceptions: [MonitorException(type: "TypeError", message: "x is undefined", language: "javascript")],
                                              handled: false, mechanism: "jsGlobal"), fatal: true)
        let files = try FileManager.default.contentsOfDirectory(atPath: dir.appendingPathComponent("queue").path).map { String($0.suffix(6)) }.sorted()
        XCTAssertEqual(files, ["e.json", "s.json", "s.json"])
        XCTAssertEqual(c.debugState()["pendingCrash"], .bool(true))

        ingest.sent = []
        let d = core()
        d.setConsent(.granted)
        d.start()
        XCTAssertFalse(batches().isEmpty, "start waited for the crash to go out")
        XCTAssertTrue(allRecords().contains { $0["mechanism"] == .string("jsGlobal") })
        XCTAssertTrue(allRecords().contains { $0["status"] == .string("crashed") })
        d.drain()
        XCTAssertNil(d.debugState()["pendingCrash"])
    }

    func testSessionEndsOkAfterThirtySecondsInBackground() {
        let c = started()
        c.setConsent(.granted)
        c.setCode(updateId: nil, bundleDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", dartBuildId: nil)
        let first = c.debugState()["session"]?["id"]
        now += 10_000
        c.onBackground()
        now += 20_000
        c.onForeground()
        XCTAssertEqual(c.debugState()["session"]?["id"], first, "20 s away keeps the session")
        c.onBackground()
        now += 31_000
        c.onForeground()
        c.drain()
        XCTAssertNotEqual(c.debugState()["session"]?["id"], first)
        XCTAssertEqual(c.debugState()["session"]?["code"]?["bundleDigest"], .string("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"), "a later session keeps the bundle digest")
        let sessions = allRecords().filter { $0["kind"] == .string("session") }.map { ($0["status"]!.string!, $0["durationMs"]?.int) }
        XCTAssertEqual(sessions.map(\.0), ["started", "ok", "started"])
        XCTAssertEqual(sessions[1].1, 30_000)
    }

    func testStartupGuardAndDebugBuilds() throws {
        let c = core()
        c.start()
        c.drain()
        XCTAssertTrue(c.active)
        var state = try MJSON.parse(Data(contentsOf: dir.appendingPathComponent("state.json"))).object!
        state["startupCount"] = .int(3)
        try MJSON.object(state).data.write(to: dir.appendingPathComponent("state.json"))
        let d = core()
        d.start()
        XCTAssertFalse(d.active, "three starts that died in start-up turn it off for this version")
        let e = core(debug: true)
        e.start()
        XCTAssertFalse(e.active, "a debug build without sendDebug does nothing")
    }

    func testMalformedConfigChangesNothingAndTimelineSurvivesRestarts() throws {
        ingest.config = { HTTPAnswer(status: 200, body: Data(#"{"monitoring":"off"}"#.utf8), retryAfterSeconds: nil) }
        let c = started()
        c.addStep("one")
        c.flush()
        c.drain()
        XCTAssertNil(c.debugState()["config"])
        let file = dir.appendingPathComponent("timeline")
        let lines = try String(contentsOf: file, encoding: .utf8).split(separator: "\n")
        XCTAssertTrue(lines.allSatisfy { $0.range(of: "^[0-9a-f]{8} \\{", options: .regularExpression) != nil })
        let h = try FileHandle(forWritingTo: file)
        h.seekToEndOfFile()
        h.write(Data("deadbeef {\"bad\":true}\n".utf8))
        try h.close()
        let d = core()
        d.start()
        d.setConsent(.granted)
        d.captureError(URLError(.timedOut))
        d.drain()
        let steps = allRecords().first { $0["kind"] == .string("error") }?["steps"]?.array ?? []
        XCTAssertTrue(steps.contains { $0["body"] == .string("one") })
        XCTAssertFalse(steps.contains { $0["bad"] != nil })
    }

    func testNetworkFailureKeepsTheBatch() {
        let offline = FakeIngest()
        offline.offline = true
        let c = core(http: offline)
        c.start()
        c.onForeground()
        c.setConsent(.granted)
        c.drain()
        XCTAssertEqual(queue(c), 1)
    }

    func testTestErrorIsRecognisable() {
        let c = started()
        c.setConsent(.granted)
        c.sendTestError()
        c.drain()
        let e = allRecords().first { $0["kind"] == .string("error") }!
        XCTAssertEqual(e["fingerprint"], .array([.string("patchpilot-test-error")]))
        XCTAssertEqual(e["exceptions"]?.array?[0]["type"], .string("PatchPilotTestError"))
        XCTAssertNotNil(e["exceptions"]?.array?[0]["frames"]?.array?.first?["address"])
    }

    func testOSReportsGoToTheirSessionAndEndItAsCrashed() throws {
        let c = started()
        c.setConsent(.granted)
        let payload = """
        {"timeStampEnd":"2026-12-31 00:00:00 +0000","crashDiagnostics":[{"diagnosticMetaData":{"signal":6},
          "callStackTree":{"callStacks":[{"threadAttributed":true,"callStackRootFrames":[{"binaryUUID":"11111111-2222-3333-4444-555555555555","binaryName":"Shop","offsetIntoBinaryTextSegment":1,"address":4294967297}]}]}}],
         "hangDiagnostics":[{"diagnosticMetaData":{"hangDuration":"2 sec"},
          "callStackTree":{"callStacks":[{"threadAttributed":true,"callStackRootFrames":[{"binaryUUID":"11111111-2222-3333-4444-555555555555","binaryName":"Shop","offsetIntoBinaryTextSegment":2,"address":4294967298}]}]}}]}
        """
        c.takeOSReports(Data(payload.utf8), appBinaries: ["Shop"])
        c.drain()
        c.flush()
        c.drain()
        let records = allRecords()
        let errors = records.filter { $0["kind"] == .string("error") && $0["mechanism"] != nil }
        XCTAssertEqual(errors.compactMap { $0["mechanism"]?.string }.sorted(), ["osCrash", "osHang"])
        XCTAssertEqual(errors.first { $0["mechanism"] == .string("osCrash") }?["exceptions"]?.array?.first?["type"], .string("SIGABRT"))
        XCTAssertTrue(records.contains { $0["kind"] == .string("session") && $0["status"] == .string("crashed") }, "a crash ends its session")
        XCTAssertGreaterThanOrEqual(errors[0]["time"]?.int ?? 0, now, "no earlier than the session it goes to")
    }

    func testFeedbackNamesTheLastErrorAndLeavesOutABadEmail() {
        let c = started()
        c.setConsent(.granted)
        XCTAssertNil(c.lastErrorId())
        c.captureMessage("boom", level: "error")
        c.drain()
        let errorId = c.lastErrorId()
        XCTAssertNotNil(errorId)
        c.captureFeedback("The pay button did nothing", name: "Dana", email: "dana@example.com", errorId: errorId)
        c.captureFeedback("Slow search", name: nil, email: "not an email", errorId: nil)
        c.captureFeedback("   ", name: nil, email: nil, errorId: nil)
        c.drain()
        let fb = allRecords().filter { $0["kind"] == .string("feedback") }
        XCTAssertEqual(fb.count, 2, "a blank message isn't sent")
        XCTAssertEqual(fb.first?["email"], .string("dana@example.com"))
        XCTAssertEqual(fb.first?["error"], errorId.map { .string($0) })
        XCTAssertNil(fb.last?["email"], "an email that isn't one is left out")
    }

    func testMetricsAreCheckedAndCappedPerMinute() {
        let c = started()
        c.setConsent(.granted)
        c.metric("distribution", "checkout.total_ms", 1840.5, unit: "ms", tags: ["plan": "pro", "password": "x"])
        c.metric("counter", "cart.items", -1, unit: nil, tags: [:])
        c.metric("gauge", "bad name", 1, unit: nil, tags: [:])
        c.metric("gauge", "cache.size", 12, unit: "hours", tags: [:])
        for _ in 0..<(Core.maxMetricsPerMinute + 5) { c.metric("counter", "taps", 1, unit: nil, tags: [:]) }
        now += 60_000
        c.metric("counter", "taps", 1, unit: nil, tags: [:])
        c.drain()
        c.flush()
        c.drain()
        let metrics = allRecords().filter { $0["kind"] == .string("metric") }
        let first = metrics.first { $0["name"] == .string("checkout.total_ms") }
        XCTAssertEqual(first?["value"], .double(1840.5))
        XCTAssertEqual(first?["tags"], .object(["plan": .string("pro"), "password": .string("[redacted]")]))
        XCTAssertEqual(metrics.count - 1, Core.maxMetricsPerMinute, "the cap holds within a minute, over every metric")
        XCTAssertEqual(batches().compactMap { $0["dropped"]?["rateLimited"]?.int }.reduce(0, +), 6, "the dropped ones are counted")
    }

    func testMessagesCarryTheirLevelAndExtraData() {
        let c = started()
        c.setConsent(.granted)
        c.setExtra("cart", .string("4 items"))
        c.setExtra("total", .double(12.5))
        c.setExtra("bad", .array([.int(1)]))
        c.setExtra("", .string("x"))
        c.captureMessage("Cache cleared", level: "warning")
        c.setExtra("cart", nil)
        c.captureMessage("Forged level", level: "verbose")
        c.drain()
        let errors = allRecords().filter { $0["kind"] == .string("error") }
        let first = errors.first { $0["exceptions"]?.array?[0]["message"] == .string("Cache cleared") }!
        XCTAssertEqual(first["mechanism"], .string("message"))
        XCTAssertEqual(first["level"], .string("warning"))
        XCTAssertEqual(first["exceptions"]?.array?[0]["type"], .string("Message"))
        XCTAssertEqual(first["extra"], .object(["cart": .string("4 items"), "total": .double(12.5)]), "only text, numbers and booleans, under a key of 1 to 64 bytes")
        let second = errors.first { $0["exceptions"]?.array?[0]["message"] == .string("Forged level") }!
        XCTAssertEqual(second["level"], .string("info"), "an unknown level is info")
        XCTAssertEqual(second["extra"], .object(["total": .double(12.5)]), "nil removes a key")
    }

    private func installationId(_ c: Core) -> MJSON? { c.debugState()["installationId"] }
    private func status(_ code: Int) -> HTTPAnswer { HTTPAnswer(status: code, body: Data(), retryAfterSeconds: nil) }

    func testDeleteDataClearsFilesAtOnceAndSendsDeleteBeforeRecords() throws {
        let c = started()
        c.log(.info, "before", [])
        c.addStep("old step")
        c.flush()
        c.drain()
        let old = installationId(c)
        let queueDir = dir.appendingPathComponent("queue").path
        let oldFiles = Set(try FileManager.default.contentsOfDirectory(atPath: queueDir))
        XCTAssertFalse(oldFiles.isEmpty)
        let oldSession = c.debugState()["session"]?["id"]
        ingest.sent = []
        ingest.config = { [unowned self] in config("on", token: "ppmt_new") }
        c.deleteData()
        XCTAssertTrue(try FileManager.default.contentsOfDirectory(atPath: queueDir).allSatisfy { !oldFiles.contains($0) }, "the queue is deleted at once")
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir.appendingPathComponent("timeline").path), "the timeline is deleted at once")
        XCTAssertNotEqual(c.debugState()["session"]?["id"], oldSession, "a new session")
        c.setConsent(.granted)
        c.log(.info, "after", [])
        c.flush()
        c.drain()
        var paths: [String] = []
        for (p, _) in ingest.sent where paths.last != p { paths.append(p) }
        XCTAssertEqual(paths, ["delete", "config", "records"])
        let delete = ingest.sent[0].1.object!
        XCTAssertEqual(Set(delete.keys), ["protocol", "organizationId", "appId", "platform", "installationId", "sdk", "token"])
        XCTAssertEqual(delete["installationId"], old)
        XCTAssertEqual(delete["token"], .string("ppmt_test"))
        let config = ingest.sent.first { $0.0 == "config" }!.1
        XCTAssertNil(config["token"], "the new installation's config carries no old token")
        XCTAssertNotEqual(config["installationId"], old)
        XCTAssertEqual(config["installationId"], installationId(c))
        XCTAssertEqual(allRecords().compactMap { $0["body"] }, [.string("after")])
        XCTAssertTrue(batches().allSatisfy { $0["installationId"] == installationId(c) && $0["token"] == .string("ppmt_new") })
        XCTAssertEqual(c.debugState()["consent"], .string("granted"))
        XCTAssertNil(c.debugState()["deletePending"])
    }

    func testDeleteRejectedTokenCallsConfigAndRetriesOnce() {
        let c = started()
        let old = installationId(c)
        ingest.sent = []
        ingest.delete = { [unowned self] b in status(b["token"] == .string("ppmt_fresh") ? 202 : 401) }
        ingest.config = { [unowned self] in config("on", token: "ppmt_fresh") }
        c.deleteData()
        c.drain()
        XCTAssertEqual(ingest.sent.map { "\($0.0) \($0.1["installationId"] == old) \($0.1["token"]?.string ?? "-")" },
                       ["delete true ppmt_test", "config true -", "delete true ppmt_fresh", "config false -"])
    }

    func testFailedDeleteStaysPendingAcrossRestartAndBlocksEverythingElse() {
        let c = started()
        c.setConsent(.granted)
        c.drain()
        let old = installationId(c)
        ingest.sent = []
        ingest.delete = { [unowned self] _ in status(503) }
        c.deleteData()
        c.log(.info, "waits", [])
        c.flush()
        c.drain()
        XCTAssertEqual(ingest.sent.map(\.0), ["delete"])
        now += 10_000
        c.flush()
        c.drain()
        XCTAssertEqual(ingest.sent.count, 1, "backs off 30 s")

        let d = core()
        d.start()
        d.drain()
        XCTAssertEqual(ingest.sent.count, 1, "the backoff survives a restart")
        XCTAssertEqual(d.debugState()["deletePending"]?["installationId"], old)

        now += 31_000
        ingest.delete = { [unowned self] _ in status(202) }
        let e = core()
        e.start()
        e.drain()
        XCTAssertEqual(ingest.sent.map(\.0), ["delete", "delete", "config", "records"])
        XCTAssertNotEqual(installationId(e), old)
        XCTAssertTrue(allRecords().contains { $0["body"] == .string("waits") }, "records collected meanwhile go to the new installation")
    }

    func testDeleteWorksWhenPausedOrRefused() {
        ingest.config = { [unowned self] in config("paused") }
        let c = started()
        c.setConsent(.refused)
        ingest.sent = []
        c.deleteData()
        c.drain()
        XCTAssertEqual(ingest.sent.first?.0, "delete")
        XCTAssertEqual(c.debugState()["consent"], .string("refused"))
        XCTAssertNil(c.debugState()["deletePending"])
    }
}
