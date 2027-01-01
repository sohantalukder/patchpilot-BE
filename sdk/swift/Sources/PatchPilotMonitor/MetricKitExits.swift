#if canImport(MetricKit) && os(iOS)
import Foundation
import MetricKit

/// Hands MetricKit's crash and hang diagnostics of past processes to the core (ADR-0054). iOS 14 and later.
@available(iOS 14.0, *)
final class MetricKitExits: NSObject, MXMetricManagerSubscriber {
    static let shared = MetricKitExits()

    private var take: ((Data, Set<String>) -> Void)?

    func start(_ take: @escaping (Data, Set<String>) -> Void) {
        self.take = take
        MXMetricManager.shared.add(self)
    }

    func didReceive(_ payloads: [MXDiagnosticPayload]) {
        let own = Self.appBinaries()
        for p in payloads { take?(p.jsonRepresentation(), own) }
    }

    /// The app's executable and the frameworks embedded in its bundle: the binaries whose frames are the app's own code.
    static func appBinaries() -> Set<String> {
        var out: Set<String> = []
        if let exe = Bundle.main.infoDictionary?["CFBundleExecutable"] as? String { out.insert(exe) }
        if let dir = Bundle.main.privateFrameworksPath, let items = try? FileManager.default.contentsOfDirectory(atPath: dir) {
            for item in items where item.hasSuffix(".framework") { out.insert(String(item.dropLast(".framework".count))) }
        }
        return out
    }
}
#endif
