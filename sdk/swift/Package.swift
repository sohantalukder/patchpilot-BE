// swift-tools-version:5.9
// PatchPilot data SDK: signed remote config, feature flags and resource files for native iOS apps, plus
// PatchPilotStore, the App Store update prompt on top of it.
import PackageDescription

let package = Package(
    name: "PatchPilotData",
    platforms: [.iOS(.v16), .macOS(.v13)],
    products: [
        .library(name: "PatchPilotData", targets: ["PatchPilotData"]),
        .library(name: "PatchPilotStore", targets: ["PatchPilotStore"]),
    ],
    targets: [
        .target(name: "PatchPilotData"),
        .target(name: "PatchPilotStore", dependencies: ["PatchPilotData"]),
        .testTarget(name: "PatchPilotDataTests", dependencies: ["PatchPilotData"]),
        .testTarget(name: "PatchPilotStoreTests", dependencies: ["PatchPilotStore"]),
    ]
)
