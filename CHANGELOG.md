# Changelog

All notable changes to vanguard are documented here. The section of a
version is the release notes the update window shows; its heading must read
`## [<version>] - <date>` or `## <version>`.

## [Unreleased]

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

## [0.1.0] - 2026-12-19

- First release: a password manager of native UI, built with MyGo.
- Log in and sign up against a Bitwarden or Vaultwarden server, and unlock
  with the master password or Touch ID (macOS).
- Vault list, folders, types, search, and a quick-access panel.
- Built-in update window: checks for signed updates from GitHub releases.
