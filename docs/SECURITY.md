# Security

vanguard is a desktop client for Vaultwarden and Bitwarden servers. It uses
the same end-to-end encryption as the official clients: the server only ever
sees encrypted vault data, and your master password never leaves the computer.

## Reporting a vulnerability

Please do not open a public issue. Use the repository's private
**Security › Report a vulnerability** tab
([GitHub Security Advisories](https://github.com/ryuyb/vanguard/security/advisories/new))
and include the steps to reproduce. You should get an answer within a week.

Problems in Vaultwarden or Bitwarden themselves belong to those projects.

## Where secrets live

| Secret | Where | Protection |
|---|---|---|
| Master password | Memory only, during sign-in and unlock | Never stored or sent. Only the derived *master password hash* goes to the server, at sign-in. |
| Master key / stretched key | Memory only, while unlocked | Derived with PBKDF2-SHA256 or Argon2id from the KDF settings the server reports. Cleared when locking (`Session.DropKeys`). |
| User key (vault key, 64 bytes) | Memory while unlocked | On disk only as the server's *encrypted user key* (wrapped with the stretched master key, AES-256-CBC + HMAC-SHA256). |
| User key for Touch ID | `touchid.json` (0600, under `PathUserData`) | AES-256-GCM under a key from ECDH with a **Secure Enclave** P-256 key whose access control is `.privateKeyUsage` + `.biometryCurrentSet`. Enrolling a new finger or removing Touch ID invalidates the key, and the master password is then required. Where the Secure Enclave is unavailable, the app falls back to an in-memory-only envelope that never touches disk (session mode; a restart asks for the master password). |
| User key for PIN | `pin.json` (0600) | Argon2id (64 MiB, 3 iterations, 4 lanes) + AES-256-GCM envelope of the user key. In the default *session* mode the PIN is only an in-memory envelope and `pin.json` holds the user-key-encrypted PIN for silent re-hydration after a restart; in *persistent* mode the Argon2id envelope is stored for cold-start PIN unlock. Five consecutive wrong attempts destroy the PIN credentials. |
| Vault cache | `vault-cache.json` (0600) | The server's sync payload exactly as it arrived: every name, username, password, site, note and custom field is still an EncString encrypted under the user key. Item IDs, types, dates and folder IDs are visible. |
| Generator history | `generator-history.json` (0600; per account under `accounts/<accountId>/`, or at the root for the legacy first account) | Up to 20 recent generated secrets, encrypted with AES-256-GCM under an HKDF-SHA256 key derived from the unlocked user key; the header (version, account, user, server, nonce) is bound into the AAD and holds no secrets. Locking clears it from memory; sign-out, account removal, or Clear deletes the file. |
| Trusted-device material | `device-trust.json` (0600; per account under `accounts/<accountId>/`, or at the root for the legacy first account) | Local device-verification metadata sealed with AES-256-GCM under an HKDF-SHA256 key derived from the account's user key, with account, server, email, and device ID authenticated in the AAD. Written only after a verified sign-in succeeds; never written on cancelled, failed, or expired challenges. Sign-out or explicit trust revocation deletes this file and clears the server-side device token binding (`PUT /api/devices/identifier/{id}/clear-token`) for that account alone. |
| Account state | `state.json` (0600) | Server address, e-mail, KDF parameters, the wrapped user key, the user-key-sealed OAuth tokens (`encryptedTokens`), preferences, and optional server connection options (see below). Never holds the master password, master key, user key, or plaintext tokens. |
| Refresh token / access token | Memory while unlocked; on disk only inside `encryptedTokens` in `state.json` | Encrypted with the user key (AES-256-CBC + HMAC-SHA256). Dropped from memory when locking (`Session.DropKeys`) and cleared from the HTTP client. |
| Server connection options (extra request headers, private CA certificate) | `state.json` | Plain text in the user's private data directory. The headers are a reverse-proxy credential (for example a Cloudflare Access token), not vault material; see "Server connection options" below for what the app does and does not protect. |
| Attachments | On the server; decrypted copies only while downloaded | Each attachment has its own 64-byte key (encrypted with the vault key) and is uploaded/downloaded as an encrypted buffer (type 2 EncArrayBuffer, AES-256-CBC + HMAC-SHA256). A downloaded copy is written with 0600 permissions at the path the user chose in the Save dialog; the plaintext in memory is cleared after the write. |
| One-time codes (TOTP) | Inside the login item, encrypted with the vault key | Computed locally from the `otpauth://` secret; never sent to the server. |
| Passkeys | Inside the login item (`login.fido2Credentials`) | Every credential field (credential ID, private key, relying party, user handle, username, counter, discoverable flag) is encrypted with the vault key; only `creationDate` is clear. The PKCS#8 private key is decoded into memory only while signing, cleared immediately, and never logged, copied to the clipboard, or written to unencrypted files. The macOS AutoFill extension never receives private keys: it asks the main app over XPC, which authorizes the user before decrypting a locked vault. |
| SSH agent key material | Memory only while the vault is unlocked and the agent is enabled | Private keys are copied from unlocked vault items into a snapshot guarded by a mutex; locking, signing out or disabling the agent clears and replaces the snapshot. Each signature parses a signer for that request only and discards it. Never written to disk, logged, or shown in prompts. The agent endpoint is a Unix socket (`0600` in a `0700` current-user directory) or a current-user-only Windows named pipe. |
| Breach-check prefix cache | Memory only, while unlocked | Five-character SHA-1 prefixes of vault passwords and the suffix→count rows returned by Have I Been Pwned, kept in an LRU of at most 256 prefixes for 24 hours. Cleared on lock, sign-out or when breach checks are turned off; never logged and never written to disk. |
| Website icon cache | `icon-cache/` (`0700` dir, `0600` files, under `PathUserData`) and in-memory LRU (up to 256 icons) | Opt-in and **off by default** (**Preferences › General › Website icons**). Stores raw fetched favicons on disk under SHA-256 hashed filenames (no plaintext domain names in filenames) with a 30-day TTL and 500-file / 32 MiB cap. Locking drops in-memory icons and cancels in-flight downloads; turning the switch off, clearing the offline cache, or signing out all accounts deletes the disk cache as well. |

Files live in `PathUserData` (`~/Library/Application Support/vanguard` on
macOS, `$XDG_CONFIG_HOME/vanguard` or `~/.config/vanguard` on Linux, and the
user's config directory on Windows; the exact folder is shown in
**Preferences › About › Data directory**). They are written atomically
(temp file in the same directory, `Sync`, rename) and the sensitive ones are
created 0600 in the user's data directory. `recent-apps.json` holds only the IDs
of recently opened items (0600); `window-state.json`, `updater.json` and
`logs/` hold window geometry, update preferences and operational logs only.

## What the app does to limit exposure

- **Locking and timeout actions**: locking drops every key, the decrypted
  vault and the server connection: `Session.DropKeys` clears the master key,
  the stretched key, the user key and its halves, and (when sealed tokens
  are present) drops the plaintext tokens from memory and from the HTTP
  client. Auto-lock after inactivity, on OS screen lock, and on sleep are on
  by default, with a configurable timeout action (**Lock** by default, or
  **Log out** globally or per account). When set to **Log out**, timing out
  runs the same sign-out cleanup boundary for that account only — clearing
  in-memory keys, OAuth tokens, PIN/Touch ID envelopes and local caches while
  preserving non-secret server and remembered-email settings for re-login —
  without deleting the account on the server or affecting other signed-in
  accounts.
- **Clipboard**: copying a secret — a password, one-time code, card number,
  security code, hidden custom field, SSN, passport/licence number, national
  identification number, bank account number, PIN, SWIFT code, IBAN, private
  key, or any note — writes the clipboard with the platform's
  confidential-content mark: macOS's `org.nspasteboard.ConcealedType`
  (written for this host only, which keeps it off Universal Clipboard),
  Windows' `ExcludeClipboardContentFromMonitorProcessing` (keeps it out of
  clipboard history and off the user's other devices), and KDE's
  `x-kde-passwordManagerHint`. What a clipboard manager does with the mark is
  its own choice. Copied text is cleared after 30 seconds by default, and
  only if the clipboard still holds the copied value. Non-secret copies
  (usernames, websites, cardholder name, expiry date, public key, fingerprint)
  carry no mark.
- **Quick Access copy and paste**: Enter on the detail page pastes a
  username, password or one-time code into the previously focused app when
  auto-paste has captured a target; the clipboard is restored afterwards.
  The paste writes a transient (and, for a password or code, concealed)
  clipboard entry and restores the previous clipboard only if the clipboard
  still holds what was written. If auto-paste is unavailable or fails, the
  value is copied with the same concealed rule as a normal copy.
- **Reprompt**: items marked "master password required" (`reprompt = 1`)
  gate copying and revealing of their secrets, in the main window and in
  Quick Access, behind a master-password verification against the wrapped
  user key (offline; works after Touch ID or PIN unlock).
- **Account management** (**Preferences › Account › Manage account…**):
  changing the master password, KDF or email re-wraps the same user
  key locally and on the server without re-encrypting the vault. After a
  master-password or KDF change the client renews its own session tokens
  on the same device using the new master password hash, so the current
  session keeps syncing while the vault stays unlocked; if two-step sign-in
  prevents that automatic renewal it stays locally unlocked and asks for a
  fresh sign-in before server sync. The new master password, verification codes and confirmation inputs live only in
  memory, are cleared when the dialog closes, the account locks or the app
  quits, and are never logged. Changing email requires a server-sent code,
  then signs out only that account and clears its local tokens, cache, PIN
  and Touch ID enrollment; deleting an account requires the current master
  password and the account email, and local state is removed only after
  the server confirms deletion.
- **Server connection options** (**Preferences › Account › Server
  connection**): extra request headers for a reverse proxy in front of the
  server, and a private CA certificate. The headers are sent only to the
  server's own host: the API, identity, config and push-socket requests,
  not to signed attachment URLs or redirects on other hosts. A private CA
  is *added to* the system's trust roots for this client only, never to the
  system keychain. Both are stored in `state.json` in plain text; do not put
  vault material in them. The dialog validates header names, single-line
  values and that the PEM parses before saving.
- **Passkeys**: login items create, rename and delete passkeys stored in
  Bitwarden's `login.fido2Credentials` format (ES256/ES384/ES512, stored as
  base64url PKCS#8). WebAuthn registration and assertion logic in
  `internal/webauthn` validates the relying party ID against the origin,
  challenge, client-data type, user presence/verification flags, user handle,
  allowed/excluded credential lists, and the signature counter. A counter of
  zero stays zero (Bitwarden's synced-passkey behavior, so RP-side clone
  detection is only enforced once a non-zero counter exists); a non-zero
  counter advances on every assertion, is verified to increase, and is
  persisted before the assertion is returned. Credential IDs from other
  clients (`b64.` prefix), unknown per-credential server fields, legacy
  metadata-only passkeys, and Vaultwarden 1.30.5's PascalCase keys are
  preserved. A credential whose fields fail to decrypt is kept raw as
  unreadable instead of failing the cipher or sync; a plaintext private key
  from the wire is never trusted. If a server accepts a cipher write but
  drops the passkeys from its answer, the app says the item was saved but its
  passkey data was dropped (other changes are on the server), and resyncs; a
  stale edit triggers the same conflict toast and resync as any other edit.
  Deleting a passkey needs the confirmation dialog and writes an explicit
  empty array so the deletion syncs. macOS AutoFill requests are handled by
  `internal/passkey/autofill`: a locked vault is unlocked with local
  authorization (Touch ID) before any passkey is read; discovery offers only
  discoverable credentials for the exact relying party; assertions check the
  allowed list and user handle and enforce required user verification and
  reprompt logins; assertions for the same credential are serialized so
  concurrent requests cannot reuse a signature counter. A recent local
  authorization is reused for at most two minutes and only for the same
  relying party (a list→assert flow); reprompt-marked items always authorize
  afresh. The no-interaction path never authorizes, never decrypts a locked
  vault, and returns `userInteractionRequired` instead. The XPC listener pins
  the extension's signed bundle identifier with
  `setCodeSigningRequirement`, so only the signed AutoFill extension can call
  it.
- **Edits patch the server's own JSON**: the wire cipher is kept exactly as
  the server sent it (`vault.Cipher.Raw`), and an edit is applied onto that
  object — so fields this version does not model (a per-item `key`, a newer
  server's property, a passkey blob) survive the save. The copy's
  `revisionDate` goes back as `lastKnownRevisionDate`, so the server refuses
  an edit made from a stale copy instead of silently overwriting a change
  made elsewhere; the app names the conflict, closes the editor and resyncs.
  The `data` blob newer servers include is dropped from the request, since
  sent back unchanged it would win over the fields just edited.
- **Unknown item types are read-only**: all eight standard types (login,
  secure note, card, identity, SSH key, bank account, driver's license and
  passport) are modelled and editable, including preserving unknown fields
  inside their payloads. An item whose numeric type is beyond those (a newer
  server's future type) is kept and shown by its common fields (name, folder,
  favorite) but its type-specific payload is left encrypted and unread.
  Editing, moving, trashing, deleting, cloning, attaching and exporting it
  are refused, and the app shows a read-only badge and hint; its encrypted
  data stays intact on the server and in the raw cache snapshot. Bulk actions
  skip it with a note.
- **Two-step sign-in**: when the token endpoint answers `invalid_grant` with
  `TwoFactorProviders`, the app offers the enabled providers it supports:
  authenticator app (TOTP), emailed code (requested from
  `/api/two-factor/send-email-login`), recovery code, YubiKey OTP, Duo and
  WebAuthn. Only providers listed by the server are offered. YubiKey OTPs
  are validated as 44-character modhex locally before submission. Duo and
  WebAuthn are completed only through trusted system entry points: Duo
  opens its HTTPS prompt in the system browser (newer servers send a
  trusted `api-*.duosecurity.com`/`duofederal.com` `AuthUrl`; older servers
  get a one-shot 127.0.0.1 page that frames Duo's own prompt), and WebAuthn
  opens the server-hosted `webauthn-connector.html` page so the platform
  authenticator sees the server's RP ID. The browser returns results through
  `bitwarden://duo-callback` or `bitwarden://webauthn-callback`, which are
  accepted only for a prompt the app opened and has not timed out or
  cancelled; both providers also accept a manually pasted callback or code
  as a fallback when the system hands the scheme elsewhere. No page is
  embedded in the app and no master password or vault credential enters it.
  "Remember this device" sends the server's `TwoFactorToken` back only in
  request forms when present; the app seals it with the account's user key
  in `state.json` (`encryptedTwoFactorToken` and the `trustedDevices` list
  keyed by server and email) and sends it as the remembered device on later
  sign-ins, including after signing out. It is cleared when the server
  challenges again or when "Remember this device" is not chosen. Codes,
  Duo tokens, WebAuthn assertions and the remembered token are never logged
  or written in plaintext, and the master password is never stored.
- **New-device email verification & Login with Device**: when the token
  endpoint answers a `device_error` / new-device verification challenge for
  an unrecognized device, the client blocks entry to the vault until an
  emailed `newDeviceOtp` code succeeds (and supports resending via
  `/api/accounts/resend-new-device-otp` when exposed by the server, without
  bypassing verification). Cancelling, closing, or letting a code expire
  scrubs the in-memory password and writes no trusted-device state. For
  passwordless **Log in with device** (`/api/auth-requests`), the requesting
  device generates a fresh ephemeral RSA-2048 key pair and a 25-character
  random access code in memory, derives a 5-word EFF fingerprint matching
  code from `HKDF-Expand(SHA-256(spkiDER), email)`, and polls until the
  request is approved, denied, cancelled, or expired. Each request is
  strictly single-use (anti-replay): completing, cancelling, denying, or
  timing out immediately zeroes the ephemeral private key and access code.
  On the approving device, requests are routed strictly per account slot,
  refused whenever the target account is locked (re-checked before and after
  re-verification), and require explicit local re-verification (offline
  master password check or Touch ID) before wrapping the user key under the
  requesting device's ephemeral RSA public key (type 4 RSA-OAEP). Neither
  the master password, master password hash, plaintext user key, nor
  decrypted vault is ever transmitted; the 5-word matching code is for
  visual confirmation only and is never accepted as a sole credential.
- **Enterprise SSO / OIDC sign-in**: desktop SSO acts strictly as a public
  OAuth 2.0 / OIDC client (`client_id=cli`, with no embedded client
  secret). Before opening the system browser, the client discovers server SSO
  capabilities (`/api/config`, `/api/organizations/domain/sso/verified`, and
  `/identity/sso/prevalidate`), validates the authorization URL against the
  configured server's origin without allowing HTTP downgrade for HTTPS
  servers, generates fresh CSPRNG PKCE (`S256`, 384-bit verifier), 256-bit
  `state`, and 256-bit `nonce`, and binds an ephemeral loopback-only listener
  on `http://localhost:8065`–`8070` (bound strictly to loopback interfaces
  `127.0.0.1` / `::1`) with a short timeout (3 minutes by
  default). The callback handler enforces loopback peer address, exact `Host`
  match (defending against DNS rebinding), `GET` method, exact path, rejects
  cross-origin browser fetch probes (`Origin` / `Sec-Fetch-Mode`), verifies
  `state` and `nonce` in constant time, and rejects arbitrary URLs and
  duplicate/replayed callbacks. Authorization codes, PKCE verifiers, `state`,
  `nonce`, `ssoToken`, OAuth tokens, and OIDC assertions are kept strictly in
  memory, never written to logs, and scrubbed immediately on cancellation,
  timeout, invalid callback, or completion. No session or partial token is
  persisted until vault key decryption succeeds according to the server's
  `UserDecryptionOptions` (local master password unwrap, HTTPS Key Connector,
  or Trusted Device material without bypassing master-password, 2FA, or
  device-verification policies). Locking and signing out an SSO account reuse
  the same per-account cleanup boundaries and never disturb other accounts.
- **Security watchtower and breach monitoring**: weak-password
  scoring, reused-password grouping and the account's
  two-step-login status are evaluated on this device from decrypted data
  and the sync profile; results exist only in memory and are cleared on
  lock and sign-out. Optional Have I Been Pwned breach checks are **off by
  default** and require explicit confirmation the first time. When enabled,
  the app sends `GET https://api.pwnedpasswords.com/range/{prefix}` with
  `Add-Padding: true` and a generic `vanguard/<version>` User-Agent, where
  `prefix` is the first five uppercase hexadecimal characters of the
  password's SHA-1 hash. It never sends the password, its
  full hash, usernames, e-mail addresses, websites, server addresses,
  account IDs or device identifiers, does not log requests or responses,
  and keeps responses only in memory (LRU of 256 prefixes, 24-hour TTL).
  Turning the switch off cancels requests and clears the cache
  immediately; the check then shows as unchecked, never passed. A timeout,
  TLS error, HTTP error or rate limit keeps any earlier result and marks
  the check unavailable rather than passed; automatic scans do not retry
  failed prefixes in a loop.
- **SSH agent**: an opt-in, read-only local agent that lets OpenSSH clients
  list and sign with the vault's SSH keys (see
  [docs/design/ssh-agent.md](design/ssh-agent.md)). It is off by default and
  creates no endpoint until enabled. Only `REQUEST_IDENTITIES` and
  `SIGN_REQUEST` are served; adding, removing or changing keys is refused.
  The default *ask every time* mode shows the key name, computed SHA-256
  fingerprint, requested algorithm and a digest prefix of the data (never
  the data itself), and accepts only the current request; denial, dismissal,
  client disconnect, a 60-second timeout, vault lock or sign-out produce no
  signature. The optional *follow vault lock* mode signs without prompting
  only while the vault is unlocked and refuses immediately once locked.
  Unlock state and key presence are re-checked before and after signing; a
  signature computed across a lock is discarded rather than returned.
  Endpoint files are removed when the agent is disabled or the app quits,
  and socket permissions restrict access to the current OS user. Private
  key material, sign data and signatures are never logged.
- **Updates**: a packaged build checks for updates in the background
  (daily, through the MyGo updater plugin) and on demand from the app menu
  (**Check for Updates…**); a development build never checks. The download
  is verified against the Ed25519 signature in `mygo.json`'s
  `updates.publicKey` before it is installed. See
  [docs/design/auto-update-release.md](design/auto-update-release.md).
- **Website icons**: opt-in and **off by default** (**Preferences ›
  General › Website icons**). When enabled, the client extracts public
  hostnames from login item URIs (skipping non-web schemes, `localhost`,
  `.local`/`.internal`/`.lan` names and raw IP addresses) and requests
  `GET {icons}/{hostname}/icon.png` from the server's configured icons
  endpoint (`environment.icons` from `/api/config`, defaulting to
  `<server>/icons`). Requests carry no `Authorization` header, and
  reverse-proxy headers are sent only when the icons host matches the
  server host. Fetched icons are cached in memory and on disk under
  SHA-256 hashed filenames (`0600`) inside `icon-cache/`; disabling the
  switch, clearing the offline cache, or signing out all accounts deletes
  both caches immediately.
- **No telemetry**: the app makes no network requests except to the server
  the user entered (API, identity, notifications hub, and — when Website
  icons is enabled — its configured icons endpoint), when the user asks,
  the update channel, and — only after explicit opt-in in Preferences —
  Have I Been Pwned's range API for breach checks (see above). Weak- and
  reused-password checks never leave the device.
- **Logging**: the app logs operational errors only (paths, HTTP status,
  crypto envelope failures). It does not log passwords, keys, tokens or
  decrypted vault content.

## Threat model

**In scope**

- A malicious or compromised server: it sees only encrypted vault data,
  the account's public keys, the device identifier, and the client's
  request metadata. KDF parameters are taken from the server but must be
  non-zero (PBKDF2 iterations; Argon2id iterations, memory and
  parallelism); on sign-up the client raises a weaker PBKDF2 setting to
  its own floor of 600,000. An account's existing KDF settings are used as
  the server reports them, since they are what the server's wrapped user
  key was made with.
- A local attacker who can read files but not the user's login keychain:
  the vault cache, wrapped user key and sealed tokens are encrypted under
  the user key; Touch ID and PIN envelopes are separately encrypted and the
  PIN envelope is Argon2id-derived. Screen lock/sleep auto-lock is on by
  default.
- Network attackers: connections use the server's TLS (a private CA can be
  added for a self-hosted server, see "Server connection options"). Plain
  `http://` addresses are accepted for local or lab servers, with no
  warning yet — a gap for anything reachable off the local network. The
  access token is sent only to the server's endpoints.
- Have I Been Pwned (only when breach checks are enabled): receives the
  five-character SHA-1 prefix of each checked password, a generic
  User-Agent and the connection metadata (IP address, time). It does not
  receive the password, full hash, username, email, website, server
  address, account ID or device identifier, and the app calls it only
  while the vault is unlocked and the machine-wide switch is on. A prefix
  can match many passwords; the response only lets the local client tell
  whether a complete hash it already holds appeared in a public breach.
- Clipboard-sniffing apps: secrets carry the platform's concealed marks and
  auto-clear after the configured delay.

**Out of scope**

- An attacker with the user's OS account and unlocked keychain, or with
  admin/debugger access to the running process: the vault key is in memory
  while unlocked.
- A compromised device: the master password is typed into the app, and the
  vault cache is on disk (encrypted, but readable by the same user).
- An attacker who can modify the app binary: builds are currently ad hoc
  signed and not notarized (see README's Gatekeeper note), and update
  builds are not distributed through a notarized channel yet.
- Malicious extensions or apps running as the same user: the clipboard is a
  shared resource; masks are advisory marks, not access control.
- Disk forensics after deletion: files are removed, not securely erased, so
  deleted attachments or exports may remain in unallocated disk blocks.

## Cryptography

- **KDF**: PBKDF2-SHA256 (Bitwarden iterations, sign-up uses at least
  600,000) or Argon2id, using the server's parameters.
- **EncString**: type 0 (AES-256-CBC) is read for compatibility; everything
  written is type 2 (AES-256-CBC + HMAC-SHA256, MAC over IV ‖ ciphertext).
- **Attachment blobs**: type 2 EncArrayBuffer (`0x02 ‖ IV ‖ HMAC ‖
  ciphertext`); legacy type 0 is read.
- **Touch ID envelope**: Secure Enclave P-256 ECDH → HKDF-SHA256 (salt 32
  bytes, info bound to account/user/server) → AES-256-GCM with AAD bound to
  account, server and the key binding hash (initially the wrapped user key's
  hash; kept stable across master-password/KDF re-wraps because the user
  key itself is unchanged).
- **PIN envelope**: Argon2id (64 MiB, 3 passes, 4 lanes, 32-byte salt) →
  AES-256-GCM with AAD bound to account, server and the key binding hash.
- **Generator history envelope**: HKDF-SHA256(userKey, info
  `vanguard/generator-history/v1`) → AES-256-GCM with a fresh 96-bit nonce per
  write and AAD bound to version, account ID, server and user ID; unknown
  newer versions are never overwritten, and unreadable files fall back to an
  empty history.
- **TOTP**: SHA-1, SHA-256 or SHA-512, 5–10 digits (6 by default, Steam's 5),
  30-second period by default, custom `otpauth://` parameters supported.
- **RSA account keys**: RSA-2048 generated at sign-up; the private key is
  wrapped with the user key (PKCS#8, type 2 EncString) for future
  organization support.
- **Randomness**: Go's `crypto/rand` and CryptoKit's secure RNG/Secure
  Enclave; no custom RNG.

## Known gaps (as of 0.1.0)

This section records what is not yet done, so the gaps are explicit:

- No organization/vault-share support: organization ciphers are skipped
  during sync and cannot be decrypted.
- Two-step sign-in completes the authenticator app, email, recovery-code,
  YubiKey OTP, Duo and WebAuthn providers. U2F (provider 4) and
  organization-only Duo (provider 6) are not supported; legacy Duo uses a
  one-shot loopback browser page because older servers only send the Duo Web
  host and signature.
- Passkeys can be created, renamed, deleted and asserted through the passkey
  service, and the macOS Credential Provider extension lives in
  `internal/passkey/autofill/macos/`. MyGo does not build macOS app-extension
  bundles, so the `.appex` target and the XPC host still have to be embedded
  by the macOS signing pipeline before Safari/System AutoFill lists Vanguard;
  until then passkeys are managed inside Vanguard and tested through the
  AutoFill service. There is no browser extension or CLI. The local SSH
  agent is read-only and does not support passphrase-protected SSH keys.
- The app is ad hoc signed and not notarized, so Gatekeeper requires
  clearing the quarantine flag on first launch (see README).
- The refresh token is sealed with the user key in `state.json` rather than
  held in the OS keychain. Under ad hoc signing the Keychain is not
  available without entitlements (measured: `-34018`), so this is accepted
  until Developer ID signing is in place.
- Plain `http://` server addresses are accepted without a warning.
- The server connection options (proxy headers, private CA) are stored in
  plain text in `state.json`; a proxy header is a credential and could
  instead live in the OS keychain once signing allows it.
- Breach checks require network access and an explicit opt-in; they are off
  by default, use no offline breach corpus, and rely on Have I Been Pwned's
  availability and accuracy.
- `vault-cache.json`, `state.json` and `touchid.json` remain in the user
  data directory until sign-out or manual removal; there is no secure
  erase of deleted files.
