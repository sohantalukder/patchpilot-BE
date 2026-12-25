// swift-tools-version:5.9
// PatchPilot data SDK: signed remote config, feature flags and resource files for native iOS apps.
import PackageDescription

let package = Package(
    name: "PatchPilotData",
    platforms: [.iOS(.v16), .macOS(.v13)],
    products: [.library(name: "PatchPilotData", targets: ["PatchPilotData"])],
    targets: [
        .target(name: "PatchPilotData"),
        .testTarget(name: "PatchPilotDataTests", dependencies: ["PatchPilotData"]),
    ]
)
