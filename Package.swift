// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Halyard",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [.library(name: "Halyard", targets: ["Halyard"])],
    targets: [
        .target(name: "Halyard", path: "swift/Sources/Halyard"),
        .testTarget(name: "HalyardTests", dependencies: ["Halyard"], path: "swift/Tests/HalyardTests"),
    ]
)
