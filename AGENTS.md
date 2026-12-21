# Agent guide

Working notes for anyone changing this repository. The README covers what the
app does and how to build it; this file says what to check before calling a
change done.

## Every Vaultwarden server interaction needs an e2e test

vanguard's only real dependency is the Vaultwarden/Bitwarden HTTP API, and the
server versions disagree on details a fake server does not model (JSON key
case, which fields an endpoint reads, how it stores a folder, whether a URL
is relative to the origin or to `/api`, what type a number is sent as).
A fake that looks like the current server passes a bug that breaks against a
real one, so:

- **Any code that talks to the server — a new call, a new field, a new flow —
  needs an integration test that runs it against a real Vaultwarden
  container.** “It has a unit test with a fake server” is not sufficient. If
  you add a `Client`/`Session` method that hits an endpoint, add a
  `TestRemote…` in `internal/bitwarden/remote_*_test.go` that drives it
  through the API.
- Run it against **both** versions the CI matrix names
  (`.github/workflows/ci.yml`, job `integration`):

  | Image | Why it is there |
  | --- | --- |
  | `vaultwarden/server:1.37.5` | newest server the client talks to (API 2026.6.0) |
  | `vaultwarden/server:1.30.5` | oldest one it still supports (API 2023.9.1) |

  These are the only real servers the CI spins up, and they disagree often
  enough that a change passing on one can fail on the other.
- When the test finds a version difference, handle it in the client rather
  than skipping the older server: a 404 that means “this route is newer”
  falls back to the old route, a field name is matched either way, a missing
  capability is derived from the version `GET /api/config` reports (see
  `Client.supportsImportFolderIDs`).

### How the remote tests work

They live in `internal/bitwarden/` and are gated on `VANGUARD_E2E_SERVER`:

- `go test ./...` skips them. That is the normal suite — it must not need a
  server or the network.
- With `VANGUARD_E2E_SERVER=http://localhost:8080` they run against a real
  server. `VANGUARD_E2E_EMAIL` / `VANGUARD_E2E_PASSWORD` name an existing
  account; when they are unset, `e2eAccount(t, server)` registers a fresh
  account, once per test binary, because Vaultwarden rate-limits logins
  (10 per minute by default).
- Never hard-code assumptions about an already-populated account: the CI
  container starts empty. If a test needs an organization it creates one and
  deletes it (`createOrgForTest` / `deleteOrgForTest`); every item it creates
  it removes again, so a run leaves the account as it found it.
- Log in and register through the client under test, not with plain HTTP, so
  the endpoint, headers and key derivation are the ones the app uses.
- `TestRemotePush` needs a fixed token only when `VANGUARD_E2E_ACCESS_TOKEN`
  is set; otherwise it uses the registered account and asserts a real event
  (a cipher create arrives as a `SyncCipherCreate` carrying the cipher's
  id).

### Running them locally

```sh
# Both matrix versions, as the CI does.
docker run -d --name vw1375 -p 18080:80 \
  -e I_REALLY_WANT_VOLATILE_STORAGE=true -e DOMAIN=http://localhost:18080 \
  -e SIGNUPS_ALLOWED=true -e SIGNUPS_VERIFY=false -e ENABLE_WEBSOCKET=true \
  vaultwarden/server:1.37.5
docker run -d --name vw1305 -p 18081:80 \
  -e I_REALLY_WANT_VOLATILE_STORAGE=true -e DOMAIN=http://localhost:18081 \
  -e SIGNUPS_ALLOWED=true -e SIGNUPS_VERIFY=false -e WEBSOCKET_ENABLED=true \
  vaultwarden/server:1.30.5

VANGUARD_E2E_SERVER=http://localhost:18080 go test ./internal/bitwarden/ -run 'TestRemote' -count=1 -v
VANGUARD_E2E_SERVER=http://localhost:18081 go test ./internal/bitwarden/ -run 'TestRemote' -count=1 -v
```

Both env flags for websocket are needed because 1.37+ reads
`ENABLE_WEBSOCKET` and 1.30 reads `WEBSOCKET_ENABLED`; neither version
rejects the other's name. `SIGNUPS_VERIFY=false` lets the tests register an
account without an email round-trip, and `I_REALLY_WANT_VOLATILE_STORAGE=true`
lets the container run with no volume.

If a test starts failing with `Too many requests`, the account's IP hit the
login rate limit — restart the container (`docker rm -f vw1375` and start it
again) to clear it, the same state a fresh CI container has.

### What the e2e tests cover, and what they cannot

- `TestRemoteRoundTrip` — folder and cipher create/read/update/partial,
  trash/restore/delete.
- `TestRemoteFolderAndBulkOps` — folder rename, bulk move, bulk trash/restore
  and delete, a single-cipher fetch.
- `TestRemoteAttachments` — attachment upload (the v2 endpoint), download and
  delete.
- `TestRemoteProfileAndTokenRefresh` — profile update/read and the refresh
  token exchange.
- `TestRemoteImport` — import (folders, folder relationships, a cipher with an
  attachment) and the single-batch `ImportCiphersBatch` entry.
- `TestRemoteTwoFactor` — enabling the authenticator provider, the sign-in
  challenge, completing sign-in with a TOTP code, and the email-code request.
- `TestRemotePush` — the notification socket and that a create arrives as a
  `SyncCipherCreate` carrying the cipher's id.
- `TestRemoteOrgRoundTrip` — organization/collection CRUD and sharing
  (`remote_orgs_test.go`).

What is not reached end to end, because the container has no SMTP transport
or the app never writes those types:

- Real email flows (invitations, an email 2FA code arriving in a mailbox).
  `SendEmailTwoFactorCode` is still driven to the server, which answers its
  own “Email 2FA is disabled” refusal when no SMTP is configured.
- Public Bitwarden, or ssh-key/identity cipher types the editor cannot
  create. If code you add changes how one is written, cover it through
  `TestRemoteRoundTrip` or a new `TestRemote…` rather than only a fake.
- Azure/S3 fallback upload paths: the client follows the `url` and
  `fileUploadType` the server sends, and a default container answers with the
  direct type.

## Other checks that gate a change

- `gofmt -l .` (no output), `go vet ./...`, `go tool mygo vet`,
  `golangci-lint run ./...`, `go test -race ./...`, `go tool mygo i18n
  check -generated` (see `lefthook.yml` and `.github/workflows/ci.yml`).
- Commit messages are English Conventional Commits (the `commit-msg` hook
  enforces it; the CI pull-request title check uses the same types).
- No window should show an untranslated string: new UI text goes into
  `locales/en.json` and `locales/zh-Hans.json`, then regenerate with
  `go tool mygo generate`.
