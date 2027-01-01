import Foundation
import XCTest
@testable import PatchPilotMonitor

/// A fake ingest that also takes screenshot uploads.
final class ShotIngest: MonitorHTTP, @unchecked Sendable {
    var allowed = true
    var video = true
    var replays = 0.0
    var types: [String] = []
    var uploadStatus = 202
    var now: Int64 = 0
    var records: [MJSON] = []
    var uploads: [(id: String, jpeg: Data, token: String)] = []

    func post(_ url: String, body: Data) throws -> HTTPAnswer {
        if url.hasSuffix("/config") {
            return HTTPAnswer(status: 200, body: Data("""
            {"protocols":[1],"monitoring":"on","capture":{"screenshot":\(allowed),"video":\(video),"taps":false,"replays":\(replays)},"launchCrashWaitMs":0,"token":"ppmt_test","expiresAt":\(now + 86_400_000)}
            """.utf8), retryAfterSeconds: nil)
        }
        records += (try MJSON.parse(body))["records"]?.array ?? []
        return HTTPAnswer(status: 202, body: Data(#"{"accepted":1,"duplicate":0,"invalid":0,"refused":0,"protocols":[1],"monitoring":"on"}"#.utf8), retryAfterSeconds: nil)
    }

    func upload(_ url: String, body: Data, token: String, contentType: String) throws -> HTTPAnswer {
        uploads.append((String(url.split(separator: "/").last!), body, token))
        types.append(contentType)
        return HTTPAnswer(status: uploadStatus, body: Data(), retryAfterSeconds: uploadStatus == 429 ? 60 : nil)
    }
}

final class FakeScreen: ScreenCapture, @unchecked Sendable {
    var captures = 0
    var frame = 0
    let jpeg = Data([0xFF, 0xD8, 0xFF, 1, 2, 3])
    func capture(maxSide: Int) -> MonitorScreenshot? {
        if maxSide == FrameRing.maxSide {
            return MonitorScreenshot(jpeg: Data([0xFF, 0xD8, UInt8(frame / 2)]), width: 216, height: 480, masks: [])
        }
        captures += 1
        return MonitorScreenshot(jpeg: jpeg, width: 590, height: 1280,
                                 masks: [MonitorMask(x: 24, y: 310, w: 542, h: 40, kind: "text"), MonitorMask(x: 500, y: 1270, w: 200, h: 40, kind: "image")])
    }
}

/// Screenshots with errors (monitor-v1, "Screenshots"), mirroring the Kotlin core's ScreenshotTest.
final class ScreenshotTests: XCTestCase {
    private var dir: URL!
    private var now: Int64 = 1_798_675_200_000
    private var ingest: ShotIngest!
    private var screen: FakeScreen!

    private let embedded = Embedded.parse(Data("""
    {"format":1,"ingestUrl":"https://ingest.example.com","organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"ios","channel":"production","capture":{"screenshot":true,"video":true,"taps":false}}
    """.utf8))!

    override func setUp() {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("shot-\(UUID().uuidString)")
        ingest = ShotIngest()
        ingest.now = now
        screen = FakeScreen()
    }

    override func tearDown() { try? FileManager.default.removeItem(at: dir) }

    private func started(capture: Bool = true, consent: Consent = .granted) -> Core {
        let env = MonitorEnvironment(dir: dir, embeddedJSON: nil, appVersion: "4.2.0", appBuild: "412", osVersion: "18.2", screenCapture: screen)
        let c = Core(env: env, embedded: embedded, options: MonitorOptions(), http: ingest, clock: { [unowned self] in now })
        c.start()
        c.onForeground()
        c.setConsent(consent)
        c.setCapturing(capture)
        c.drain()
        return c
    }

    private struct Boom: Error {}

    private func boom(_ c: Core) {
        c.captureError(Boom())
        c.drain()
    }

    private func waiting() -> Int {
        ((try? FileManager.default.contentsOfDirectory(atPath: dir.appendingPathComponent("attachments").path)) ?? []).count
    }

    func testASampledSessionSendsReplaySegments() {
        ingest.replays = 1
        let c = started()
        XCTAssertTrue(c.replayActive())
        for _ in 0..<31 {
            screen.frame += 2
            now += 1_000
            c.tickFrame()
        }
        c.drain()
        c.onBackground()
        c.drain()
        let segments = ingest.records.filter { $0["kind"] == .string("replay") }
        XCTAssertEqual(segments.map { $0["segment"] }, [.int(0), .int(1)], "a full segment at 30 frames, the rest at background")
        XCTAssertEqual(segments.first?["frames"]?["items"]?.array?.count, 30)
        XCTAssertEqual(Set(ingest.types), ["application/vnd.patchpilot.replay"])
    }

    func testAnUnsampledSessionRecordsNoReplay() {
        let c = started()
        for _ in 0..<3 {
            screen.frame += 2
            now += 1_000
            c.tickFrame()
        }
        c.onBackground()
        c.drain()
        XCTAssertFalse(c.replayActive())
        XCTAssertTrue(ingest.records.allSatisfy { $0["kind"] != .string("replay") })
    }

    func testAppFilesGoWithTheNextErrorOnly() {
        let c = started(capture: false)
        XCTAssertTrue(c.addAttachment("sync.log", Data("failed at 3".utf8), "text/plain"))
        XCTAssertFalse(c.addAttachment("a.zip", Data([1]), "application/zip"), "a type files can't have")
        XCTAssertFalse(c.addAttachment("big.txt", Data(count: 256 * 1024 + 1), "text/plain"), "over 256 KiB")
        XCTAssertFalse(c.addAttachment("", Data([1]), "text/plain"), "no name")
        boom(c)
        boom(c)
        let errors = ingest.records.filter { $0["kind"] == .string("error") }
        XCTAssertEqual(errors.count, 2)
        let files = errors[0]["attachments"]?.array ?? []
        XCTAssertEqual(files.map { $0["name"] }, [.string("sync.log")])
        XCTAssertEqual(files.first?["size"], .int(11))
        XCTAssertNil(errors[1]["attachments"], "a file goes with one error")
        XCTAssertEqual(ingest.uploads.map { String(decoding: $0.jpeg, as: UTF8.self) }, ["failed at 3"])
        XCTAssertEqual(ingest.types, ["application/vnd.patchpilot.file"])
    }

    func testAnErrorCarriesItsScreenshotAndTheImageFollowsTheRecord() throws {
        boom(started())
        let shot = try XCTUnwrap(ingest.records.first { $0["kind"] == .string("error") }?["screenshot"])
        XCTAssertEqual(shot["width"], .int(590))
        let masks = shot["masks"]?.array ?? []
        XCTAssertEqual(masks[0], .object(["x": .int(24), "y": .int(310), "w": .int(542), "h": .int(40), "kind": .string("text")]))
        XCTAssertEqual(masks[1]["w"], .int(90), "masks are clipped to the image")
        XCTAssertEqual(ingest.uploads.count, 1)
        XCTAssertEqual(ingest.uploads[0].id, shot["id"]?.string)
        XCTAssertEqual(ingest.uploads[0].jpeg, screen.jpeg)
        XCTAssertEqual(ingest.uploads[0].token, "ppmt_test")
        XCTAssertEqual(waiting(), 0, "a 202 deletes the file")
    }

    func testNothingIsCapturedWithoutStartCaptureConsentOrTheConsoleSetting() {
        boom(started(capture: false))
        tearDown()
        boom(started(consent: .pending))
        tearDown()
        ingest.allowed = false
        boom(started())
        XCTAssertEqual(screen.captures, 0)
        XCTAssertTrue(ingest.records.allSatisfy { $0["screenshot"] == nil })
        XCTAssertTrue(ingest.uploads.isEmpty)
    }

    func testAFinalAnswerDeletesTheFileAndARetryableOneKeepsIt() {
        ingest.uploadStatus = 429
        let c = started()
        boom(c)
        XCTAssertEqual(waiting(), 1, "a 429 keeps the file")
        ingest.uploadStatus = 404
        now += 61_000
        c.flush()
        c.drain()
        XCTAssertEqual(ingest.uploads.count, 2)
        XCTAssertEqual(waiting(), 0, "a 404 deletes the file")
    }

    func testTheDeviceKeepsAtMostFiveAndRefusedConsentDeletesThem() {
        ingest.uploadStatus = 503
        let c = started()
        for _ in 0..<7 {
            now += 1
            boom(c)
        }
        XCTAssertEqual(waiting(), Store.maxAttachments)
        c.setConsent(.refused)
        c.drain()
        XCTAssertEqual(waiting(), 0)
    }

    private func tick(_ c: Core, _ n: Int = 10) {
        for _ in 0..<n {
            now += 1_000
            screen.frame += 1
            c.tickFrame()
        }
    }

    func testAnErrorCarriesTheFramesOfTheLast30SecondsAsABundle() throws {
        let c = started()
        tick(c)
        boom(c)
        let f = try XCTUnwrap(ingest.records.first { $0["kind"] == .string("error") }?["frames"])
        XCTAssertEqual(f["items"]?.array?.compactMap { $0["t"]?.int }, [9_000, 8_000, 6_000, 4_000, 2_000, 0], "identical frames are skipped, oldest first")
        let bundle = try XCTUnwrap(ingest.uploads.first { $0.id == f["id"]?.string }?.jpeg)
        XCTAssertEqual(bundle.count, 6 * (4 + 3))
        XCTAssertEqual(Array(bundle.prefix(4)), [0, 0, 0, 3])
        XCTAssertEqual(Set(ingest.types), ["image/jpeg", "application/vnd.patchpilot.frames"], "both uploads, in either order")
    }

    func testNoFramesWithoutTheVideoOptionOrInTheBackground() {
        ingest.video = false
        let c = started()
        tick(c)
        boom(c)
        tearDown()
        ingest.records = []
        ingest.video = true
        let d = started()
        d.onBackground()
        tick(d)
        d.onForeground()
        boom(d)
        XCTAssertTrue(ingest.records.allSatisfy { $0["frames"] == nil })
    }

    func testAWrappersFramesAreUsedAndBadOnesLeftOut() throws {
        let img = MonitorScreenshot(jpeg: screen.jpeg, width: 100, height: 200, masks: [])
        let (member, bundle) = try XCTUnwrap(FrameRing.member("id", [
            CapturedFrame(msBefore: 31_000, image: img), CapturedFrame(msBefore: 4_000, image: img), CapturedFrame(msBefore: 4_000, image: img),
            CapturedFrame(msBefore: 1_000, image: MonitorScreenshot(jpeg: screen.jpeg, width: 481, height: 10, masks: [])), CapturedFrame(msBefore: 0, image: img),
        ]))
        XCTAssertEqual(member["items"]?.array?.compactMap { $0["t"]?.int }, [4_000, 0])
        XCTAssertEqual(bundle.count, 2 * (4 + screen.jpeg.count))
        XCTAssertNil(FrameRing.member("id", []))
    }

    func testAScreenshotOverTheLimitsIsLeftOut() {
        let j = Data([0xFF, 0xD8, 0xFF])
        XCTAssertNil(Screenshots.member("id", MonitorScreenshot(jpeg: j, width: 1281, height: 10, masks: [])))
        XCTAssertNil(Screenshots.member("id", MonitorScreenshot(jpeg: Data(count: Screenshots.maxBytes + 1), width: 10, height: 10, masks: [])))
        XCTAssertEqual(Screenshots.member("id", MonitorScreenshot(jpeg: j, width: 10, height: 10, masks: [MonitorMask(x: 20, y: 20, w: 5, h: 5, kind: "text")]))?["masks"], .array([]))
    }
}
