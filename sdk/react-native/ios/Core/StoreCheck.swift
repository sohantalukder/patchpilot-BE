import Foundation

/// delivery-api's answer to `POST /v1/store/check` (ADR-0031): `update_available`, `up_to_date` or `unknown`.
public struct StoreStatus: Equatable {
    public let status: String
    public let latestVersion: String?
    public let priority: Int64?
}

public enum StoreCheck {
    /// One check for the store build `installedVersion` (CFBundleShortVersionString). A 503 is an answer
    /// (`unknown`); other failures throw.
    public static func run(_ http: HTTPClient, _ e: Embedded, installedVersion: String) throws -> StoreStatus {
        let body = JSONWriter.write([
            ("protocol", Int64(1)), ("organizationId", e.organizationId), ("appId", e.appId), ("platform", e.platform),
            ("installedVersion", installedVersion),
        ] as [(String, Any?)])
        let (status, data) = try http.postJSON("\(e.deliveryUrl)/v1/store/check", body: body, maxBytes: 4096)
        guard status == 200 || status == 503 else { throw Fail("http_\(status)") }
        guard case .object(let o) = try JSONReader.parse(data) else { throw Fail("parse") }
        let s = try o["status"].need().str()
        guard ["update_available", "up_to_date", "unknown"].contains(s) else { throw Fail("parse") }
        let priority = try o["priority"].map { try $0.int() }
        if let p = priority, !(0...5).contains(p) { throw Fail("parse") }
        return StoreStatus(status: s, latestVersion: try o["latestVersion"].map { try $0.str() }, priority: priority)
    }
}
