import Foundation

/// The private XPC contract between the AutoFill extension and the Vanguard
/// main app. The extension never decrypts the vault: it sends the request
/// (relying party, client data hash, allowed credential IDs, UV preference)
/// and receives only the assertion/attestation material it forwards to the
/// system. The main app owns authorization (Touch ID) and vault decryption.
@objc public protocol PasskeyAutoFillXPCProtocol {
    func listIdentities(rpID: String, reply: @escaping (Data?, NSError?) -> Void)
    func register(request: Data, reply: @escaping (Data?, NSError?) -> Void)
    func assert(request: Data, reply: @escaping (Data?, NSError?) -> Void)
    func assertWithoutUI(request: Data, reply: @escaping (Data?, NSError?) -> Void)
}

private let passkeyXPCErrorDomain = "com.ryuyb.vanguard.passkey-autofill"

private enum PasskeyXPCErrorCode: Int {
    case userCanceled = 1
    case userInteractionRequired = 2
    case credentialNotFound = 3
    case excludedCredential = 4
    case notSupported = 5
    case invalidRequest = 6
    case failed = 7
}

private func xpcError(for error: PasskeyAutoFillError) -> NSError {
    let code: PasskeyXPCErrorCode
    switch error {
    case .userCanceled: code = .userCanceled
    case .userInteractionRequired: code = .userInteractionRequired
    case .credentialNotFound: code = .credentialNotFound
    case .excludedCredential: code = .excludedCredential
    case .notSupported: code = .notSupported
    case .invalidRequest: code = .invalidRequest
    case .failed: code = .failed
    }
    return NSError(domain: passkeyXPCErrorDomain, code: code.rawValue)
}

private func passkeyError(from error: NSError) -> PasskeyAutoFillError {
    guard error.domain == passkeyXPCErrorDomain,
          let code = PasskeyXPCErrorCode(rawValue: error.code) else {
        return .failed
    }
    switch code {
    case .userCanceled: return .userCanceled
    case .userInteractionRequired: return .userInteractionRequired
    case .credentialNotFound: return .credentialNotFound
    case .excludedCredential: return .excludedCredential
    case .notSupported: return .notSupported
    case .invalidRequest: return .invalidRequest
    case .failed: return .failed
    }
}

/// Extension-side XPC client. Each call uses a short-lived connection so a
/// host crash or app restart cannot leave the extension bound to a dead
/// listener.
public final class PasskeyAutoFillXPCClient: NSObject, PasskeyAutoFillHost, @unchecked Sendable {
    public static let defaultServiceName = "com.ryuyb.vanguard.passkey-autofill"
    private let serviceName: String
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()

    public init(serviceName: String = PasskeyAutoFillXPCClient.defaultServiceName) {
        self.serviceName = serviceName
        super.init()
    }

    private func call(_ operation: @escaping (PasskeyAutoFillXPCProtocol, @escaping (Data?, NSError?) -> Void) -> Void) async throws -> Data {
        try await withCheckedThrowingContinuation { continuation in
            let connection = NSXPCConnection(machServiceName: serviceName, options: [])
            connection.remoteObjectInterface = NSXPCInterface(with: PasskeyAutoFillXPCProtocol.self)
            connection.resume()
            guard let proxy = connection.remoteObjectProxyWithErrorHandler({ _ in
                connection.invalidate()
                continuation.resume(throwing: PasskeyAutoFillError.failed)
            }) as? PasskeyAutoFillXPCProtocol else {
                connection.invalidate()
                continuation.resume(throwing: PasskeyAutoFillError.failed)
                return
            }
            operation(proxy) { data, error in
                connection.invalidate()
                if let error {
                    continuation.resume(throwing: passkeyError(from: error))
                    return
                }
                guard let data else {
                    continuation.resume(throwing: PasskeyAutoFillError.failed)
                    return
                }
                continuation.resume(returning: data)
            }
        }
    }

    public func listIdentities(rpID: String) async throws -> [PasskeyIdentity] {
        guard !rpID.isEmpty else { throw PasskeyAutoFillError.invalidRequest }
        let data = try await call { proxy, reply in
            proxy.listIdentities(rpID: rpID, reply: reply)
        }
        return try decoder.decode([PasskeyIdentity].self, from: data)
    }

    public func register(_ request: PasskeyRegistrationRequest) async throws -> PasskeyRegistrationResponse {
        let payload = try encoder.encode(request)
        let data = try await call { proxy, reply in
            proxy.register(request: payload, reply: reply)
        }
        return try decoder.decode(PasskeyRegistrationResponse.self, from: data)
    }

    public func assert(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        let payload = try encoder.encode(request)
        let data = try await call { proxy, reply in
            proxy.assert(request: payload, reply: reply)
        }
        return try decoder.decode(PasskeyAssertionResponse.self, from: data)
    }

    public func assertWithoutUI(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        let payload = try encoder.encode(request)
        let data = try await call { proxy, reply in
            proxy.assertWithoutUI(request: payload, reply: reply)
        }
        return try decoder.decode(PasskeyAssertionResponse.self, from: data)
    }
}

/// Main-app-side listener. The Go native bridge constructs it with a handler
/// that forwards each operation to `internal/passkey/autofill.Service` and
/// encodes the result. It answers only on the signed app's Mach service and
/// never exposes vault decryption to the extension process.
public final class PasskeyAutoFillXPCListener: NSObject, NSXPCListenerDelegate, PasskeyAutoFillXPCProtocol, @unchecked Sendable {
    /// The AutoFill extension's bundle identifier. Override when the extension
    /// is embedded under a different identifier.
    public static let defaultExtensionBundleID = "com.ryuyb.vanguard.passkey-autofill"
    /// Only the signed Vanguard AutoFill extension may connect. Without this
    /// requirement any local process that knows the Mach service name could
    /// enumerate identities and request assertions within the auth grace.
    public static let defaultCodeSigningRequirement =
        "anchor apple generic and identifier \"\(defaultExtensionBundleID)\""

    /// `(operation, payload)` where operation is "listIdentities", "register"
    /// or "assert"; the handler returns the JSON-encoded response or throws a
    /// `PasskeyAutoFillError`.
    public typealias Handler = @Sendable (String, Data) async throws -> Data

    private let serviceName: String
    private let handler: Handler
    private let codeSigningRequirement: String
    private var listener: NSXPCListener?
    private let encoder = JSONEncoder()

    public init(serviceName: String = PasskeyAutoFillXPCClient.defaultServiceName,
                codeSigningRequirement: String = PasskeyAutoFillXPCListener.defaultCodeSigningRequirement,
                handler: @escaping Handler) {
        self.serviceName = serviceName
        self.codeSigningRequirement = codeSigningRequirement
        self.handler = handler
        super.init()
    }

    public func start() {
        let listener = NSXPCListener(machServiceName: serviceName)
        listener.delegate = self
        listener.resume()
        self.listener = listener
    }

    public func stop() {
        listener?.invalidate()
        listener = nil
    }

    public func listener(_ listener: NSXPCListener, shouldAcceptNewConnection newConnection: NSXPCConnection) -> Bool {
        // Reject every peer that does not carry the extension's signed team
        // and bundle identifier. The requirement is checked by Foundation
        // before any exported method can run.
        newConnection.setCodeSigningRequirement(codeSigningRequirement)
        newConnection.exportedInterface = NSXPCInterface(with: PasskeyAutoFillXPCProtocol.self)
        newConnection.exportedObject = self
        newConnection.resume()
        return true
    }

    private func respond(_ operation: String, payload: Data, reply: @escaping (Data?, NSError?) -> Void) {
        Task {
            do {
                let result = try await handler(operation, payload)
                reply(result, nil)
            } catch let error as PasskeyAutoFillError {
                reply(nil, xpcError(for: error))
            } catch {
                reply(nil, xpcError(for: .failed))
            }
        }
    }

    public func listIdentities(rpID: String, reply: @escaping (Data?, NSError?) -> Void) {
        let payload = (try? encoder.encode(rpID)) ?? Data()
        respond("listIdentities", payload: payload, reply: reply)
    }

    public func register(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        respond("register", payload: request, reply: reply)
    }

    public func assert(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        respond("assert", payload: request, reply: reply)
    }

    public func assertWithoutUI(request: Data, reply: @escaping (Data?, NSError?) -> Void) {
        respond("assertWithoutUI", payload: request, reply: reply)
    }
}
