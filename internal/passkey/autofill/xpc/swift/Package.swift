// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Xpc",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Xpc", type: .dynamic, targets: ["Xpc"])],
    dependencies: [],
    targets: [
        .target(name: "Xpc"),
    ],
    swiftLanguageModes: [.v5]
)
