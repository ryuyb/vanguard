# Changelog

All notable changes to vanguard are documented here. The section of a
version is the release notes the update window shows; its heading must read
`## [<version>] - <date>` or `## <version>`.

## [0.6.1] - 2026-12-24

- Website icons: an opt-in switch in Preferences › General shows logos for
  login items by asking the server's icon endpoint for the saved domains.
  Off by default; fetched icons are cached in memory and on disk under
  hashed filenames and are dropped when locking, disabling the switch,
  clearing the offline cache, or signing out all accounts.
- Archive: items can now be archived and unarchived from the detail pane
  and bulk actions; archived items are hidden from lists, Quick Access and
  AutoFill, and appear under their own Archive rail entry. Servers that do
  not support archiving report it instead of failing silently.
- Timeout action: Preferences › Security now lets a timeout lock the vault
  (default) or log out — globally or per account. Logging out clears local
  keys, tokens, PIN, Touch ID and cached vault data without deleting the
  account on the server or affecting other signed-in accounts.
- Sign-in now handles new-device email verification and passwordless
  "Log in with device": an unrecognized device must finish the emailed
  code before the vault opens, and a requesting device can be approved on
  another unlocked one after local re-verification.
- Security: bumped golang.org/x/net to v0.65.0 to fix GO-2026-7051
  (excessive CPU in IDNA processing).

## [0.6.0] - 2026-12-24

- Preferences › Security can now hide the security checkup where it is not
  wanted: one switch turns off the Watchtower shield button and item hints
  in Quick Access, another turns off the weak, reused and breached password
  notes in the main window's item detail pane. Both default to on, so
  existing installs keep their behavior.
- Preferences › Security is reordered: password health and breach checks
  now sit right after Appearance and Startup, ahead of biometrics, auto-lock,
  clipboard and SSH agent.
- macOS builds are signed with a long-lived self-signed certificate instead
  of ad-hoc signing, so TCC permissions (Accessibility, and the AutoFill
  extension once provisioned) survive rebuilds and upgrades. Release builds
  import the certificate from repository secrets and fall back to ad-hoc
  signing when it is not set; `scripts/create-macos-signing-cert.sh` creates
  one locally for development.

## [0.5.0] - 2026-12-24

- Passkeys: the macOS AutoFill credential-provider extension is now built
  and embedded in the app, and the main app answers it over XPC — unlock,
  registration and assertion go through the same passkey storage and local
  authorization as the rest of the vault. On this build macOS still shows
  the AutoFill switch only after the extension is signed with a Developer
  ID and its AutoFill entitlement provisioned.
- Two-step verification at sign-in now also accepts a YubiKey OTP, Duo or a
  WebAuthn security key. "Remember this device" tokens are sealed under the
  user key and sent as the device token on later sign-ins.
- Bank account, driver's license and passport items (types 6–8) are
  supported in the list, editor, detail pane, search, quick access and
  import/export; servers older than API 2026.6 keep them read-only.
- Optional read-only local SSH agent: serve the vault's SSH keys to local
  OpenSSH clients over a Unix socket on macOS/Linux or a named pipe on
  Windows, asking before each signature by default or following the vault
  lock state.
- A Check for updates button on Preferences › About, and a Homebrew cask
  (`Casks/vanguard.rb`) that follows each published macOS release.
- Passkey list rows can rename or delete a passkey, and the add-passkey
  dialog derives the relying party from the item's website.
- Fixed: generator and watchtower pages could both open; About header
  buttons wrapped at narrow widths; PascalCase passkeys and corrupt
  credentials on the wire; mygo is now v1.0.0-beta.15.

## [0.4.0] - 2026-12-23

- New app and tray icons: a refreshed V logo for the application icon, a
  monochrome template silhouette for the macOS menu bar (blue gradient mark
  elsewhere), and clearer tray sizing and keyhole legibility.
- Touch ID no longer prompts automatically when the vault is locked: the
  prompt is armed only once on a cold start into the locked screen, while
  the Touch ID button stays available on the unlock screen.

## [0.3.0] - 2026-12-23

- Multiple accounts: stay signed in to several accounts side by side, each
  with its own session, vault, lock state, push notifications and Touch ID /
  PIN unlock; search across accounts and switch between merged and
  per-account views.
- Account management: change the master password, KDF settings or email
  address, and delete an account, from Preferences › Account › Manage
  account…. Key changes re-wrap the user key without re-encrypting the vault,
  and the session renews itself on the same device.
- Organization management: invite, confirm, edit, revoke, restore and remove
  members, manage groups and collection access, and edit organization
  settings (name, restrictions and owner-confirmed deletion).
- password generator: random passwords and EFF passphrases with
  entropy-based strength, a Tools page, and generator options in the Create
  Login and Create Send dialogs; recent generations are kept per account
  encrypted under the unlocked user key and cleared on lock or sign-out.
- Security watchtower: weak and reused password checks, account
  two-step-login status, and optional Have I Been Pwned breach checks (off by
  default, opt-in with k-anonymous prefix requests); results live only in
  memory and clear on lock or sign-out, with a Quick Access entry and item
  hints.
- The app identifier is now `com.ryuyb.vanguard`.
- Vaultwarden 1.30.5 and 1.37.5 compatibility fixes and expanded integration
  coverage for organization management and account changes.

## [0.2.0] - 2026-12-22

- Attachments: add, download, open and delete file attachments on ciphers.
- Organizations: browse shared collections, create, rename and delete
  collections, create and edit organization ciphers, and move personal
  ciphers (one or in bulk) into an organization.
- Bitwarden Send: create, share and manage text and file Sends.
- Import and export: Bitwarden JSON (plain or password-encrypted with
  Argon2id), Bitwarden ZIP with attachments, Bitwarden CSV, 1Password
  `.1pux`, Apple Passwords CSV and browser CSVs.
- Vault parity: TOTP one-time codes, master password re-prompt, password
  history, cards and identities, SSH keys, bulk actions, folder tree and
  in-order search.
- Unlock with a PIN on macOS, Windows and Linux.
- Paste the username, password or one-time code straight into the field
  you were typing in from the quick-access panel.
- Lossless edits: a cipher's wire JSON is kept as the server sent it and
  edits patch that object, so unknown fields (a per-item key, a newer
  server's property) survive a save; `lastKnownRevisionDate` is sent so the
  server refuses a stale edit, and the app names the conflict and resyncs.
- Read-only protection for item types this version does not support: shown
  by their common fields with a badge and hint, but edit, move, trash,
  delete, clone, attach and export are refused; bulk actions skip them.
- Two-step verification at sign-in: authenticator app code, emailed code
  (requested from the server) or recovery code, with "remember this device".
- Security documentation: `docs/SECURITY.md` lists where every key and secret
  lives, the threat model and the known gaps; add the Apache-2.0 `LICENSE`.
- Copying a secret (password, one-time code, card number, security code,
  hidden field, private key, note) marks the clipboard as concealed, so
  clipboard managers keep it out of their history; non-secret copies do not.
- Server connection options in Preferences › Account: extra request headers
  (sent only to the server's host) and a private CA certificate, kept across
  sign-outs and applied to the API client and push socket.
- `recent-apps.json` is written owner-only (0600).
- Vaultwarden 1.30.5 and 1.37.5 compatibility fixes for attachments, two-step
  sign-in, the legacy single-step registration and bulk import.

## [0.1.0] - 2026-12-19

- First release: a password manager of native UI, built with MyGo.
- Log in and sign up against a Bitwarden or Vaultwarden server, and unlock
  with the master password or Touch ID (macOS).
- Vault list, folders, types, search, and a quick-access panel.
- Built-in update window: checks for signed updates from GitHub releases.
