// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Biounlock",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Biounlock", type: .dynamic, targets: ["Biounlock"])],
    dependencies: [],
    targets: [
        .target(name: "Biounlock"),
    ],
    swiftLanguageModes: [.v5]
)
