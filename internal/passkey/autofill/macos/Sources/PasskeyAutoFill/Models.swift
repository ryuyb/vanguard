import AuthenticationServices
import Foundation

/// Mirrors the Go `autofill.UserVerification` values.
public enum PasskeyUserVerification: String, Codable, Sendable {
    case discouraged
    case preferred
    case required
}

/// Errors a host or the extension reports to AuthenticationServices.
public enum PasskeyAutoFillError: Error, Equatable, Sendable {
    case userCanceled
    case userInteractionRequired
    case credentialNotFound
    case excludedCredential
    case notSupported
    case invalidRequest
    case failed

    /// The NSError AuthenticationServices expects when an extension request
    /// ends unsuccessfully.
    public var asExtensionError: NSError {
        switch self {
        case .userCanceled:
            return ASExtensionError(.userCanceled) as NSError
        case .userInteractionRequired:
            return ASExtensionError(.userInteractionRequired) as NSError
        case .credentialNotFound:
            return ASExtensionError(.credentialIdentityNotFound) as NSError
        case .excludedCredential:
            if #available(macOS 15.0, *) {
                return ASExtensionError(.matchedExcludedCredential) as NSError
            }
            return ASExtensionError(.failed) as NSError
        case .notSupported, .invalidRequest, .failed:
            return ASExtensionError(.failed) as NSError
        }
    }

    /// Maps the Go service's error codes (`autofill.SystemErrorCode`).
    public static func from(code: String) -> PasskeyAutoFillError {
        switch code {
        case "userCanceled": return .userCanceled
        case "userInteractionRequired": return .userInteractionRequired
        case "credentialIdentityNotFound": return .credentialNotFound
        case "matchedExcludedCredential": return .excludedCredential
        case "notSupported": return .notSupported
        default: return .failed
        }
    }
}

/// One passkey the extension may offer. No private key material crosses the
/// extension boundary: only the credential's public metadata and handle.
public struct PasskeyIdentity: Codable, Equatable, Sendable {
    public var cipherID: String
    public var cipherName: String
    public var userName: String
    public var credentialID: Data
    public var rpID: String
    public var userHandle: Data?
    public var userDisplayName: String?

    public init(cipherID: String, cipherName: String, userName: String, credentialID: Data,
                rpID: String, userHandle: Data? = nil, userDisplayName: String? = nil) {
        self.cipherID = cipherID
        self.cipherName = cipherName
        self.userName = userName
        self.credentialID = credentialID
        self.rpID = rpID
        self.userHandle = userHandle
        self.userDisplayName = userDisplayName
    }
}

public struct PasskeyRegistrationRequest: Codable, Equatable, Sendable {
    public var rpID: String
    public var clientDataHash: Data
    public var rpName: String
    public var cipherID: String
    public var userName: String
    public var userDisplayName: String
    public var userHandle: Data
    public var supportedAlgorithms: [Int64]
    public var excludedCredentials: [Data]
    public var userVerification: PasskeyUserVerification

    public init(rpID: String, clientDataHash: Data, rpName: String = "", cipherID: String,
                userName: String, userDisplayName: String = "", userHandle: Data,
                supportedAlgorithms: [Int64] = [], excludedCredentials: [Data] = [],
                userVerification: PasskeyUserVerification = .preferred) {
        self.rpID = rpID
        self.clientDataHash = clientDataHash
        self.rpName = rpName
        self.cipherID = cipherID
        self.userName = userName
        self.userDisplayName = userDisplayName
        self.userHandle = userHandle
        self.supportedAlgorithms = supportedAlgorithms
        self.excludedCredentials = excludedCredentials
        self.userVerification = userVerification
    }
}

public struct PasskeyRegistrationResponse: Codable, Equatable, Sendable {
    public var rpID: String
    public var clientDataHash: Data
    public var credentialID: Data
    public var attestationObject: Data

    public init(rpID: String, clientDataHash: Data, credentialID: Data, attestationObject: Data) {
        self.rpID = rpID
        self.clientDataHash = clientDataHash
        self.credentialID = credentialID
        self.attestationObject = attestationObject
    }
}

public struct PasskeyAssertionRequest: Codable, Equatable, Sendable {
    public var rpID: String
    public var clientDataHash: Data
    public var userVerification: PasskeyUserVerification
    public var allowCredentials: [Data]
    public var credentialID: Data?
    public var cipherID: String?
    public var userHandle: Data?
    public var userName: String?

    public init(rpID: String, clientDataHash: Data,
                userVerification: PasskeyUserVerification = .preferred,
                allowCredentials: [Data] = [], credentialID: Data? = nil,
                cipherID: String? = nil, userHandle: Data? = nil, userName: String? = nil) {
        self.rpID = rpID
        self.clientDataHash = clientDataHash
        self.userVerification = userVerification
        self.allowCredentials = allowCredentials
        self.credentialID = credentialID
        self.cipherID = cipherID
        self.userHandle = userHandle
        self.userName = userName
    }
}

public struct PasskeyAssertionResponse: Codable, Equatable, Sendable {
    public var rpID: String
    public var credentialID: Data
    public var userHandle: Data
    public var authenticatorData: Data
    public var signature: Data

    public init(rpID: String, credentialID: Data, userHandle: Data,
                authenticatorData: Data, signature: Data) {
        self.rpID = rpID
        self.credentialID = credentialID
        self.userHandle = userHandle
        self.authenticatorData = authenticatorData
        self.signature = signature
    }
}

/// The main app's bridge. In production this is the XPC client in XPCLink;
/// tests implement it directly.
public protocol PasskeyAutoFillHost: Sendable {
    func listIdentities(rpID: String) async throws -> [PasskeyIdentity]
    func register(_ request: PasskeyRegistrationRequest) async throws -> PasskeyRegistrationResponse
    func assert(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse
    /// The silent system path: must not prompt and must not read a locked
    /// vault. A host that cannot answer silently reports
    /// `.userInteractionRequired`.
    func assertWithoutUI(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse
}

/// The extension's policy layer. It enforces the relying-party and
/// user-verification rules on the extension side too, so a buggy or
/// compromised host cannot make a silent assertion for an unverified user or
/// offer a passkey for a different relying party.
public final class PasskeyAutoFillService: @unchecked Sendable {
    private let host: PasskeyAutoFillHost

    public init(host: PasskeyAutoFillHost) {
        self.host = host
    }

    public func listIdentities(rpID: String) async throws -> [PasskeyIdentity] {
        guard !rpID.isEmpty else { throw PasskeyAutoFillError.invalidRequest }
        let identities = try await host.listIdentities(rpID: rpID)
        // Defense in depth: the host already filters by rpID; never offer a
        // credential whose relying party does not match exactly.
        return identities.filter { $0.rpID.caseInsensitiveCompare(rpID) == .orderedSame }
    }

    public func register(_ request: PasskeyRegistrationRequest) async throws -> PasskeyRegistrationResponse {
        guard !request.rpID.isEmpty, request.clientDataHash.count == 32 else {
            throw PasskeyAutoFillError.invalidRequest
        }
        return try await host.register(request)
    }

    public func assert(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        guard !request.rpID.isEmpty, request.clientDataHash.count == 32 else {
            throw PasskeyAutoFillError.invalidRequest
        }
        if let wanted = request.credentialID, !request.allowCredentials.isEmpty,
           !request.allowCredentials.contains(wanted) {
            throw PasskeyAutoFillError.credentialNotFound
        }
        return try await host.assert(request)
    }

    /// The silent path must never prompt and must never decrypt a locked
    /// vault: a required user verification asks the system for the
    /// interactive path, and the host reports `.userInteractionRequired`
    /// when the vault is locked or a reprompt login is selected.
    public func assertWithoutUserInterface(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        if request.userVerification == .required {
            throw PasskeyAutoFillError.userInteractionRequired
        }
        guard !request.rpID.isEmpty, request.clientDataHash.count == 32 else {
            throw PasskeyAutoFillError.invalidRequest
        }
        if let wanted = request.credentialID, !request.allowCredentials.isEmpty,
           !request.allowCredentials.contains(wanted) {
            throw PasskeyAutoFillError.credentialNotFound
        }
        return try await host.assertWithoutUI(request)
    }

    public static func userVerification(
        _ preference: ASAuthorizationPublicKeyCredentialUserVerificationPreference
    ) -> PasskeyUserVerification {
        switch preference {
        case .required: return .required
        case .preferred: return .preferred
        case .discouraged: return .discouraged
        default: return .preferred
        }
    }
}
