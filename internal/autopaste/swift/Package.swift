// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Autopaste",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Autopaste", type: .dynamic, targets: ["Autopaste"])],
    dependencies: [],
    targets: [
        .target(name: "Autopaste"),
    ],
    swiftLanguageModes: [.v5]
)
