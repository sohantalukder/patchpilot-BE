// swift-tools-version:5.9
// PatchPilot data SDK: signed remote config, feature flags and resource files for native iOS apps, plus
// PatchPilotStore, the App Store update prompt on top of it, and PatchPilotMonitor, app monitoring (ADR-0036),
// which depends on neither.
import PackageDescription

let package = Package(
    name: "PatchPilotData",
    platforms: [.iOS(.v16), .macOS(.v13)],
    products: [
        .library(name: "PatchPilotData", targets: ["PatchPilotData"]),
        .library(name: "PatchPilotStore", targets: ["PatchPilotStore"]),
        .library(name: "PatchPilotMonitor", targets: ["PatchPilotMonitor"]),
    ],
    targets: [
        .target(name: "PatchPilotData"),
        .target(name: "PatchPilotStore", dependencies: ["PatchPilotData"]),
        .testTarget(name: "PatchPilotDataTests", dependencies: ["PatchPilotData"]),
        .testTarget(name: "PatchPilotStoreTests", dependencies: ["PatchPilotStore"]),
        .target(name: "PatchPilotMonitor", linkerSettings: [.linkedLibrary("z")]),
        .testTarget(name: "PatchPilotMonitorTests", dependencies: ["PatchPilotMonitor"]),
    ]
)
