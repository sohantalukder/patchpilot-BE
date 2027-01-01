import Foundation

extension PatchPilotMonitor {
    /// `session.data(for:)` that records the call as an `http.client` span in the current trace (ADR-0045). The URL's
    /// query and fragment are never recorded.
    public static func data(for request: URLRequest, session: URLSession = .shared) async throws -> (Data, URLResponse) {
        let start = Date()
        do {
            let (data, response) = try await session.data(for: request)
            record(request, start, status: (response as? HTTPURLResponse)?.statusCode, failure: nil)
            return (data, response)
        } catch {
            record(request, start, status: nil, failure: failure(of: error))
            throw error
        }
    }

    static func failure(of error: Error) -> String {
        switch (error as? URLError)?.code {
        case .cancelled?: return "cancelled"
        case .timedOut?: return "timeout"
        default: return "error"
        }
    }

    private static func record(_ request: URLRequest, _ start: Date, status: Int?, failure: String?) {
        let url = request.url
        recordHttp(method: request.httpMethod ?? "GET", host: url?.host, path: url?.path ?? "/", status: status,
                   startMs: Int64(start.timeIntervalSince1970 * 1000), durationMs: Int64(Date().timeIntervalSince(start) * 1000), failure: failure)
    }
}
