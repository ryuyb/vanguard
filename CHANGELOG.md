# Changelog

All notable changes to vanguard are documented here. The section of a
version is the release notes the update window shows; its heading must read
`## [<version>] - <date>` or `## <version>`.

## [Unreleased]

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
