import Foundation

// App Extension / XPC service entry point. Xcode links an app extension with
// `-e _NSExtensionMain`; when building with swiftc outside Xcode the same
// Foundation entry point is called from main. It reads NSExtension from
// Info.plist and hands control to the principal class.
@_silgen_name("NSExtensionMain")
private func NSExtensionMain(_ argc: Int32, _ argv: UnsafeMutablePointer<UnsafeMutablePointer<CChar>?>?) -> Int32

_ = NSExtensionMain(CommandLine.argc, CommandLine.unsafeArgv)
