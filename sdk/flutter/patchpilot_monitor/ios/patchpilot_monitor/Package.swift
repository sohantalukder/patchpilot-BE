// swift-tools-version: 5.9
// The Flutter side of the PatchPilot monitor SDK. It depends on the Swift SDK in this repository by path
// (sdk/swift, reached through the PatchPilotData symlink so it resolves from Flutter's plugin symlink too, and so
// patchpilot_data's link to the same package has the same identity), which isn't published yet.

import PackageDescription

let package = Package(
    name: "patchpilot_monitor",
    platforms: [
        .iOS("16.0")
    ],
    products: [
        .library(name: "patchpilot-monitor", targets: ["patchpilot_monitor"])
    ],
    dependencies: [
        .package(name: "FlutterFramework", path: "../FlutterFramework"),
        .package(path: "PatchPilotData"),
    ],
    targets: [
        .target(
            name: "patchpilot_monitor",
            dependencies: [
                .product(name: "FlutterFramework", package: "FlutterFramework"),
                .product(name: "PatchPilotMonitor", package: "PatchPilotData"),
            ]
        )
    ]
)
