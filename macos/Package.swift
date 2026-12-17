// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "SalterMenuBar",
    defaultLocalization: "tr",
    platforms: [
        .macOS(.v14),
    ],
    products: [
        .library(name: "SalterCore", targets: ["SalterCore"]),
        .executable(name: "SalterMenuBar", targets: ["SalterMenuBar"]),
    ],
    targets: [
        .target(
            name: "SalterCore",
            path: "Sources/SalterCore"
        ),
        .executableTarget(
            name: "SalterMenuBar",
            dependencies: ["SalterCore"],
            path: "Sources/SalterMenuBar"
        ),
        .testTarget(
            name: "SalterCoreTests",
            dependencies: ["SalterCore"],
            path: "Tests/SalterCoreTests"
        ),
    ]
)
