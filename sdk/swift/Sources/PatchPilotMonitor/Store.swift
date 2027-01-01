import Foundation
import Security
import zlib

/// `PatchPilotMonitor.embedded.json` (monitor-v1, "Device SDK"). Every member is required; unknown ones are refused.
struct Embedded {
    let ingestUrl: String, organizationId: String, appId: String, platform: String, channel: String
    let capture: [String: Bool]

    static func parse(_ data: Data) -> Embedded? {
        guard let o = (try? MJSON.parse(data))?.object,
              Set(o.keys) == ["format", "ingestUrl", "organizationId", "appId", "platform", "channel", "capture"],
              o["format"] == .int(1),
              let c = o["capture"]?.object, Set(c.keys) == ["screenshot", "video", "taps"], c.values.allSatisfy({ $0.bool != nil }),
              let org = o["organizationId"]?.string, isUUID(org), let app = o["appId"]?.string, isUUID(app),
              let platform = o["platform"]?.string, platform == "android" || platform == "ios",
              let channel = o["channel"]?.string, channel.range(of: "^[a-z0-9][a-z0-9-]{0,38}$", options: .regularExpression) != nil,
              let url = o["ingestUrl"]?.string, urlAllowed(url)
        else { return nil }
        var trimmed = url
        while trimmed.hasSuffix("/") { trimmed.removeLast() }
        return Embedded(ingestUrl: trimmed, organizationId: org, appId: app, platform: platform, channel: channel,
                        capture: c.mapValues { $0.bool! })
    }

    static func isUUID(_ s: String) -> Bool {
        s.range(of: "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", options: .regularExpression) != nil
    }

    /// https, or plain http only to this device's loopback; no user info.
    static func urlAllowed(_ url: String) -> Bool {
        let re = try! NSRegularExpression(pattern: "^(https?)://([^/?#]*)([/?#].*)?$")
        let ns = url as NSString
        guard let m = re.firstMatch(in: url, range: NSRange(location: 0, length: ns.length)) else { return false }
        let scheme = ns.substring(with: m.range(at: 1)), authority = ns.substring(with: m.range(at: 2))
        guard !authority.isEmpty, !authority.contains("@"), !url.unicodeScalars.contains(where: { $0.value <= 0x20 }) else { return false }
        let host: String
        if authority.hasPrefix("[") {
            guard let end = authority.firstIndex(of: "]") else { return false }
            host = String(authority[...end])
        } else {
            host = String(authority.split(separator: ":", omittingEmptySubsequences: false)[0])
        }
        return !host.isEmpty && (scheme == "https" || ["127.0.0.1", "localhost", "[::1]"].contains(host.lowercased()))
    }
}

/// An HTTP answer: the status, the body, and Retry-After in seconds when it was a number.
public struct HTTPAnswer: Sendable {
    public let status: Int, body: Data, retryAfterSeconds: Int64?
    public init(status: Int, body: Data, retryAfterSeconds: Int64?) {
        self.status = status; self.body = body; self.retryAfterSeconds = retryAfterSeconds
    }
}

/// How the core reaches ingest. Throws when there is no answer. It runs on the core's own queue, so it may block.
public protocol MonitorHTTP: Sendable {
    func post(_ url: String, body: Data) throws -> HTTPAnswer
    /// Uploads a screenshot's JPEG or a frames bundle with the installation token (monitor-v1, "attachments").
    func upload(_ url: String, body: Data, token: String, contentType: String) throws -> HTTPAnswer
}

extension MonitorHTTP {
    public func upload(_ url: String, body: Data, token: String, contentType: String) throws -> HTTPAnswer { try post(url, body: body) }
}

/// URLSession with 30 second timeouts, no cache, no cookies and no redirects (a redirect target never passed the
/// URL check). Certificate validation is the system's; nothing here relaxes it.
final class URLSessionMonitorHTTP: NSObject, MonitorHTTP, URLSessionTaskDelegate, @unchecked Sendable {
    private lazy var session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 30
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        c.httpCookieStorage = nil
        c.urlCache = nil
        return URLSession(configuration: c, delegate: self, delegateQueue: nil)
    }()

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }

    func post(_ url: String, body: Data) throws -> HTTPAnswer { try send(url, body, "application/json", nil) }

    func upload(_ url: String, body: Data, token: String, contentType: String) throws -> HTTPAnswer { try send(url, body, contentType, token) }

    private func send(_ url: String, _ body: Data, _ contentType: String, _ token: String?) throws -> HTTPAnswer {
        guard let u = URL(string: url) else { throw URLError(.badURL) }
        var req = URLRequest(url: u)
        req.httpMethod = "POST"
        req.httpBody = body
        req.setValue(contentType, forHTTPHeaderField: "Content-Type")
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        let done = DispatchSemaphore(value: 0)
        var result: Result<HTTPAnswer, Error> = .failure(URLError(.unknown))
        session.dataTask(with: req) { data, response, error in
            if let h = response as? HTTPURLResponse {
                let retry = (h.value(forHTTPHeaderField: "Retry-After")).flatMap { Int64($0.trimmingCharacters(in: .whitespaces)) }
                result = .success(HTTPAnswer(status: h.statusCode, body: (data ?? Data()).prefix(65_536), retryAfterSeconds: retry))
            } else {
                result = .failure(error ?? URLError(.badServerResponse))
            }
            done.signal()
        }.resume()
        done.wait()
        return try result.get()
    }
}

/// Files in the core's directory (monitor-v1, "Storage"), each written whole and renamed into place. Not
/// thread-safe: the core calls it on its own queue or under its lock.
final class Store {
    static let maxQueue = 1_000
    static let maxQueueBytes = 4 << 20
    static let maxAttachments = 5

    private let dir: URL
    private let queueDir: URL
    private let timeline: URL
    private let attachDir: URL
    private var queue: [String: Int] = [:]
    private(set) var queueBytes = 0
    private var sequence = 0
    var queueCount: Int { queue.count }

    init(dir: URL) {
        self.dir = dir
        queueDir = dir.appendingPathComponent("queue")
        timeline = dir.appendingPathComponent("timeline")
        attachDir = dir.appendingPathComponent("attachments")
        try? FileManager.default.createDirectory(at: queueDir, withIntermediateDirectories: true)
        for name in (try? FileManager.default.contentsOfDirectory(atPath: queueDir.path)) ?? [] {
            let f = queueDir.appendingPathComponent(name)
            if name.hasSuffix(".tmp") { try? FileManager.default.removeItem(at: f); continue }
            let n = ((try? FileManager.default.attributesOfItem(atPath: f.path))?[.size] as? Int) ?? 0
            queue[name] = n
            queueBytes += n
        }
    }

    func readJSON(_ name: String) -> [String: MJSON]? {
        (try? Data(contentsOf: dir.appendingPathComponent(name))).flatMap { try? MJSON.parse($0) }?.object
    }

    func writeJSON(_ name: String, _ value: [String: MJSON]) { atomic(dir.appendingPathComponent(name), MJSON.object(value).data) }

    func delete(_ name: String) { try? FileManager.default.removeItem(at: dir.appendingPathComponent(name)) }

    private func atomic(_ f: URL, _ data: Data) {
        try? data.write(to: f, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    /// Adds a queue entry, first evicting to stay within the limits: the oldest log, else the oldest record.
    /// Returns how many were evicted.
    func enqueue(time: Int64, id: String, kind: String, entry: [String: MJSON]) -> Int {
        let data = MJSON.object(entry).data
        var evicted = 0
        while !queue.isEmpty && (queue.count >= Store.maxQueue || queueBytes + data.count > Store.maxQueueBytes) {
            let names = queueNames()
            remove(names.first(where: { $0.hasSuffix("-l.json") }) ?? names[0])
            evicted += 1
        }
        let name = String(format: "%013lld-%06d-%@-%@.json", time, sequence % 1_000_000, id, String(kind.prefix(1)))
        sequence += 1
        atomic(queueDir.appendingPathComponent(name), data)
        queue[name] = data.count
        queueBytes += data.count
        return evicted
    }

    func queueNames() -> [String] { queue.keys.sorted() }

    func readEntry(_ name: String) -> [String: MJSON]? {
        (try? Data(contentsOf: queueDir.appendingPathComponent(name))).flatMap { try? MJSON.parse($0) }?.object
    }

    func remove(_ name: String) {
        if let n = queue.removeValue(forKey: name) { queueBytes -= n }
        try? FileManager.default.removeItem(at: queueDir.appendingPathComponent(name))
    }

    @discardableResult
    func clearQueue() -> Int {
        let n = queue.count
        queueNames().forEach(remove)
        return n
    }

    /// Keeps a screenshot (`ext` "jpg"), frames bundle ("frames") or app file ("file") as `<time>-<id>-<recordId>.<ext>`, at most
    /// `maxAttachments` of both: a new one replaces the oldest.
    func addAttachment(time: Int64, id: String, recordId: String, data: Data, ext: String = "jpg") {
        try? FileManager.default.createDirectory(at: attachDir, withIntermediateDirectories: true)
        attachmentNames().dropLast(Store.maxAttachments - 1).forEach(removeAttachment)
        atomic(attachDir.appendingPathComponent(String(format: "%013lld-%@-%@.%@", time, id, recordId, ext)), data)
    }

    /// Waiting screenshots, frame bundles and app files, oldest first.
    func attachmentNames() -> [String] {
        ((try? FileManager.default.contentsOfDirectory(atPath: attachDir.path)) ?? []).filter { $0.hasSuffix(".jpg") || $0.hasSuffix(".frames") || $0.hasSuffix(".file") || $0.hasSuffix(".replay") }.sorted()
    }

    func readAttachment(_ name: String) -> Data? { try? Data(contentsOf: attachDir.appendingPathComponent(name)) }

    func removeAttachment(_ name: String) { try? FileManager.default.removeItem(at: attachDir.appendingPathComponent(name)) }

    func clearAttachments() { attachmentNames().forEach(removeAttachment) }

    private static func crc(_ s: String) -> UInt32 {
        let d = Array(s.utf8)
        return UInt32(d.withUnsafeBufferPointer { zlib.crc32(0, $0.baseAddress, uInt($0.count)) })
    }

    private static func line(_ json: String) -> String { String(format: "%08x ", crc(json)) + json + "\n" }

    /// Appends timeline lines, each `<crc32 hex> <json>`.
    func appendTimeline(_ lines: [String]) {
        guard !lines.isEmpty else { return }
        let data = Data(lines.map(Store.line).joined().utf8)
        if let h = try? FileHandle(forWritingTo: timeline) {
            h.seekToEndOfFile()
            h.write(data)
            try? h.close()
        } else {
            atomic(timeline, data)
        }
    }

    func rewriteTimeline(_ lines: [String]) { atomic(timeline, Data(lines.map(Store.line).joined().utf8)) }

    func clearTimeline() { try? FileManager.default.removeItem(at: timeline) }

    /// The timeline's valid lines in order; a line whose checksum doesn't match is skipped.
    func readTimeline() -> [String] {
        guard let text = try? String(contentsOf: timeline, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { l in
            guard let sp = l.firstIndex(of: " "), let c = UInt32(l[..<sp], radix: 16) else { return nil }
            let json = String(l[l.index(after: sp)...])
            return c == Store.crc(json) ? json : nil
        }
    }

    static func randomBytes(_ n: Int) -> [UInt8] {
        var b = [UInt8](repeating: 0, count: n)
        _ = SecRandomCopyBytes(kSecRandomDefault, n, &b)
        return b
    }

    static func installationId() -> String {
        Data(randomBytes(16)).base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }

    /// A UUIDv7: 48 bits of Unix milliseconds, version 7, variant 10, random rest.
    static func uuid7(_ nowMs: Int64) -> String {
        var b = randomBytes(16)
        for i in 0..<6 { b[i] = UInt8(truncatingIfNeeded: nowMs >> (8 * (5 - i))) }
        b[6] = 0x70 | (b[6] & 0x0f)
        b[8] = 0x80 | (b[8] & 0x3f)
        let h = b.map { String(format: "%02x", $0) }.joined()
        let c = Array(h)
        return "\(String(c[0..<8]))-\(String(c[8..<12]))-\(String(c[12..<16]))-\(String(c[16..<20]))-\(String(c[20...]))"
    }
}
