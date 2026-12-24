import Foundation
import Security

// The main-app side of the passkey AutoFill XPC service: the Swift
// PasskeyAutoFill.appex connects to it by Mach service name; every request
// is handed to Go (internal/passkey/autofill/xpc), which forwards it to
// autofill.Service and the app's vault.

/// The private XPC contract between the extension and the main app. Keep the
/// method names and JSON payloads in step with
/// internal/passkey/autofill/macos/Sources/PasskeyAutoFill/XPCLink.swift.
@objc protocol PasskeyAutoFillHostProtocol {
    func listIdentities(rpID: String, reply: @escaping (Data?, NSError?) -> Void)
    func register(request: Data, reply: @escaping (Data?, NSError?) -> Void)
    func assert(request: Data, reply: @escaping (Data?, NSError?) -> Void)
    func assertWithoutUI(request: Data, reply: @escaping (Data?, NSError?) -> Void)
}

let passkeyAutoFillServiceName = "com.ryuyb.vanguard.passkey-autofill"
let passkeyAutoFillExtensionBundleID = "com.ryuyb.vanguard.passkey-autofill"

// The error codes match PasskeyAutoFillError in the extension package.
private let passkeyXPCErrorDomain = "com.ryuyb.vanguard.passkey-autofill"

private let passkeyXPCErrorCodes: [String: Int] = [
    "userCanceled": 1,
    "userInteractionRequired": 2,
    "credentialIdentityNotFound": 3,
    "matchedExcludedCredential": 4,
    "notSupported": 5,
    "invalidRequest": 6,
    "failed": 7,
]

private func xpcError(code: String) -> NSError {
    NSError(domain: passkeyXPCErrorDomain, code: passkeyXPCErrorCodes[code] ?? 7)
}

func makeListener() throws -> any Listener {
    NativeListener()
}

final class NativeListener: Listener, @unchecked Sendable {
    private var listener: NSXPCListener?
    private var connection: HostConnection?

    func start(respond: @escaping @Sendable (Request) -> Response) throws {
        try stop()
        let host = HostConnection(respond: respond)
        host.requirement = Self.extensionRequirement()
        let l = NSXPCListener(machServiceName: passkeyAutoFillServiceName)
        l.delegate = host
        l.resume()
        listener = l
        connection = host
    }

    func stop() throws {
        listener?.invalidate()
        listener = nil
        connection = nil
    }

    // extensionRequirement is the code signing requirement every connecting
    // process must satisfy: the designated requirement of the extension
    // embedded in this app. For a Developer ID build that pins Apple's
    // anchor, the team and the bundle identifier; for an ad-hoc build it is
    // the cdhash of that exact build, so no other local process can connect.
    // When the extension cannot be read the stricter identifier+anchor
    // requirement is used.
    static func extensionRequirement() -> String {
        let appex = Bundle.main.bundleURL
            .appendingPathComponent("Contents/PlugIns/PasskeyAutoFill.appex")
        if let req = designatedRequirement(of: appex) {
            return req
        }
        return "anchor apple generic and identifier \"\(passkeyAutoFillExtensionBundleID)\""
    }

    private static func designatedRequirement(of bundle: URL) -> String? {
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(bundle as CFURL, [], &code) == errSecSuccess,
              let code else { return nil }
        var requirement: SecRequirement?
        guard SecCodeCopyDesignatedRequirement(code, [], &requirement) == errSecSuccess,
              let requirement else { return nil }
        var text: CFString?
        guard SecRequirementCopyString(requirement, [], &text) == errSecSuccess,
              let text else { return nil }
        let s = text as String
        return s.isEmpty ? nil : s
    }
}

// HostConnection is the NSXPCListenerDelegate and exported object: it sends
// each request to the Go handler, which runs off the main thread.
final class HostConnection: NSObject, NSXPCListenerDelegate, PasskeyAutoFillHostProtocol, @unchecked Sendable {
    let respond: @Sendable (Request) -> Response
    var requirement = ""

    init(respond: @escaping @Sendable (Request) -> Response) {
        self.respond = respond
    }

    func listener(_ listener: NSXPCListener, shouldAcceptNewConnection newConnection: NSXPCConnection) -> Bool {
        newConnection.setCodeSigningRequirement(requirement)
        newConnection.exportedInterface = NSXPCInterface(with: PasskeyAutoFillHostProtocol.self)
        newConnection.exportedObject = self
        newConnection.resume()
        return true
    }

    private func handle(_ op: String, payload: Data, reply: @escaping (Data?, NSError?) -> Void) {
        let r = respond(Request(op: op, payload: payload))
        if !r.errorCode.isEmpty {
            reply(nil, xpcError(code: r.errorCode))
            return
        }
        reply(r.data, nil)
    }

    func listIdentities(rpID: String, reply: @escaping (Data?, NSError?) -> Void) {
        let payload = (try? JSONEncoder().encode(rpID)) ?? Data()
        handle("listIdentities", payload: payload, reply: reply)
    }

    func register(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        handle("register", payload: request, reply: reply)
    }

    func assert(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        handle("assert", payload: request, reply: reply)
    }

    func assertWithoutUI(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        handle("assertWithoutUI", payload: request, reply: reply)
    }
}
