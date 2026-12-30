import PatchPilotData
import SwiftUI

@main
struct DataDemoApp: App {
    init() {
        // Reads PatchPilotData.embedded.json from the bundle; a missing or bad file is a build mistake.
        try! PatchPilotData.shared.configure()
        // One session report per launch, for the dashboard's insights (ADR-0039).
        Task { await PatchPilotData.shared.reportSession() }
    }

    var body: some Scene {
        WindowGroup { ContentView() }
    }
}
