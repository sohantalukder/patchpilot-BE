import Foundation

/// URLSession with timeouts, no cache, no cookies, no redirects (a redirect could leave https) and streamed,
/// size-capped bodies. Calls block; the engine runs them on its own queue.
final class URLSessionHTTP: NSObject, HTTPClient, URLSessionDataDelegate {
    private lazy var session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 20
        c.timeoutIntervalForResource = 300
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        c.httpCookieStorage = nil
        return URLSession(configuration: c, delegate: self, delegateQueue: nil)
    }()

    private final class Pending {
        let done = DispatchSemaphore(value: 0)
        var status = 0
        var error: Error?
        let onData: (Data) throws -> Void
        init(onData: @escaping (Data) throws -> Void) { self.onData = onData }
    }

    private var pending: [Int: Pending] = [:]
    private let lock = NSLock()

    func postJSON(_ url: String, body: Data, maxBytes: Int) throws -> (Int, Data) {
        guard let u = URL(string: url) else { throw Fail("url") }
        var req = URLRequest(url: u)
        req.httpMethod = "POST"
        req.httpBody = body
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        var out = Data()
        let status = try run(req) { chunk in
            guard out.count + chunk.count <= maxBytes else { throw Fail("parse") }
            out.append(chunk)
        }
        return (status, out)
    }

    func get(_ url: String, chunk: (Data) throws -> Void) throws {
        guard let u = URL(string: url) else { throw Fail("url") }
        try withoutActuallyEscaping(chunk) { c in
            var bad = false
            let status = try run(URLRequest(url: u)) { data in
                if bad { return }
                try c(data)
            }
            bad = status != 200
            if bad { throw Fail("http_\(status)") }
        }
    }

    private func run(_ req: URLRequest, onData: @escaping (Data) throws -> Void) throws -> Int {
        let task = session.dataTask(with: req)
        let p = Pending(onData: onData)
        lock.lock(); pending[task.taskIdentifier] = p; lock.unlock()
        task.resume()
        p.done.wait()
        lock.lock(); pending[task.taskIdentifier] = nil; lock.unlock()
        if let e = p.error { throw e }
        return p.status
    }

    private func entry(_ task: URLSessionTask) -> Pending? {
        lock.lock(); defer { lock.unlock() }
        return pending[task.taskIdentifier]
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse,
                    completionHandler: @escaping (URLSession.ResponseDisposition) -> Void) {
        entry(dataTask)?.status = (response as? HTTPURLResponse)?.statusCode ?? 0
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        guard let p = entry(dataTask), p.error == nil else { return }
        do { try p.onData(data) } catch {
            p.error = error
            dataTask.cancel()
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard let p = entry(task) else { return }
        if p.error == nil, let error { p.error = error }
        p.done.signal()
    }
}
