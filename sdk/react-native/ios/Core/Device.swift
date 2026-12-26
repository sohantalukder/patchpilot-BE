import Foundation

/// This SDK's version; event batches carry it. Keep it equal to package.json's version (EngineTests checks).
public let sdkVersion = "0.2.0"

/// What an event batch may say about the device (ADR-0017 amendment, insights slice 6): the OS version, cut to
/// major.minor, and the SDK version. Never the device model, an IP address or free text.
public struct DeviceInfo: Equatable {
    public let osVersion: String?
    public let sdkVersion: String?

    public init(osVersion: String? = nil, sdkVersion: String? = nil) {
        self.osVersion = osVersion
        self.sdkVersion = sdkVersion
    }

    /// "18.2.1" becomes "18.2" and "17" stays "17"; anything that doesn't start with a number is dropped.
    public static func majorMinor(_ raw: String?) -> String? {
        guard let raw, let r = raw.range(of: #"^\d{1,3}(\.\d{1,3})?"#, options: .regularExpression) else { return nil }
        return String(raw[r])
    }
}
