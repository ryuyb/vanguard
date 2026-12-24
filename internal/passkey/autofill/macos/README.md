# Vanguard macOS Passkey AutoFill

This package is the source of the macOS Credential Provider side of
Vanguard's passkeys. When embedded, it adds Vanguard to **System Settings ›
Passwords › Password Options › AutoFill Passwords and Passkeys** and answers
WebAuthn registration and assertion requests from Safari and other apps.

**Status:** implemented. `scripts/build-autofill-extension.sh` builds this
package as `build/PasskeyAutoFill.appex` (a universal binary; `mygo build`
embeds it through `mygo.json` `macos.extensions`), and the main app runs the
XPC listener from `internal/passkey/autofill/xpc` (`startPasskeyAutoFillXPC`
in `internal/app`). The one system-side step that still needs an Apple
Developer account is the provisioning profile authorizing the
`autofill-credential-provider` entitlement: until that is in place macOS
does not list Vanguard under AutoFill in System Settings.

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

`scripts/build-autofill-extension.sh` compiles this package with `swiftc`
(arm64 + x86_64, `NSExtensionMain` as the entry point from `Entry/main.swift`),
assembles `build/PasskeyAutoFill.appex`, and signs it: ad hoc (`-`) when
`MACOS_SIGNING_IDENTITY` is unset, otherwise with that identity. `mygo build`
embeds it through `mygo.json` `macos.extensions`, and `release.yml` builds it
before the macOS build step. The extension is not built into `mygo dev`.

The main app side is `internal/passkey/autofill/xpc` (native module: Swift
`NSXPCListener` + Go handler) and `internal/app/passkey_autofill_xpc.go`,
which starts the listener in `ready()` and stops it on quit. The host pins
the extension with the designated requirement of the `.appex` embedded in the
running app (`SecCodeCopyDesignatedRequirement`): for a Developer ID build
that is Apple's anchor, the team and `com.ryuyb.vanguard.passkey-autofill`;
for an ad-hoc build it is the cdhash of that exact build, so another local
process cannot connect. A mismatched or unsigned client connection is
rejected by Foundation before any exported method runs.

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
