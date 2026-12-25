# Vaultwarden API & E2E Testing Guide

vanguard's only external runtime dependency is the Vaultwarden/Bitwarden HTTP API. Server versions disagree on details a fake HTTP server does not model (JSON key casing, route paths, OAuth grant types, whether URLs are relative to origin or `/api`, and number vs. string encoding).

## Version matrix

Run every API change against **both** containers matching `.github/workflows/ci.yml` (`integration` job):

| Image | Role |
| --- | --- |
| `vaultwarden/server:1.38.0` | Newest supported server (API 2026.6.0, includes the V2 encryption work) |
| `vaultwarden/server:1.30.5` | Oldest supported server (API 2023.9.1) |

1.38.0 still reports `version: "2026.6.0"` on `/api/config`, the same as
1.37.5, so an API-version probe cannot tell them apart: detect a 1.38-only
behavior by trying it and falling back (a Send write without `authType`
answers 422), or read a `featureStates` flag, never by version number.

When the two versions diverge, handle the difference in the client rather than skipping the older server:
- Fall back on `404` or `unsupported_grant_type` when a route or grant is newer (e.g. `twoStepRegister` → `registerLegacy`, `CreateFileSend` v2 → legacy multipart, `send_access` token → legacy `/sends/access/{id}`).
- Parse flexible field shapes (e.g. `FlexSize`, `parseTwoFactorProviders`).
- Gate capabilities from `GET /api/config` when behavior differs silently (e.g. `Client.supportsImportFolderIDs`).

## Running e2e tests locally

`go test ./...` skips `TestRemote…` tests so the default suite needs neither Docker nor network access. Setting `VANGUARD_E2E_SERVER` enables them:

```sh
docker run -d --name vw1380 -p 18080:80 \
  --add-host=host.docker.internal:host-gateway \
  -e I_REALLY_WANT_VOLATILE_STORAGE=true -e DOMAIN=http://localhost:18080 \
  -e SIGNUPS_ALLOWED=true -e SIGNUPS_VERIFY=false -e ENABLE_WEBSOCKET=true \
  -e ORG_GROUPS_ENABLED=true -e LOGIN_RATELIMIT_MAX_BURST=100 \
  -e SSO_ENABLED=true -e SSO_AUTHORITY=http://host.docker.internal:18092 \
  -e SSO_CLIENT_ID=vanguard-e2e -e SSO_CLIENT_SECRET=vanguard-e2e-secret \
  -e SSO_SCOPES="profile email offline_access" -e SSO_PKCE=true \
  -e SSO_SIGNUPS_MATCH_EMAIL=true \
  vaultwarden/server:1.38.0

docker run -d --name vw1305 -p 18081:80 \
  -e I_REALLY_WANT_VOLATILE_STORAGE=true -e DOMAIN=http://localhost:18081 \
  -e SIGNUPS_ALLOWED=true -e SIGNUPS_VERIFY=false -e WEBSOCKET_ENABLED=true \
  -e ORG_GROUPS_ENABLED=true -e LOGIN_RATELIMIT_MAX_BURST=100 \
  vaultwarden/server:1.30.5

VANGUARD_E2E_SERVER=http://localhost:18080 \
VANGUARD_E2E_EXPECT_GROUPS=true VANGUARD_E2E_EXPECT_NEW_TYPES=true \
VANGUARD_E2E_SSO_ENABLED=true VANGUARD_E2E_SSO_OIDC_LISTEN=:18092 \
  go test ./internal/bitwarden/ -run 'TestRemote' -count=1 -v

VANGUARD_E2E_SERVER=http://localhost:18080 \
VANGUARD_E2E_SSO_ENABLED=true VANGUARD_E2E_SSO_OIDC_LISTEN=:18092 \
  go test ./internal/app/ -run 'TestRemoteAppSSO' -count=1 -v

VANGUARD_E2E_SERVER=http://localhost:18081 \
VANGUARD_E2E_EXPECT_GROUPS=true VANGUARD_E2E_EXPECT_NEW_TYPES=false \
  go test ./internal/bitwarden/ -run 'TestRemote' -count=1 -v
```

Notes on the container flags:
- `ENABLE_WEBSOCKET=true` (1.37+) and `WEBSOCKET_ENABLED=true` (1.30.5) enable SignalR push notifications on their respective versions.
- `SIGNUPS_VERIFY=false` allows registering accounts without SMTP.
- `I_REALLY_WANT_VOLATILE_STORAGE=true` runs without a persistent volume.
- If requests fail with `Too many requests` (default login rate limit: 10/min per IP), recreate the container (`docker rm -f vw1375` and start it again).

## Conventions for writing `TestRemote…` tests

- Place tests in `internal/bitwarden/remote_*_test.go` and gate them with `e2eServer(t)`.
- Acquire a session through `e2eAccount(t, server)`. It registers one fresh account per test binary (to stay under login rate limits) unless `VANGUARD_E2E_EMAIL` and `VANGUARD_E2E_PASSWORD` are set.
- Assume an empty server: create any required fixtures (e.g. `createOrgForTest` / `deleteOrgForTest`) and delete every created cipher, folder, organization, or Send via `defer` so runs leave the account clean.
- Always register and sign in through `Session`/`Client` under test rather than raw HTTP calls so headers, endpoints, and key derivation match production.
- `TestRemotePush` uses `VANGUARD_E2E_ACCESS_TOKEN` when set, and otherwise uses `e2eAccount` and asserts a live WebSocket event arrives.

## Boundaries not covered by containers

- **SMTP / real email delivery**: containers run without SMTP, so invitation links and emailed 2FA codes cannot arrive in a mailbox (`SendEmailTwoFactorCode` still verifies the server's disabled-SMTP refusal).
- **Azure/S3 direct blob storage**: default containers answer with `fileUploadType = 0` (direct multipart). Cover Azure/S3 PUT paths with `httptest` unit tests.
- **Enterprise Key Connector & Trusted Device Encryption (TDE)**: Bitwarden Enterprise features not implemented by Vaultwarden 1.38.0; covered by `httptest` unit tests in `internal/bitwarden/sso_test.go` and `internal/app/sso_test.go`.
- **V2 account encryption and email-verified Sends**: a default 1.38.0 container does not register V2 accounts or enable the Send emails flow (no SMTP, flags off); covered by `httptest` unit tests and the notes in `docs/vaultwarden-1.38.md`.
