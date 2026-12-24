# Vanguard macOS Passkey AutoFill

This package is the source of the macOS Credential Provider side of
Vanguard's passkeys. When embedded, it adds Vanguard to **System Settings ›
Passwords › Password Options › AutoFill Passwords and Passkeys** and answers
WebAuthn registration and assertion requests from Safari and other apps.

**Status:** MyGo's build does not yet embed macOS app-extension bundles and
the main app does not yet start the XPC listener, so this package is not
registered with the system until those wiring steps are completed (tracked
as a follow-up to this feature).

## Architecture

- `Sources/PasskeyAutoFill/Models.swift` — request/response types and the
  extension-side policy (`PasskeyAutoFillService`). No private key material
  ever crosses into the extension.
- `Sources/PasskeyAutoFill/XPCLink.swift` — the private XPC contract with the
  main app (`com.ryuyb.vanguard.passkey-autofill`). The extension asks the
  main app to list identities, register a credential, or assert one.
- `Sources/PasskeyAutoFill/CredentialProviderViewController.swift` — the
  `ASCredentialProviderViewController` subclass wired to the system.
- `Info.plist` / `PasskeyAutoFill.entitlements` — the
  `com.apple.authentication-services-credential-provider-ui` extension and
  its `autofill-credential-provider` capability.

The main app owns the vault and all secrets. The XPC host forwards each
operation to `internal/passkey/autofill.Service` (Go), whose `Environment`
implementation in the app:

1. If the vault is locked, authorizes locally (Touch ID) **before** reading
   any passkeys.
2. Only returns credentials whose `rpId` matches the request exactly, only
   discoverable credentials for discovery, and only credentials in
   `allowCredentials` when the relying party named them.
3. Enforces required user verification and reprompt-marked logins, refusing
   the silent (`provideCredentialWithoutUserInteraction`) path with
   `userInteractionRequired`.
4. Validates the assertion signature counter and persists it, and never
   silently deletes a passkey.

The extension never writes to disk, never logs credential material, and
forwards only the assertion/attestation fields the system requires.

## Building and embedding

MyGo does not build macOS app-extension bundles itself. Add this package to
the macOS app project as an embedded **App Extension** (pointing
`NSExtensionPrincipalClass` at `PasskeyAutoFill.CredentialProviderViewController`),
enable the AutoFill capability in the app and extension entitlements, and
register `PasskeyAutoFillXPCListener` in the main app with a handler that
encodes/decodes `PasskeyIdentity`, `PasskeyRegistrationRequest`,
`PasskeyAssertionRequest`, and their responses, delegating to
`internal/passkey/autofill.Service`. Set the listener's
`codeSigningRequirement` (and `defaultExtensionBundleID`) to the extension's
actual signed bundle identifier; by default it accepts only
`com.ryuyb.vanguard.passkey-autofill` signed by Apple's anchor. A mismatched
or unsigned client connection is rejected by Foundation before any exported
method runs.

On macOS 14+, the main app can also publish passkey identities with
`ASCredentialIdentityStore.shared.replaceCredentialIdentities` using
`ASPasskeyCredentialIdentity`, so the system lists them in its own picker.

## Tests

The package includes no-UI XCTest coverage of the extension policy and error
mapping:

```sh
swift test --package-path internal/passkey/autofill/macos
```

The Go core (`internal/passkey/autofill`) has matching unit tests that run on
every platform, including the locked-before-decrypt ordering, RP matching,
user handle checks, reprompt re-authorization and error-code mapping.
