import Shared
import SwiftUI

@main
struct iOSApp: App {
    /// The shared Kotlin module over the PatchPilot data SDK, built once from the bundle's embedded file.
    private let demo = DemoDataIosKt.createDemoData()

    var body: some Scene {
        WindowGroup { ContentView(demo: demo) }
    }
}
