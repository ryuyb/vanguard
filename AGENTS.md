# Agent guide

Rules and invariants for changing this repository. See [README.md](README.md) for product overview and build commands.

## Architecture and package boundaries

- Keep package dependencies strictly one-way: `app` → `bitwarden` / `vault` / `launcher` / `theme` → `crypto`. Keep `vault`, `crypto`, and `keys` free of internal module imports.
- Support both modes on every vault feature: when `a.session != nil`, write through the Vaultwarden API and update the encrypted snapshot; when `a.session == nil` (unit tests and seeded local vault), mutate the in-memory `vault.Vault` directly.

## MyGo UI and i18n

- Initialize signals with their starting values or update them inside event handlers, `ui.Watch`, or `ui.NewMemo` — keep view bodies write-free (`mygo vet` enforces this).
- Read non-reactive snapshots with `.Peek()` and verify new UI tests report zero untracked reads (`tt.Untracked()`).
- Marshal every UI update from background goroutines back to the window thread via `a.post(func() { ... })`.
- Use semantic tokens from `internal/theme` rather than hardcoded colors so light and dark appearances stay aligned.
- Put all user-facing strings in both `locales/en.json` and `locales/zh-Hans.json` (using full ICU plural categories such as `one`/`other`), then run `go tool mygo generate`.
- When unsure about a MyGo widget or API, load the pinned CLI guidance with `go tool mygo skills`.

## Security invariants

- Persist only encrypted vault payloads and user-key-sealed tokens (`state.json`, `vault-cache.json`); keep master passwords, master keys, and user keys out of disk files.
- Clear in-memory keys and sensitive dialog state on `lock()`; clear persisted session state and local file stores on `signOut()`.
- Copy secrets via `copySecretText` (concealed clipboard mark + auto-clear) and non-secret values (usernames, share URLs) via `copyText`. Write exported or decrypted files atomically with `0600` permissions.

## Vaultwarden API and e2e rule

- Any change that touches the Vaultwarden/Bitwarden HTTP API (a new endpoint, field, or flow) requires a `TestRemote…` integration test in `internal/bitwarden/remote_*_test.go` passing against **both** CI matrix containers: `vaultwarden/server:1.37.5` (API 2026.6.0) and `vaultwarden/server:1.30.5` (API 2023.9.1).
- Handle server version differences in the client (route fallback on 404/unsupported grant, dual field parsing, or `/api/config` version checks) instead of skipping older servers.

## Read before touching these areas

- **Vaultwarden HTTP client, sync, push, or e2e tests (`internal/bitwarden/`)**: read [internal/bitwarden/AGENTS.md](internal/bitwarden/AGENTS.md) for container commands, env vars, rate limits, and e2e conventions.
- **Native Swift/Kotlin/Rust/Zig modules (`internal/biounlock/`, `internal/autopaste/`)**: read [internal/biounlock/AGENTS.md](internal/biounlock/AGENTS.md).
- **Keys, unlock flows, proxy headers, or threat model**: read [docs/SECURITY.md](docs/SECURITY.md).
- **Touch ID, PIN unlock, Quick Access, Import/Export, or Auto-update**: read the matching spec under `docs/design/`.

## Before calling a change done

Run the full check suite cleanly (matching `lefthook.yml` and `.github/workflows/ci.yml`):

```sh
test -z "$(gofmt -l .)" && go vet ./... && go tool mygo vet && go tool mygo i18n check -generated && golangci-lint run ./... && go test -race ./...
```

- When `internal/bitwarden/` changed, also run the dual-container `TestRemote` matrix per [internal/bitwarden/AGENTS.md](internal/bitwarden/AGENTS.md).
- Write commit messages as English Conventional Commits (`feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `ci`); the `commit-msg` hook enforces this.
