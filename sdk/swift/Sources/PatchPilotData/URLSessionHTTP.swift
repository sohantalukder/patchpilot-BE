import Foundation

/// URLSession with timeouts, no cache, no cookies and no redirects (a redirect could leave https). Bodies are
/// streamed and capped.
final class URLSessionHTTP: NSObject, DataHTTP, URLSessionTaskDelegate, @unchecked Sendable {
    /// Tests put a stub URLProtocol first; apps never set it.
    private let stubs: [AnyClass]

    init(stubs: [AnyClass] = []) { self.stubs = stubs }

    private lazy var session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.protocolClasses = stubs + (c.protocolClasses ?? [])
        c.timeoutIntervalForRequest = 20
        c.timeoutIntervalForResource = 300
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        c.httpCookieStorage = nil
        c.urlCache = nil
        return URLSession(configuration: c, delegate: self, delegateQueue: nil)
    }()

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest) async -> URLRequest? { nil }

    func post(_ url: URL, body: Data, maxBytes: Int) async throws -> (Int, Data) {
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.httpBody = body
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        let (bytes, response) = try await session.bytes(for: req)
        var out = Data()
        for try await b in bytes {
            guard out.count < maxBytes else { throw Fail("parse") }
            out.append(b)
        }
        return ((response as? HTTPURLResponse)?.statusCode ?? 0, out)
    }

    func download(_ url: URL, to file: URL, maxBytes: Int64) async throws {
        let (bytes, response) = try await session.bytes(from: url)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else { throw Fail("http_\(status)") }
        guard response.expectedContentLength <= maxBytes else { throw Fail("digest") }
        FileManager.default.createFile(atPath: file.path, contents: nil)
        let out = try FileHandle(forWritingTo: file)
        defer { try? out.close() }
        var n: Int64 = 0
        var buf = Data()
        buf.reserveCapacity(64 << 10)
        for try await b in bytes {
            n += 1
            guard n <= maxBytes else { throw Fail("digest") }
            buf.append(b)
            if buf.count == 64 << 10 { try out.write(contentsOf: buf); buf.removeAll(keepingCapacity: true) }
        }
        try out.write(contentsOf: buf)
        try out.synchronize()
    }
}
