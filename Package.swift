// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Halyard",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "Halyard", targets: ["Halyard"]),
        .library(name: "HalyardSettings", targets: ["HalyardSettings"]),
        .library(name: "HalyardUI", targets: ["HalyardUI"]),
    ],
    targets: [
        .target(name: "HalyardSettings", path: "swift/Sources/HalyardSettings"),
        .testTarget(name: "HalyardSettingsTests", dependencies: ["HalyardSettings"], path: "swift/Tests/HalyardSettingsTests"),
        .target(name: "Halyard", path: "swift/Sources/Halyard", exclude: ["GLOSSARY.md"]),
        .target(name: "HalyardUI", dependencies: ["Halyard"], path: "swift/Sources/HalyardUI", exclude: ["GLOSSARY.md"]),
        .testTarget(name: "HalyardTests", dependencies: ["Halyard", "HalyardUI"], path: "swift/Tests/HalyardTests"),
    ]
)
