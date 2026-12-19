import CryptoKit
import Foundation
import LocalAuthentication
import Security

func makeUnlocker() throws -> any Unlocker {
    NativeUnlocker()
}

final class NativeUnlocker: Unlocker, @unchecked Sendable {
    func status() throws -> Status {
        let ctx = LAContext()
        var nsErr: NSError?
        let canEval = ctx.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &nsErr)
        let kind = biometryKindString(ctx.biometryType)
        let seAvailable = SecureEnclave.isAvailable

        if canEval {
            return Status(
                available: true,
                hardwareBacked: seAvailable,
                biometryKind: kind,
                unavailableCode: ""
            )
        }

        let code = unavailableCodeString(nsErr)
        return Status(
            available: false,
            hardwareBacked: seAvailable,
            biometryKind: kind,
            unavailableCode: code
        )
    }

    func enroll(userKey: Data, info: Data, aad: Data, reason: String) async throws -> Blob {
        guard !userKey.isEmpty else {
            throw BiounlockError.invalidEnrollment
        }

        // Confirm owner presence with Touch ID first so enrollment errors are
        // cleanly separated from hardware availability.
        let laCtx = LAContext()
        try await evaluateBiometrics(laCtx, reason: reason)

        guard SecureEnclave.isAvailable else {
            throw BiounlockError.hardwareFailed
        }

        let sePriv: SecureEnclave.P256.KeyAgreement.PrivateKey
        do {
            let ac = try makeBiometryAccessControl()
            sePriv = try SecureEnclave.P256.KeyAgreement.PrivateKey(accessControl: ac)
        } catch {
            throw BiounlockError.hardwareFailed
        }

        do {
            let ephPriv = P256.KeyAgreement.PrivateKey()
            let shared = try ephPriv.sharedSecretFromKeyAgreement(with: sePriv.publicKey)
            let salt = try randomBytes(count: 32)
            let wrapKey = shared.hkdfDerivedSymmetricKey(
                using: SHA256.self,
                salt: salt,
                sharedInfo: info,
                outputByteCount: 32
            )
            let nonce = AES.GCM.Nonce()
            let sealed = try AES.GCM.seal(
                userKey,
                using: wrapKey,
                nonce: nonce,
                authenticating: aad
            )

            return Blob(
                seBlob: sePriv.dataRepresentation,
                ephemeralPublicKey: ephPriv.publicKey.x963Representation,
                salt: salt,
                nonce: Data(nonce),
                ciphertext: sealed.ciphertext,
                tag: sealed.tag
            )
        } catch {
            throw BiounlockError.hardwareFailed
        }
    }

    func unlock(blob: Blob, info: Data, aad: Data, reason: String) async throws -> Data {
        guard !blob.seBlob.isEmpty,
              !blob.ephemeralPublicKey.isEmpty,
              !blob.salt.isEmpty,
              !blob.nonce.isEmpty,
              !blob.ciphertext.isEmpty,
              !blob.tag.isEmpty
        else {
            throw BiounlockError.invalidEnrollment
        }

        guard SecureEnclave.isAvailable else {
            throw BiounlockError.hardwareFailed
        }

        let ephPub: P256.KeyAgreement.PublicKey
        let gcmNonce: AES.GCM.Nonce
        let sealedBox: AES.GCM.SealedBox
        do {
            ephPub = try P256.KeyAgreement.PublicKey(x963Representation: blob.ephemeralPublicKey)
            gcmNonce = try AES.GCM.Nonce(data: blob.nonce)
            sealedBox = try AES.GCM.SealedBox(nonce: gcmNonce, ciphertext: blob.ciphertext, tag: blob.tag)
        } catch {
            throw BiounlockError.invalidEnrollment
        }

        // Authenticate first with an explicit LAContext so cancellation,
        // lockout, and fallback UI are controlled cleanly, then pass the same
        // authenticated context to Secure Enclave so Touch ID only prompts once.
        let laCtx = LAContext()
        try await evaluateBiometrics(laCtx, reason: reason)

        let sePriv: SecureEnclave.P256.KeyAgreement.PrivateKey
        do {
            sePriv = try SecureEnclave.P256.KeyAgreement.PrivateKey(
                dataRepresentation: blob.seBlob,
                authenticationContext: laCtx
            )
        } catch {
            throw mapSEError(error)
        }

        let shared: SharedSecret
        do {
            shared = try sePriv.sharedSecretFromKeyAgreement(with: ephPub)
        } catch {
            throw mapSEError(error)
        }

        let wrapKey = shared.hkdfDerivedSymmetricKey(
            using: SHA256.self,
            salt: blob.salt,
            sharedInfo: info,
            outputByteCount: 32
        )

        do {
            return try AES.GCM.open(sealedBox, using: wrapKey, authenticating: aad)
        } catch {
            throw BiounlockError.invalidEnrollment
        }
    }

    func authenticate(reason: String) async throws {
        let laCtx = LAContext()
        try await evaluateBiometrics(laCtx, reason: reason)
    }
}

private func makeBiometryAccessControl() throws -> SecAccessControl {
    var cfErr: Unmanaged<CFError>?
    guard let ac = SecAccessControlCreateWithFlags(
        kCFAllocatorDefault,
        kSecAttrAccessibleWhenUnlockedThisDeviceOnly,
        [.privateKeyUsage, .biometryCurrentSet],
        &cfErr
    ) else {
        throw cfErr?.takeRetainedValue() as Error? ?? BiounlockError.hardwareFailed
    }
    return ac
}

private func randomBytes(count: Int) throws -> Data {
    var bytes = [UInt8](repeating: 0, count: count)
    let st = SecRandomCopyBytes(kSecRandomDefault, count, &bytes)
    guard st == errSecSuccess else {
        throw BiounlockError.hardwareFailed
    }
    return Data(bytes)
}

private func evaluateBiometrics(_ ctx: LAContext, reason: String) async throws {
    // Hide the system "Use Password..." fallback so canceling returns straight
    // to Vanguard's own master-password field.
    ctx.localizedFallbackTitle = ""

    let prompt = reason.isEmpty ? "Unlock Vanguard" : reason
    try await withTaskCancellationHandler {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            ctx.evaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, localizedReason: prompt) { ok, err in
                if ok {
                    cont.resume(returning: ())
                } else {
                    cont.resume(throwing: mapLAError(err))
                }
            }
        }
    } onCancel: {
        ctx.invalidate()
    }
}

private func biometryKindString(_ kind: LABiometryType) -> String {
    switch kind {
    case .touchID:
        return "touchid"
    case .faceID:
        return "faceid"
    default:
        if #available(macOS 15.0, *), kind == .opticID {
            return "opticid"
        }
        return "none"
    }
}

private func unavailableCodeString(_ err: NSError?) -> String {
    guard let err, err.domain == LAError.errorDomain, let code = LAError.Code(rawValue: err.code) else {
        return "not_available"
    }
    switch code {
    case .biometryNotEnrolled:
        return "not_enrolled"
    case .biometryLockout:
        return "lockout"
    case .biometryNotAvailable:
        return "no_hardware"
    default:
        return "not_available"
    }
}

private func mapLAError(_ error: Error?) -> Error {
    guard let ns = error as NSError?,
          ns.domain == LAError.errorDomain,
          let code = LAError.Code(rawValue: ns.code)
    else {
        return BiounlockError.notRecognized
    }
    switch code {
    case .userCancel, .appCancel, .systemCancel, .userFallback:
        return BiounlockError.canceled
    case .authenticationFailed:
        return BiounlockError.notRecognized
    case .biometryLockout:
        return BiounlockError.biometryLockout
    case .biometryNotAvailable, .biometryNotEnrolled, .passcodeNotSet, .notInteractive:
        return BiounlockError.unavailable
    default:
        return BiounlockError.notRecognized
    }
}

private func mapSEError(_ error: Error) -> Error {
    let ns = error as NSError
    if ns.domain == LAError.errorDomain {
        return mapLAError(error)
    }
    // After LAContext has already passed Touch ID, Secure Enclave auth failures
    // (e.g. errSecAuthFailed -25293, CryptoTokenKit auth errors) indicate the
    // .biometryCurrentSet key was invalidated by a fingerprint-set change.
    if ns.domain == NSOSStatusErrorDomain {
        switch OSStatus(ns.code) {
        case errSecAuthFailed, errSecInteractionNotAllowed, errSecUserCanceled:
            return BiounlockError.biometryChanged
        default:
            return BiounlockError.invalidEnrollment
        }
    }
    if ns.domain == "CryptoTokenKit" || ns.domain == "com.apple.LocalAuthentication" {
        return BiounlockError.biometryChanged
    }
    let desc = ns.localizedDescription.lowercased()
    if desc.contains("biometr") || desc.contains("auth") || desc.contains("access control") {
        return BiounlockError.biometryChanged
    }
    return BiounlockError.invalidEnrollment
}
