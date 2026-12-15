package app

import (
	"vanguard/internal/keys"
	"vanguard/internal/vault"

	"vanguard/internal/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// globalField is the search over the whole vault, whatever the filter is.
// Typing in it narrows every cipher, and the results show in a panel under
// the field: ↑ and ↓ move through them, Enter chooses the one they are on,
// and a click chooses any. It sits centered on the bar with a measure of
// its own, rather than spanning it.
func (a *app) globalField() {
	anchor := ui.Box().Style(s.Width(s.Fill), s.MaxWidth(460)).Children(func() {
		ui.Show(func() bool { return !a.globalOpen.Get() }, func() {
			ui.Row().Style(globalSearch).OnClick(func() { a.globalOpen.Set(true) }).Children(func() {
				ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text("Search all items").Style(globalHint)
				ui.Text(keys.Keys("CmdOrCtrl+K")).Style(keycap)
			})
		})
		ui.Show(a.globalOpen.Get, func() {
			ui.TextInput(a.globalQuery).
				Placeholder("Search all items").
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEscape:
						a.closeGlobal()
						return true
					case ui.KeyDown:
						a.moveGlobal(1)
						return true
					case ui.KeyUp:
						a.moveGlobal(-1)
						return true
					case ui.KeyEnter:
						if c := a.globalChosen(); c.ID != "" {
							a.chooseGlobal(c)
						}
						return true
					}
					return false
				}).
				Label("Search all items").
				AutoFocus().
				Style(globalFieldOpen).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(9), s.Top(0), s.Bottom(0), s.Align(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
	ui.Watch(a.globalOpen.Get, func(on, _ bool) {
		if !on {
			a.globalQuery.Set("")
			a.globalCursor.Set(0)
		}
	})
	ui.Watch(func() int { return len(a.globalResults.Get()) }, func(n, _ int) {
		if cur := a.globalCursor.Peek(); cur >= n {
			a.globalCursor.Set(max(n-1, 0))
		}
	})
	ui.Popover(anchor, a.globalOpen, a.globalPanel, ui.Placement{
		Side:       ui.SideBottom,
		Align:      s.Start,
		Offset:     4,
		MatchWidth: true,
	})
}

// globalPanel is the panel under the search field: the ciphers the query
// found, each a row that chooses it.
func (a *app) globalPanel(panel ui.Element) {
	panel.Style(s.Padding(4), s.Width(s.Fill))
	ui.Show(func() bool { return a.globalQuery.Get() == "" }, func() {
		ui.Text("Type to search names, usernames, websites, and notes.").Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalResults.Get()) == 0
	}, func() {
		ui.Text("No items match").Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalResults.Get()) > 0
	}, func() {
		ui.Show(func() bool { return len(a.globalResults.Get()) > 1 }, func() {
			ui.Text("Use ↑ ↓ to move, Enter to open").Style(globalHintLine)
		})
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.For(a.globalResults, func(c vault.Cipher) string { return c.ID }, func(c vault.Cipher) {
				cursor := func() int {
					cur := a.globalCursor.Get()
					if n := len(a.globalResults.Get()); cur >= n {
						return max(n-1, 0)
					}
					return cur
				}
				idx := func() int {
					for i, r := range a.globalResults.Get() {
						if r.ID == c.ID {
							return i
						}
					}
					return -1
				}
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if idx() == cursor() {
						return globalResultOn
					}
					return globalResult
				})).Role(ui.RoleButton).Label(c.Name).Focusable().
					OnClick(func() { a.chooseGlobal(c) }).Children(func() {
					fg := theme.TypeColor(c.Type)
					ui.Box().Style(globalResultTile, s.Background(fg.Alpha(0.13))).Children(func() {
						ui.Icon(theme.TypeIcon(c.Type)).Style(s.Width(13), s.Height(13), s.TextColor(fg))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
						ui.Text(c.Name).Style(globalResultName)
						ui.Text(func() string { return vault.Describe(c, a.vault.Get()) }).Style(globalResultSub)
					})
				})
			})
		})
	})
}

// closeGlobal closes the global search, clearing the query.
func (a *app) closeGlobal() {
	a.globalOpen.Set(false)
}

// moveGlobal moves the choice through the results by delta, wrapping.
func (a *app) moveGlobal(delta int) {
	n := len(a.globalResults.Peek())
	if n == 0 {
		return
	}
	cur := a.globalCursor.Peek()
	if cur >= n {
		cur = n - 1
	}
	a.globalCursor.Set((cur + delta + n) % n)
}

// globalChosen is the cipher the cursor is on, or the zero cipher when
// there are no results.
func (a *app) globalChosen() vault.Cipher {
	res := a.globalResults.Peek()
	if len(res) == 0 {
		return vault.Cipher{}
	}
	cur := a.globalCursor.Peek()
	if cur >= len(res) {
		cur = len(res) - 1
	}
	return res[cur]
}

// chooseGlobal opens c and closes the search.
func (a *app) chooseGlobal(c vault.Cipher) {
	a.selected.Set(c.ID)
	a.closeGlobal()
}
