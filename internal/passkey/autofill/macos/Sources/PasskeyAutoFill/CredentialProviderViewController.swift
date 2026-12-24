import AppKit
import AuthenticationServices
import Foundation

/// The macOS AutoFill / Credential Provider entry point. The extension is a
/// thin bridge: every operation goes to the main app over XPC
/// (`PasskeyAutoFillXPCClient`), which authorizes the user locally and
/// decrypts the vault. The extension never holds vault keys or long-lived
/// credential secrets.
@available(macOS 14.0, *)
@objc(CredentialProviderViewController)
public final class CredentialProviderViewController: ASCredentialProviderViewController, @unchecked Sendable {
    private let service = PasskeyAutoFillService(host: PasskeyAutoFillXPCClient())

    public override func viewDidLoad() {
        super.viewDidLoad()
        // The system presents the extension's own UI for lists/registration;
        // the view itself stays empty.
    }

    // MARK: - Passwords (not provided)

    public override func prepareCredentialList(for serviceIdentifiers: [ASCredentialServiceIdentifier]) {
        extensionContext.cancelRequest(withError: ASExtensionError(.userCanceled))
    }

    // MARK: - Passkey assertion list (discovery)

    public override func prepareCredentialList(
        for serviceIdentifiers: [ASCredentialServiceIdentifier],
        requestParameters: ASPasskeyCredentialRequestParameters
    ) {
        let rpID = requestParameters.relyingPartyIdentifier.lowercased()
        let allowedIDs = Set(requestParameters.allowedCredentials)
        let verification = PasskeyAutoFillService.userVerification(requestParameters.userVerificationPreference)
        let clientDataHash = requestParameters.clientDataHash

        Task { @MainActor in
            do {
                let identities = try await service.listIdentities(rpID: rpID)
                    .filter { allowedIDs.isEmpty || allowedIDs.contains($0.credentialID) }
                guard !identities.isEmpty else {
                    cancel(PasskeyAutoFillError.credentialNotFound)
                    return
                }
                let identity: PasskeyIdentity
                if identities.count == 1 {
                    identity = identities[0]
                } else if let picked = chooseIdentity(identities) {
                    identity = picked
                } else {
                    cancel(PasskeyAutoFillError.userCanceled)
                    return
                }
                let request = PasskeyAssertionRequest(
                    rpID: rpID,
                    clientDataHash: clientDataHash,
                    userVerification: verification,
                    allowCredentials: identities.map(\.credentialID),
                    credentialID: identity.credentialID,
                    cipherID: identity.cipherID,
                    userHandle: identity.userHandle,
                    userName: identity.userName
                )
                let response = try await service.assert(request)
                completeAssertion(response, clientDataHash: clientDataHash)
            } catch {
                cancel(error)
            }
        }
    }

    // MARK: - Explicit credential assertion

    public override func provideCredentialWithoutUserInteraction(for credentialRequest: ASCredentialRequest) {
        guard let request = credentialRequest as? ASPasskeyCredentialRequest,
              let identity = request.credentialIdentity as? ASPasskeyCredentialIdentity else {
            extensionContext.cancelRequest(withError: ASExtensionError(.failed))
            return
        }
        let assertion = PasskeyAssertionRequest(
            rpID: identity.relyingPartyIdentifier.lowercased(),
            clientDataHash: request.clientDataHash,
            userVerification: PasskeyAutoFillService.userVerification(request.userVerificationPreference),
            allowCredentials: [identity.credentialID],
            credentialID: identity.credentialID,
            cipherID: identity.recordIdentifier,
            userHandle: identity.userHandle,
            userName: identity.userName
        )
        Task { @MainActor in
            do {
                let response = try await service.assertWithoutUserInterface(assertion)
                completeAssertion(response, clientDataHash: request.clientDataHash)
            } catch let error as PasskeyAutoFillError {
                // The system switches to prepareInterfaceToProvideCredential
                // when a locked vault or required user verification needs UI.
                cancel(error)
            } catch {
                cancel(PasskeyAutoFillError.failed)
            }
        }
    }

    public override func prepareInterfaceToProvideCredential(for credentialRequest: ASCredentialRequest) {
        guard let request = credentialRequest as? ASPasskeyCredentialRequest,
              let identity = request.credentialIdentity as? ASPasskeyCredentialIdentity else {
            extensionContext.cancelRequest(withError: ASExtensionError(.failed))
            return
        }
        let assertion = PasskeyAssertionRequest(
            rpID: identity.relyingPartyIdentifier.lowercased(),
            clientDataHash: request.clientDataHash,
            userVerification: PasskeyAutoFillService.userVerification(request.userVerificationPreference),
            allowCredentials: [identity.credentialID],
            credentialID: identity.credentialID,
            cipherID: identity.recordIdentifier,
            userHandle: identity.userHandle,
            userName: identity.userName
        )
        Task { @MainActor in
            do {
                let response = try await service.assert(assertion)
                completeAssertion(response, clientDataHash: request.clientDataHash)
            } catch {
                cancel(error)
            }
        }
    }

    // MARK: - Passkey registration

    public override func prepareInterface(forPasskeyRegistration registrationRequest: ASCredentialRequest) {
        guard let request = registrationRequest as? ASPasskeyCredentialRequest,
              let identity = request.credentialIdentity as? ASPasskeyCredentialIdentity else {
            extensionContext.cancelRequest(withError: ASExtensionError(.failed))
            return
        }
        var excluded: [Data] = []
        if #available(macOS 15.0, *) {
            excluded = request.excludedCredentials?.map(\.credentialID) ?? []
        }
        let registration = PasskeyRegistrationRequest(
            rpID: identity.relyingPartyIdentifier.lowercased(),
            clientDataHash: request.clientDataHash,
            rpName: "",
            cipherID: identity.recordIdentifier ?? "",
            userName: identity.userName,
            userDisplayName: identity.userName,
            userHandle: identity.userHandle,
            supportedAlgorithms: request.supportedAlgorithms.map { Int64($0.rawValue) },
            excludedCredentials: excluded,
            userVerification: PasskeyAutoFillService.userVerification(request.userVerificationPreference)
        )
        Task { @MainActor in
            do {
                let response = try await service.register(registration)
                await extensionContext.completeRegistrationRequest(using: ASPasskeyRegistrationCredential(
                    relyingParty: response.rpID,
                    clientDataHash: response.clientDataHash,
                    credentialID: response.credentialID,
                    attestationObject: response.attestationObject
                ))
            } catch {
                cancel(error)
            }
        }
    }

    // MARK: - Helpers

    @MainActor
    private func completeAssertion(_ response: PasskeyAssertionResponse, clientDataHash: Data) {
        extensionContext.completeAssertionRequest(using: ASPasskeyAssertionCredential(
            userHandle: response.userHandle,
            relyingParty: response.rpID,
            signature: response.signature,
            clientDataHash: clientDataHash,
            authenticatorData: response.authenticatorData,
            credentialID: response.credentialID
        ))
    }

    @MainActor
    private func cancel(_ error: Error) {
        let mapped = (error as? PasskeyAutoFillError) ?? .failed
        extensionContext.cancelRequest(withError: mapped.asExtensionError)
    }

    /// A minimal account picker for the discovery list. The system's own
    /// identity list is used when the main app populates the credential
    /// identity store; this covers the extension-initiated list as well.
    @MainActor
    private func chooseIdentity(_ identities: [PasskeyIdentity]) -> PasskeyIdentity? {
        let alert = NSAlert()
        alert.messageText = "Choose a passkey"
        alert.informativeText = "Sign in with the saved passkey for this site."
        for identity in identities {
            let label: String
            if let display = identity.userDisplayName, !display.isEmpty {
                label = "\(display) (\(identity.userName))"
            } else if !identity.userName.isEmpty {
                label = "\(identity.userName) — \(identity.cipherName)"
            } else {
                label = identity.cipherName
            }
            alert.addButton(withTitle: label)
        }
        alert.addButton(withTitle: "Cancel")
        let response = alert.runModal()
        let index = response.rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue
        guard index >= 0, index < identities.count else { return nil }
        return identities[index]
    }
}
