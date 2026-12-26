// swift-tools-version: 5.9
// The Flutter side of the PatchPilot data SDK. It depends on the Swift SDK in this repository by path
// (sdk/swift, reached through the PatchPilotData symlink so it resolves from Flutter's plugin symlink too), which isn't published yet.

import PackageDescription

let package = Package(
    name: "patchpilot_data",
    platforms: [
        .iOS("16.0")
    ],
    products: [
        .library(name: "patchpilot-data", targets: ["patchpilot_data"])
    ],
    dependencies: [
        .package(name: "FlutterFramework", path: "../FlutterFramework"),
        .package(path: "PatchPilotData"),
    ],
    targets: [
        .target(
            name: "patchpilot_data",
            dependencies: [
                .product(name: "FlutterFramework", package: "FlutterFramework"),
                .product(name: "PatchPilotData", package: "PatchPilotData"),
                .product(name: "PatchPilotStore", package: "PatchPilotData"),
            ]
        )
    ]
)
