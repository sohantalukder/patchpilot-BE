package dev.patchpilot.demo.shared

import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.create
import dev.patchpilot.store.StoreUpdates
import platform.UIKit.UIViewController

/** The SDK built from the app bundle's PatchPilotData.embedded.json; call once. */
fun createDemoData(): DemoData = DemoData(PatchPilotData.create())

/** Shows the App Store page named by `appStoreId` in the embedded file; false when it has none. */
fun openStore(demo: DemoData, from: UIViewController): Boolean = StoreUpdates(demo.data).openStore(from)
