package dev.patchpilot.demo.shared

import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.create

/** The SDK built from the app bundle's PatchPilotData.embedded.json; call once. */
fun createDemoData(): DemoData = DemoData(PatchPilotData.create())
