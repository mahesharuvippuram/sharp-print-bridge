// swift-tools-version:5.9
import PackageDescription

// Only Apple's Command Line Tools (no Xcode) are on the build Mac, and
// `swift test` cannot run XCTest/Swift Testing there. Tests are therefore a
// plain executable: `swift run SetupCoreChecks` (exit code 1 on any failure).
let package = Package(
    name: "SharpPrinterSetup",
    platforms: [.macOS(.v13)],
    targets: [
        .target(name: "SetupCore"),
        .executableTarget(name: "SharpPrinterSetup", dependencies: ["SetupCore"]),
        .executableTarget(name: "SetupCoreChecks", dependencies: ["SetupCore"]),
    ]
)
