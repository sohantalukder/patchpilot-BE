// swift-tools-version:5.9
// The SDK's protocol core as a package of its own, so its tests run with `swift test` on macOS.
// The CocoaPods build compiles the same Core/ files into the React Native module.
import PackageDescription

let package = Package(
    name: "PatchPilotCore",
    platforms: [.macOS(.v13), .iOS(.v15)],
    products: [.library(name: "PatchPilotCore", targets: ["PatchPilotCore"])],
    targets: [
        .target(name: "PatchPilotCore", path: "Core"),
        .testTarget(name: "CoreTests", dependencies: ["PatchPilotCore"], path: "Tests/CoreTests"),
    ]
)
