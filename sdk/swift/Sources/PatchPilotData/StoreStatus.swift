import Foundation

/// delivery-api's answer to `POST /v1/store/check` (ADR-0031): whether the store has a newer build than this one.
///
/// `status` is `update_available`, `up_to_date` or `unknown`. PatchPilotStore turns it into an update prompt; most
/// apps use that instead.
public struct StoreStatus: Equatable, Sendable {
    public let status: String
    public let latestVersion: String?
    /// Play's in-app update priority (Android only).
    public let priority: Int?

    public init(status: String, latestVersion: String?, priority: Int?) {
        self.status = status
        self.latestVersion = latestVersion
        self.priority = priority
    }
}

/// Why a store check failed: `not_configured`, `network`, `http_<status>`, `parse` or `url`.
public struct StoreCheckError: Error, Equatable {
    public let code: String
}

extension PatchPilotData {
    /// The numeric App Store ID from the embedded file, or nil when it has none.
    public var appStoreId: String? { configuredStore()?.0.appStoreId }

    /// Asks delivery-api whether the store has a newer build than `installedVersion` (default: the main bundle's
    /// CFBundleShortVersionString). A 503 answers `unknown`; other failures throw ``StoreCheckError``.
    public func storeStatus(installedVersion: String? = nil) async throws -> StoreStatus {
        guard let (e, http) = configuredStore() else { throw StoreCheckError(code: "not_configured") }
        let version = installedVersion ?? (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
        let body = JSONWriter.write([
            ("protocol", Int64(1)), ("organizationId", e.organizationId), ("appId", e.appId), ("platform", e.platform),
            ("installedVersion", version),
        ] as [(String, Any?)])
        do {
            guard let url = URL(string: "\(e.deliveryUrl)/v1/store/check") else { throw Fail("url") }
            let status: Int, data: Data
            do { (status, data) = try await http.post(url, body: body, maxBytes: 4096) } catch let f as Fail { throw f } catch { throw Fail("network") }
            guard status == 200 || status == 503 else { throw Fail("http_\(status)") }
            guard case .object(let o) = try JSONReader.parse(data) else { throw Fail("parse") }
            let s = try o["status"].need().str()
            guard ["update_available", "up_to_date", "unknown"].contains(s) else { throw Fail("parse") }
            let priority = try o["priority"].map { try $0.int() }
            if let p = priority, !(0...5).contains(p) { throw Fail("parse") }
            return StoreStatus(status: s, latestVersion: try o["latestVersion"].map { try $0.str() }, priority: priority.map(Int.init))
        } catch let f as Fail {
            throw StoreCheckError(code: f.code)
        }
    }
}
