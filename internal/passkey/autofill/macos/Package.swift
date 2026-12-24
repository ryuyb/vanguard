// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "PasskeyAutoFill",
    platforms: [.macOS(.v14)],
    products: [
        .library(name: "PasskeyAutoFill", targets: ["PasskeyAutoFill"]),
    ],
    targets: [
        .target(name: "PasskeyAutoFill"),
        .testTarget(name: "PasskeyAutoFillTests", dependencies: ["PasskeyAutoFill"]),
    ],
    swiftLanguageModes: [.v5]
)
