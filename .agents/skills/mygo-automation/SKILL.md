---
name: mygo-automation
description: Use when reading a MyGo app's native UI elements and acting on them, sending pointer, wheel, key and text input, choosing items of the application menu, evaluating scripts in pages, or taking screenshots of a running MyGo app.
---

This file is a discovery stub, not the usage guide. Before running a mygo-automation command, load the actual workflow from the CLI:

```bash
go tool mygo-automation skills # start here
```

Do not probe first with --help or --version. The CLI is pinned as a tool of this module (`go.mod`), so `go tool mygo-automation` always matches the MyGo version the app requires. Only if that fails, install it with `go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation`.

The app listens only when built with `-tags e2e` and started with `MYGO_AUTOMATION` set to a socket path:

```bash
go build -tags e2e -o build/vanguard-e2e .
MYGO_AUTOMATION=/tmp/vanguard.sock build/vanguard-e2e
go tool mygo-automation open --socket /tmp/vanguard.sock
```
