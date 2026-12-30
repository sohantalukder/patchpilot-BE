import Foundation

/// This SDK's version, sent with session reports. Keep it equal to the podspec's version.
let sdkVersion = "0.1.0"

extension PatchPilotData {
    /// Reports one app session to delivery-api (ADR-0039), for the dashboard's installations, reach, OS, SDK, app
    /// version and country charts. Call it once per launch, and only if your privacy policy covers it.
    ///
    /// It sends the IDs from the embedded file, the installation ID, the OS's major.minor version, this SDK's version
    /// and `appVersion` (default: the main bundle's CFBundleShortVersionString); the server keeps the country of the
    /// address, never the address. Returns true when delivery-api took it; never throws, and a failed report is dropped.
    @discardableResult
    public func reportSession(appVersion: String? = nil) async -> Bool {
        guard let (e, http, installation) = configuredSession(),
              let url = URL(string: "\(e.deliveryUrl)/v1/events") else { return false }
        let version = appVersion ?? (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
        let os = ProcessInfo.processInfo.operatingSystemVersion
        let body = Self.sessionBody(e, installation: installation, appVersion: version, os: "\(os.majorVersion).\(os.minorVersion)",
                                    now: Int64(Date().timeIntervalSince1970))
        return (try? await http.post(url, body: body, maxBytes: 4096))?.0 == 202
    }

    static func sessionBody(_ e: Embedded, installation: String, appVersion: String, os: String, now: Int64) -> Data {
        let valid = { (s: String, pattern: String) in s.range(of: pattern, options: .regularExpression) != nil ? s : nil }
        let event: [(String, Any?)] = [("id", UUID().uuidString.lowercased()), ("type", "session_start"), ("time", now)]
        return JSONWriter.write([
            ("protocol", Int64(1)), ("organizationId", e.organizationId), ("appId", e.appId), ("platform", e.platform),
            ("channel", e.channel), ("installationId", installation),
            ("osVersion", valid(os, #"^[0-9]{1,3}(\.[0-9]{1,3})?$"#)), ("sdkVersion", sdkVersion),
            ("appVersion", valid(appVersion, #"^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$"#)),
            ("events", [event] as [Any?]),
        ] as [(String, Any?)])
    }
}
