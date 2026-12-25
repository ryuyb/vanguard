# vanguard

A desktop client for [Vaultwarden](https://github.com/dani-garcia/vaultwarden) and Bitwarden, with a 1Password-style quick access panel. Built with [MyGo](https://mygo.run).

![vanguard, the main window](docs/screenshots/vault.png)

## What it does

vanguard talks to a self-hosted Vaultwarden or Bitwarden server with the
Bitwarden API and keeps the vault in a three-column window. A separate
panel opens over whatever you are doing, as 1Password's Quick Access does.

- Summon the panel from any app with `⌘⇧Space` (`Ctrl+Shift+Space` off
  macOS), search the vault by name or by letters in order, and press `→`
  to open the chosen item's fields.
- Press `Enter` on the username, password or one-time code in the panel,
  and it lands in the input field you were typing in before; the clipboard
  is restored after. Other fields copy to the clipboard.
- Sign in with two-step verification when the account has it on: an
  authenticator app code, an emailed code, a recovery code, a YubiKey OTP,
  Duo or a WebAuthn security key, with "Remember this device" when the
  server offers it.
- Unlock with Touch ID on macOS, or with a PIN on macOS, Windows and
  Linux.
- Create, rename and delete passkeys on login items: credentials use
  Bitwarden's encrypted FIDO2 format so they sync with other clients, and
  WebAuthn registration/assertion logic validates relying parties, user
  handles and signature counters. The macOS AutoFill credential-provider
  extension package lives under `internal/passkey/autofill/macos`.
- Optionally serve the vault's SSH keys to local OpenSSH clients through a
  read-only SSH agent (Unix socket on macOS and Linux, named pipe on
  Windows), asking before each signature or following the vault lock state.- Edits are patched onto the server's own copy, so fields this version
  does not know survive a save, and an item changed on another device is
  refused rather than overwritten.
- Changes made on another device arrive through the server's push socket,
  with a sync status dot in the top bar.
- Installed copies update themselves from signed GitHub releases.
- The interface is in English and Simplified Chinese.

## Contents

- [What it does](#what-it-does)
- [Screenshots](#screenshots)
- [Install](#install)
- [Getting started](#getting-started)
- [Releasing](#releasing)
- [Layout](#layout)
- [Accounts and the lock](#accounts-and-the-lock)
- [Talking to the server](#talking-to-the-server)
- [Live sync and the top bar](#live-sync-and-the-top-bar)
- [The window](#the-window)
- [The menu bar](#the-menu-bar)
- [Quick access](#quick-access)
- [Server connection](#server-connection)
- [Security](#security)
- [Automation](#automation)

## Screenshots

### The vault

Three columns: categories on the left, the item list in the middle, the
chosen item's fields on the right.

| Light | Dark |
| --- | --- |
| ![The vault in light mode](docs/screenshots/vault.png) | ![The vault in dark mode](docs/screenshots/vault-dark.png) |

### Global search

⌘K opens a search over the whole vault, with its results in a panel under
the field.

![Global search](docs/screenshots/search.png)

### New item

⌘N opens the new-item dialog: logins, secure notes, cards, identities and
SSH keys.

![The new-item dialog](docs/screenshots/new-item.png)

### Log in, create an account, and the lock screen

| Log in | Create account | Locked |
| --- | --- | --- |
| ![Log in](docs/screenshots/login.png) | ![Create account](docs/screenshots/register.png) | ![Locked](docs/screenshots/locked.png) |

### Preferences

| General | Security | About |
| --- | --- | --- |
| ![General preferences](docs/screenshots/preferences-general.png) | ![Security preferences](docs/screenshots/preferences-security.png) | ![About preferences](docs/screenshots/preferences-about.png) |

### Quick access

A panel summoned from anywhere with `⌘⇧Space` (Ctrl+Shift+Space off
macOS): recent items, a search over the whole vault, and the chosen item's
details with its copy shortcuts.

| Recent items | Search | Details |
| --- | --- | --- |
| ![Quick access list](docs/screenshots/quick-access-list.png) | ![Quick access search](docs/screenshots/quick-access-search.png) | ![Quick access details](docs/screenshots/quick-access-detail.png) |

The screenshots are rendered by the tests, so they stay in step with the
code: see [Getting started](#getting-started).

## Install

macOS and Linux:

```sh
curl -fsSL https://github.com/ryuyb/vanguard/releases/latest/download/install.sh | sh
```

Or, on macOS, with [Homebrew](https://brew.sh) (the cask lives in this
repository, so tap it by URL):

```sh
brew tap ryuyb/tap https://github.com/ryuyb/vanguard
brew install --cask ryuyb/tap/vanguard
```

Windows, in PowerShell:

```powershell
irm https://github.com/ryuyb/vanguard/releases/latest/download/install.ps1 | iex
```

Or download an installer from the
[latest release](https://github.com/ryuyb/vanguard/releases/latest):
`.dmg` for macOS (Apple Silicon and Intel), the setup `.exe` for Windows,
and `.deb` or `.rpm` for Linux. The install scripts put the app in your
user's application folder, with a desktop entry on Linux.

### Opening the macOS app for the first time

The macOS builds are signed ad hoc and not notarized yet, so a copy
downloaded through a browser, and an app installed with Homebrew (which
sets the quarantine flag), is stopped by Gatekeeper. Clear the quarantine
flag, install with `--no-quarantine`, or right-click the app and choose
Open:

```sh
xattr -dr com.apple.quarantine /Applications/vanguard.app
```

## Getting started

Requires Go 1.27.5 or later. The MyGo CLI, the automation client and
lefthook are tools of this module (`go.mod`), so `go tool` runs the
versions it pins.

```sh
# Run the app in development, reloading as the code changes.
go tool mygo dev

# Run the tests.
go test ./...

# Build a release build for one platform into build/.
go tool mygo build -platform darwin/arm64

# Install the git hooks (pre-commit, commit-msg, pre-push) once per clone.
go tool lefthook install
```

### Integration tests against a real Vaultwarden

`go test ./...` skips the tests that need a real server. They live in
`internal/bitwarden/` (`TestRemote…`) and run against a Vaultwarden
container when `VANGUARD_E2E_SERVER` names one: the client's whole API
surface is exercised against `1.38.0` and `1.30.5` in CI (job `integration`),
because the two server versions disagree on details a fake server does not
model. [internal/bitwarden/AGENTS.md](internal/bitwarden/AGENTS.md) has the
full rule and the commands to start both containers locally, and
[docs/vaultwarden-1.38.md](docs/vaultwarden-1.38.md) records what the 1.38.0
upgrade changed for the client.

### Git hooks

`lefthook.yml` runs the checks before they reach CI:

| Hook | Checks |
| --- | --- |
| `pre-commit` | `gofmt` on the staged Go files, `go vet`, `go test`, `mygo i18n check -generated` when a catalog changed |
| `commit-msg` | the subject follows Conventional Commits (the same types the CI pull-request title check accepts) |
| `pre-push` | `go tool mygo vet`, `golangci-lint run ./...`, `go test -race ./...` |

Skip one commit's hooks with `git commit --no-verify` (or `LEFTHOOK=0 git
commit ...`), and skip all of them with `git push --no-verify`. A
`lefthook-local.yml` overrides jobs for your own clone only.

### Regenerating the screenshots

The screenshots in `docs/screenshots/` come from the UI's own renderer,
headless:

```sh
SCREENSHOTS="$PWD/docs/screenshots" \
  go test ./internal/app ./internal/launcher -run TestWriteScreenshots -count=1
```

## Releasing

Releases are cut from a tag: the version in `mygo.json` and the matching
section of `CHANGELOG.md` must agree with it.

```sh
# 1. Bump mygo.json's "version" and add a "## [x.y.z] - YYYY-MM-DD" section
#    to CHANGELOG.md, then commit.
# 2. Tag and push; .github/workflows/release.yml does the rest.
git tag v0.2.0
git push origin v0.2.0
```

The workflow checks the tag against `mygo.json`, runs `go vet` and
`go test`, creates a draft GitHub release, and builds and uploads macOS,
Windows and Linux (with their signed update archives, deltas and
`update-<target>.json` manifests) on one runner each. Review the draft and
publish it:

```sh
gh release edit v0.2.0 --repo ryuyb/vanguard --draft=false
```

Installed apps check the latest published release and update themselves
through the update window (`mygo.Use(updater.Plugin)`); development builds
never check. Updates are signed with the Ed25519 key whose public half is in
`mygo.json`'s `updates.publicKey` and whose private half is the
`MYGO_UPDATER_PRIVATE_KEY` repository secret. See
[docs/design/auto-update-release.md](docs/design/auto-update-release.md) for
the full design.

The Homebrew cask in `Casks/vanguard.rb` follows the latest published
release: `.github/workflows/homebrew.yml` regenerates its version and macOS
DMG checksums when a release is published, on `workflow_dispatch`, and
every 6 hours as a fallback, then commits it to `main`. See
[docs/design/homebrew-tap.md](docs/design/homebrew-tap.md).

## Layout

```
main.go                  app.Run() and the e2e build tag's import
internal/crypto/         Bitwarden KDF, EncString, RSA, TOTP
internal/vault/          domain: Cipher, Folder, Vault, filters, folder tree, seed
internal/bitwarden/      Vaultwarden client: HTTP, wire, session, SignalR push
internal/launcher/       quick-access panel over the vault + window sizer
internal/keys/           platform accelerator spelling for keycaps
internal/theme/          type colors and icons shared by the window and panel
internal/biounlock/      Touch ID unlock: Secure Enclave key wrapping (Swift)
internal/app/            the window: theme, view, search, sidebar, list, detail, editor, auth
```

Packages depend one way: `app` → `bitwarden` / `vault` / `launcher` / `theme` → `crypto`.
`vault`, `crypto` and `keys` depend on nothing in the module.

## Accounts and the lock

A new install opens on the log-in form: the server address first, then an
email address and a master password, with a "remember my email" check box,
and a link to create an account. The sign-up form starts with the same
server field, then asks for a name, the email, the master password twice
(with a strength meter that follows length and the kinds of characters),
and an optional hint.

The server address defaults to `https://vault.bitwarden.com` and takes any
Vaultwarden or Bitwarden server URL: it must be an http or https address
with a host, trailing slashes are trimmed, and an invalid one is refused
with a message under the field. The address the account used is remembered
for the next log-in or sign-up form, and the unlock screen shows its host
under the account's name.

`internal/app/auth.go` holds the three screens and the session they belong to. The
window's view switches on a key (`view()`'s `ui.DynamicOn`): log-in,
sign-up, the vault's three columns, or the unlock form, which shows while
the vault is locked. Logging in or signing up opens the vault at All items;
Lock now in the user's menu (or ⌘L) puts the unlock form in its place, with
the account's hint under its name; Unlock takes the master password again,
a wrong one says so and clears the field; Sign out (⇧⌘Q) and the unlock
form's Log out return to the log-in form and forget what was revealed. A
locked vault keeps its items in the vault; the sleight is only in what
shows.

Without a server session (the tests' seeded vault) the forms open the
in-memory vault as a mock. The real app (`main.go` → `app.Run()`, which sets
`online`) talks to the server instead.

### Touch ID

On macOS the lock screen also offers **Unlock with Touch ID**. The vault's
user key is wrapped by a Secure Enclave P-256 key bound to the enrolled
fingerprints and the envelope is stored in `touchid.json` (0600) under the
user data directory; where the Secure Enclave is unavailable the app falls
back to a session-only in-memory gate. See
[docs/design/touchid-unlock.md](docs/design/touchid-unlock.md).

### PIN

On macOS, Windows and Linux, **Preferences → Security** lets you set a custom
PIN (at least 4 characters of any kind) to unlock the vault without typing the
master password every time. By default the app requires the master password
once after a restart and keeps only an Argon2id + AES-256-GCM envelope in
memory (silently re-hydrated after unlock via the `userKey`-encrypted PIN in
`pin.json`); turning off *Require master password on restart* stores the
Argon2id envelope on disk (`0600`) for direct cold-start PIN unlock. Five
consecutive wrong attempts destroy the PIN credentials and fall back to the
master password. See
[docs/design/pin-unlock.md](docs/design/pin-unlock.md).

## Talking to the server

`internal/bitwarden/` (`api.go`, `session.go`, `wire.go`, `notify.go`) is the
Bitwarden/Vaultwarden client. A session (`session.go`) holds one account's keys and its HTTP
client (`api.go`). Logging in mirrors what the official clients do:

1. `POST {identity}/accounts/prelogin` for the email's KDF (PBKDF2-SHA256
   or Argon2id, with its iterations/memory/parallelism).
2. Derive the 32-byte master key (`internal/crypto/crypto.go`), stretch it with
   HKDF-SHA256 (`enc`/`mac`), and hash it again for the value the server
   checks (`masterPasswordHash`).
3. `POST {identity}/connect/token` (grant `password`, scope
   `api offline_access`, `client_id=desktop`, the device claims and the
   `Bitwarden-Client-Version` header) for the tokens and the wrapped user
   key.
4. Unwrap the 64-byte user key with the stretched master key: its first
   half encrypts, the second authenticates (`AesCbc256_HmacSha256_B64`,
   type 2 EncStrings).
5. `GET {api}/sync`: folders and ciphers come back as EncStrings and are
   decrypted with the user key (`wire.go`); organization ciphers, which
   need an org key, are skipped.

Sign-up makes a new user key, wraps it, makes an RSA-2048 key pair and
wraps its private key, asks for the registration token, then registers
with the old-format `masterPasswordHash`/`key`/`keys` body and logs in.

Every edit goes to the server and the answer replaces what the vault
holds: `POST /ciphers`, `PUT /ciphers/<id>`, the `partial` route for the
favorite/folder, `PUT /ciphers/<id>/delete` and `/restore`, `DELETE
/ciphers/<id>`, and the folder routes. A cipher body carries
`encryptedFor` (the account's ID, read from the JWT's `sub`): Vaultwarden
2026.6 refuses a cipher without it. A folder's name is its whole path
("Work/Dev"), and the missing parent levels are made first.

Locking drops the keys; unlocking re-derives the master key and unwraps
the user key again. Signing out closes the push socket and forgets them.

## Live sync and the top bar

`internal/bitwarden/notify.go` holds the WebSocket notice listener: `{notifications}/hub?
access_token=<jwt>`, SignalR's MessagePack protocol (the JSON handshake,
records separated by 0x1e, a msgpack invocation `ReceiveMessage` with a
`Type` and `Payload`). A notice asks for a sync (`beginSync`), debounced so
a burst becomes one sync; a `LogOut` event signs out. The socket pings
every 15 seconds and reconnects with backoff; a refresh of the access
token is picked up on the next dial.

The top bar shows, for a server session, a dot that is green while the
push socket is up and the sync state ("Synced 20:09", "Syncing…") with the
server's host on hover. The user's menu's Sync now (⌘R) syncs at once.

## The window

Three columns, as vaults lay theirs out:

```
┌──────────┬─────────────┬──────────────────────┐
│ All Items│  Search     │  GitHub              │
│ Logins   ├─────────────┤  Logins              │
│ Cards    │  Alma     ★ │  ──────────────────  │
│ Notes    │  GitHub   ★ │  Username  avery     │
│ Favorites│  Cloudflare │  Password  ••••••    │
└──────────┴─────────────┴──────────────────────┘
```

A `ui.Sidebar` of categories with their counts, a `ui.SearchField` over a
`ui.List` of items, and the chosen item's fields. Two `ui.Split`s divide
them, each draggable and each with minimums; the widths live in signals, so
they can be saved with the window's state.

The items are listed favorites first, then by name, and the query matches
the name, the username and the URL. A password shows as dots of its own
length until Show is pressed; `copyText` puts it on the clipboard and
`openURL` opens the site.

## The menu bar

The app lives in the menu bar (macOS) or the notification area. Its close
button hides the window instead of closing it, and the app leaves the Dock
with it: `SetActivationPolicy(ActivationPolicyAccessory)` while hidden,
`ActivationPolicyRegular` while the window shows.

| Action | Result |
| --- | --- |
| Close button, or ⌘W | Window hides, Dock icon goes |
| Menu bar icon, clicked | Window shows, Dock icon comes back |
| Menu bar icon, right-clicked | A menu: Open, Quick Access…, Preferences…, Check for Updates…, Quit |
| Dock icon, clicked | Window shows |

The process stays up while hidden, so the window keeps its state. Quit from
the menu bar's menu (or ⌘Q), which `OnBeforeQuit` lets through to a real
close. `OnWindowAllClosed` is registered so that hiding the last window does
not quit the app.

Linux and Windows have no activation policy: `SetActivationPolicy` there does
nothing, and the window hides to the notification area alone.

## Quick access

A panel summoned from anywhere with `Cmd+Shift+Space` (Ctrl+Shift+Space off
macOS), or from the menu bar icon's menu, after
[Spotlight and Raycast](https://mygo.run/zh/docs/launchers).

Summoned with nothing typed it shows the vault's items opened last (then
favorites, then the latest changed), as Spotlight does before a search;
typing searches the whole vault: names starting with the query sort first,
then names with a word starting with it, then names containing it, then
names with its letters in order (`gh` finds GitHub), and finally items
whose username, websites, notes or identity details hold the query. The
trash never shows. The panel only searches while the vault is open and
unlocked; otherwise it says to unlock it.

| Key | Does |
| --- | --- |
| Type | Search the vault |
| ↑ ↓ | Choose, wrapping around the ends |
| → | Open the chosen item's details in the panel |
| Enter | Show the chosen item in the window; on the details, paste Username, Password or One-time code into the previous input field (or copy other fields) |
| ← | Back to the list from the details |
| ↑ ↓ | On the details, choose a field (wrapping around the ends) |
| Esc | Clear the query, then hide (on the details, back to the list) |
| ⌘C | Copy the chosen login's username (on the details, the item shown); with text selected in the search field, copies the selection |
| ⇧⌘C | Copy the password |
| ⌘T | Copy the current one-time code |

Choosing an item clears whatever filter would hide it and selects it, and
shows the main window from the menu bar.

→ opens the item's details in the same panel, as 1Password's Quick Access
does: a header with the back button, the type's icon tile, the name and its
type and folder, then one card of the item's fields in the main window's
order, and a footer. ↑ ↓ choose a field, tinted with the accent and scrolled into
view; the page opens on its first field, as the list opens on its first
row, and Enter copies the chosen one. The fields the copy shortcuts take
(username, password and one-time code) show their keys at the row's end, and
the shortcuts work on that page too; the footer names the keys that leave it
(← or Esc, Back) beside ↑↓ (Choose field) and the copy of the chosen field.
Secrets reveal with the eye and websites open in the browser, and the
footer's `↵ Copy …` names the field chosen. Secrets show masked
until revealed, and go back to masked when the page closes, the panel
hides, or the item goes; ← or Esc returns to the list with its query and
chosen row kept. The detail page sizes itself the same way the list does,
through the sizer, and scrolls its fields when they outgrow 560 DIPs.

The panel is as tall as its rows, and grows downwards: one result is a
strip, and a long list stops at 520 DIPs and scrolls within that. `height`
counts the chrome the rows do not take (search row, footer, list padding,
and the recent items' heading when it shows); the sizer keeps the top edge
where it is as the height changes.

A jump of several rows animates, stepped by a frame loop: `nextHeight` eases
out over about 215ms, and stops when it arrives. A change of one row, what
each key typed makes, lands in one step instead, so the panel keeps up with
the typing, and so does every change when the desktop asks for less motion.

That stepping is `sizer` (`internal/launcher/sizer.go`), which knows nothing of launchers: it
takes the height its content asks for and moves the window to it. A launcher
says `size.Want(height(rows, cols))` and is done.

It is a panel (a nonactivating `NSPanel`), so it floats over every app and
takes the keyboard without stealing the active app's menu bar. It hides
rather than closes on Esc, ⌘W or a click elsewhere, so summoning it again is
instant.

The item IDs opened last are kept in `recent-apps.json` under
`PathUserData`, and read back at each summon. Each row draws the item's
type tile and color from `internal/theme`, as the main window's list does.

## Server connection

A Vaultwarden server behind a reverse proxy that asks for extra request
headers (Cloudflare Access, an SSO gateway) or signs with a private CA can
be reached from **Preferences › Account › Server connection**. Headers are
one `Name: value` per line; the CA is PEM text. Both apply to whoever signs
in to that server address, so they can be set before signing in.

The headers go only to the server's own host — the API, identity, config and
push-socket requests — never to an attachment URL or redirect on another
host. A private CA is added to this client's trust roots for the session,
not to the system keychain. The options are saved in `state.json` and
restored with the account. See [docs/SECURITY.md](docs/SECURITY.md) for what
the app does and does not protect here.

## Security

Your master password and decrypted vault keys never leave the computer; the
server only sees encrypted vault data. Touch ID wraps a local copy of the
vault key with a Secure Enclave key, PIN unlock uses an Argon2id + AES-GCM
envelope, and copied secrets carry the platform's concealed-content mark
(so clipboard managers skip them) and clear themselves after 30 seconds by
default.

The **Security watchtower** checks weak and reused passwords and the
account's two-step-login status on this device. Optional Have I Been Pwned
breach checks are off by default; after explicit confirmation they send
only the first five characters of each password's SHA-1 hash, never
the password, username or URL, keep results in memory only, and clear
them on lock or sign-out.

[docs/SECURITY.md](docs/SECURITY.md) has the full table of where every key
and secret lives, the threat model, and the known gaps. Please report
vulnerabilities privately through GitHub's Security tab rather than a public
issue.

## Automation

The [automation plugin](https://mygo.run/zh/docs/plugins/automation) drives
the running app from outside: read its elements, press, fill, click, type,
screenshot. It is opt-in twice, and both live here.

`automation.go` (root package) imports the plugin behind the `e2e` build tag, so no release
build carries it. `go.mod` pins `mygo-automation`, the client, as a tool of
this module: `go tool mygo-automation` always runs the version of MyGo that
`go.mod` requires, across upgrades and machines.

```sh
# Build a test build, and start it listening on a socket.
go build -tags e2e -o build/vanguard-e2e .
MYGO_AUTOMATION=/tmp/vanguard.sock build/vanguard-e2e

# Drive it (another shell).
go tool mygo-automation open --socket /tmp/vanguard.sock
go tool mygo-automation snapshot -i
go tool mygo-automation press @e6 --settle
go tool mygo-automation screenshot /tmp/shot.png
go tool mygo-automation close
```

Absent `MYGO_AUTOMATION`, the plugin does nothing. Its socket is made `0600`
and only the user can reach it.

`mygo dev` builds with the tags in `GOFLAGS`, so the same works against the
development app, which reloads as the code changes:

```sh
GOFLAGS=-tags=e2e MYGO_AUTOMATION=/tmp/vanguard.sock go tool mygo dev
```

The full workflow is `snapshot → act with --settle → read the diff`. Load it
before the first command, rather than guessing:

```sh
go tool mygo-automation skills
```

Agents that read skills find `.agents/skills/mygo-automation/SKILL.md`, the
discovery stub that points there.
