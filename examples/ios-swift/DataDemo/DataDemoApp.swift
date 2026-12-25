import PatchPilotData
import SwiftUI

@main
struct DataDemoApp: App {
    init() {
        // Reads PatchPilotData.embedded.json from the bundle; a missing or bad file is a build mistake.
        try! PatchPilotData.shared.configure()
    }

    var body: some Scene {
        WindowGroup { ContentView() }
    }
}
