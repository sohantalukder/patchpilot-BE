import Shared
import SwiftUI

@main
struct iOSApp: App {
    /// The shared Kotlin module over the PatchPilot data SDK, built once from the bundle's embedded file.
    private let demo: DemoData

    init() {
        let demo = DemoDataIosKt.createDemoData()
        self.demo = demo
        // One session report per launch, for the dashboard's insights (ADR-0039).
        Task { _ = try? await demo.reportSession() }
    }

    var body: some Scene {
        WindowGroup { ContentView(demo: demo) }
    }
}
