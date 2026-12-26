import Flutter
import PatchPilotData
import PatchPilotStore
import UIKit

/// Forwards the store host API to PatchPilotStore. iOS has no in-app update flow, so the Play-only calls answer false.
final class StoreHost: PatchPilotStoreHostApi {
    private let configure: () throws -> PatchPilotData

    init(configure: @escaping () throws -> PatchPilotData) { self.configure = configure }

    func check() async throws -> StoreUpdateMessage? {
        do {
            return try await PatchPilotStore(data: configure()).check().map { StoreUpdateMessage(latestVersion: $0.latestVersion) }
        } catch let e as StoreCheckError {
            throw PigeonError(code: "store_check", message: e.code, details: nil)
        }
    }

    func startFlexible() async throws -> Bool { false }

    func startImmediate() async throws -> Bool { false }

    func completeUpdate() async throws {}

    func openStore() async throws -> Bool {
        let store = PatchPilotStore(data: try configure())
        return await MainActor.run {
            let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
                .first { $0.activationState == .foregroundActive }
            guard var top = scene?.keyWindow?.rootViewController else { return false }
            while let next = top.presentedViewController { top = next }
            return store.openStore(from: top)
        }
    }
}
