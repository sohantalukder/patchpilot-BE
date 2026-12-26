import Foundation
import PatchPilotData
#if canImport(UIKit) && canImport(StoreKit)
import StoreKit
import UIKit
#endif

/// A newer App Store build the app may offer.
public struct StoreUpdate: Equatable, Sendable {
    public let latestVersion: String
}

/// App Store update prompts. Apple has no "latest version" API, so ``check()`` asks PatchPilot (`/v1/store/check`), and
/// ``openStore(from:)`` shows the app's own App Store page, named by `appStoreId` in PatchPilotData.embedded.json, never
/// by the server's answer. Showing a prompt, and when, is up to the app: nothing here blocks it or forces an update.
public final class PatchPilotStore: @unchecked Sendable {
    private let status: @Sendable () async throws -> StoreStatus
    private let appStoreId: @Sendable () -> String?

    /// Uses a configured ``PatchPilotData`` (call its `configure()` first).
    public convenience init(data: PatchPilotData = .shared) {
        self.init(status: { try await data.storeStatus() }, appStoreId: { data.appStoreId })
    }

    init(status: @escaping @Sendable () async throws -> StoreStatus, appStoreId: @escaping @Sendable () -> String?) {
        self.status = status
        self.appStoreId = appStoreId
    }

    /// A newer store build, or nil. Throws `StoreCheckError` when the check fails.
    public func check() async throws -> StoreUpdate? {
        let s = try await status()
        guard s.status == "update_available", let v = s.latestVersion else { return nil }
        return StoreUpdate(latestVersion: v)
    }

    #if canImport(UIKit) && canImport(StoreKit)
    private let dismiss = Dismiss()

    /// Presents the App Store page over `from`, falling back to the App Store app if the page can't load. False when
    /// the embedded file has no `appStoreId`.
    @MainActor @discardableResult
    public func openStore(from: UIViewController) -> Bool {
        guard let raw = appStoreId(), let id = Int64(raw) else { return false }
        let store = SKStoreProductViewController()
        store.delegate = dismiss
        store.loadProduct(withParameters: [SKStoreProductParameterITunesItemIdentifier: NSNumber(value: id)]) { loaded, _ in
            guard !loaded else { return }
            DispatchQueue.main.async {
                store.dismiss(animated: true)
                if let url = URL(string: "itms-apps://apps.apple.com/app/id\(id)") { UIApplication.shared.open(url) }
            }
        }
        from.present(store, animated: true)
        return true
    }

    private final class Dismiss: NSObject, SKStoreProductViewControllerDelegate {
        func productViewControllerDidFinish(_ viewController: SKStoreProductViewController) {
            viewController.dismiss(animated: true)
        }
    }
    #endif
}
