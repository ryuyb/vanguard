# vanguard

A desktop app of native UI, built with [MyGo](https://mygo.run).

## The menu bar

The app lives in the menu bar (macOS) or the notification area. Its close
button hides the window instead of closing it, and the app leaves the Dock
with it: `SetActivationPolicy(ActivationPolicyAccessory)` while hidden,
`ActivationPolicyRegular` while the window shows.

| Action | Result |
| --- | --- |
| Close button, or ⌘W | Window hides, Dock icon goes |
| Menu bar icon, clicked | Window shows, Dock icon comes back |
| Menu bar icon, right-clicked | A menu: Open, Quit |
| Dock icon, clicked | Window shows |

The process stays up while hidden, so the window keeps its state. Quit from
the menu bar's menu (or ⌘Q), which `OnBeforeQuit` lets through to a real
close. `OnWindowAllClosed` is registered so that hiding the last window does
not quit the app.

Linux and Windows have no activation policy: `SetActivationPolicy` there does
nothing, and the window hides to the notification area alone.

## The docs panel

A panel of its own shows the [launcher docs](https://mygo.run/zh/docs/launchers),
summoned from anywhere with `Cmd+Shift+Space` (Ctrl+Shift+Space off macOS),
or from the menu bar icon's menu.

It is a panel — a nonactivating `NSPanel` — so it floats over every app and
takes the keyboard without stealing the active app's menu bar. It hides
rather than closes on Escape, ⌘W or a click elsewhere, so summoning it again
is instant and keeps the scroll position.

The page loads on the first summon, not at launch: a window made hidden
never loads its page, and loading it at launch would mean showing the panel
before hiding it. `load()` guards the one `Page.LoadURL`.

## Automation

The [automation plugin](https://mygo.run/zh/docs/plugins/automation) drives
the running app from outside: read its elements, press, fill, click, type,
screenshot. It is opt-in twice, and both live here.

`automation.go` imports the plugin behind the `e2e` build tag, so no release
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
