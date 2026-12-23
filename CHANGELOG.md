# Changelog

All notable changes to vanguard are documented here. The section of a
version is the release notes the update window shows; its heading must read
`## [<version>] - <date>` or `## <version>`.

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
