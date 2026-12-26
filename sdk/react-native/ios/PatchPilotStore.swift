import Foundation
import StoreKit
import UIKit

/// Store update prompts for React Native on iOS: `/v1/store/check`, then the app's App Store page. iOS has no in-app
/// update flow; the app decides whether and when to show anything.
extension PatchPilot {
    /// `{latestVersion, priority, stalenessDays}` when PatchPilot knows a newer store build, else nil; or an error code.
    @objc public func checkStore(completion: @escaping ([String: Any]?, String?) -> Void) {
        guard let e = engine else { return completion(nil, "disabled") }
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
        queue.async {
            do {
                let s = try StoreCheck.run(URLSessionHTTP(), e.embedded, installedVersion: version)
                guard s.status == "update_available", let latest = s.latestVersion else { return completion(nil, nil) }
                completion(["latestVersion": latest, "priority": NSNull(), "stalenessDays": NSNull()], nil)
            } catch let f as Fail {
                completion(nil, f.code)
            } catch {
                completion(nil, "network")
            }
        }
    }

    /// Presents the App Store page for `appStoreId` (the app's own ID, never one from the server) over the top view
    /// controller, falling back to the App Store app. False without an ID or a window.
    @objc public func openStore(appStoreId: String?, completion: @escaping (Bool) -> Void) {
        guard let raw = appStoreId, raw.range(of: "^[1-9][0-9]{0,19}$", options: .regularExpression) != nil, let id = Int64(raw) else {
            return completion(false)
        }
        DispatchQueue.main.async {
            let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first { $0.activationState == .foregroundActive }
            guard var top = scene?.keyWindow?.rootViewController else { return completion(false) }
            while let next = top.presentedViewController { top = next }
            let store = SKStoreProductViewController()
            store.delegate = StoreDismiss.shared
            store.loadProduct(withParameters: [SKStoreProductParameterITunesItemIdentifier: NSNumber(value: id)]) { loaded, _ in
                guard !loaded else { return }
                DispatchQueue.main.async {
                    store.dismiss(animated: true)
                    if let url = URL(string: "itms-apps://apps.apple.com/app/id\(id)") { UIApplication.shared.open(url) }
                }
            }
            top.present(store, animated: true)
            completion(true)
        }
    }
}

/// Dismisses the store page when the user taps Done.
private final class StoreDismiss: NSObject, SKStoreProductViewControllerDelegate {
    static let shared = StoreDismiss()

    func productViewControllerDidFinish(_ viewController: SKStoreProductViewController) {
        viewController.dismiss(animated: true)
    }
}
