package app

import (
	"vanguard/internal/kbd"
	"vanguard/internal/keys"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// globalField is the search over the whole vault, whatever the filter is.
// Typing in it narrows every cipher, and the results show in a panel under
// the field: ↑ and ↓ move through them, Enter chooses the one they are on,
// and a click chooses any. It sits centered on the bar with a measure of
// its own, rather than spanning it.
func (a *app) globalField() {
	anchor := ui.Box().Style(s.Width(s.Fill), s.MaxWidth(440), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return !a.globalOpen.Get() }, func() {
			ui.Row().Style(globalSearch).OnClick(func() { a.globalOpen.Set(true) }).Children(func() {
				ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.SearchAllItems()).Style(globalHint)
				kbd.Key(keys.Keys("CmdOrCtrl+K"))
			})
		})
		ui.Show(a.globalOpen.Get, func() {
			ui.TextInput(a.globalQuery).
				Placeholder(locales.SearchAllItems()).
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
				Label(locales.SearchAllItems()).
				AutoFocus().
				Style(globalFieldOpen).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(10), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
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
		Offset:     6,
		MatchWidth: true,
	})
}

// globalPanel is the panel under the search field: the ciphers the query
// found, each a row that chooses it.
func (a *app) globalPanel(panel ui.Element) {
	panel.Style(s.Padding(5), s.Width(s.Fill), globalPanelAnim)
	ui.Show(func() bool { return a.globalQuery.Get() == "" }, func() {
		ui.Text(locales.SearchPrompt()).Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalResults.Get()) == 0 && len(a.globalSendResults()) == 0
	}, func() {
		ui.Text(locales.SearchNoMatches()).Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && (len(a.globalResults.Get()) > 0 || len(a.globalSendResults()) > 0)
	}, func() {
		ui.Show(func() bool { return len(a.globalResults.Get()) > 1 }, func() {
			ui.Text(locales.SearchKeyHint()).Style(globalHintLine)
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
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
					cipherTile(c, 26, 7, 13, 11.5, false)
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
						ui.Text(c.Name).Style(globalResultName)
						ui.Text(func() string {
							base := describeCipher(c, a.vault.Get())
							if c.IsOrg() {
								if org := a.vault.Get().OrganizationName(c.OrganizationID); org != "" {
									return org + " · " + base
								}
							}
							return base
						}).Style(globalResultSub)
					})
				})
			})
		})
		ui.Show(func() bool { return len(a.globalSendResults()) > 0 }, func() {
			ui.Text(locales.SearchSectionSends()).Style(globalHintLine, s.FontWeight(s.Semibold), s.PaddingTop(8))
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.For(a.globalSendResults, func(item vault.Send) string { return item.ID }, func(item vault.Send) {
					ui.Row().Style(globalResult).Role(ui.RoleButton).Label(item.Name).Focusable().
						OnClick(func() {
							a.showSend(item)
							a.closeGlobal()
						}).Children(func() {
						sendTile(item, 26, 7, 13)
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
							ui.Text(item.Name).Style(globalResultName)
							ui.Text(formatSendHeroSub(item)).Style(globalResultSub)
						})
					})
				})
			})
		})
	})
}

func (a *app) globalSendResults() []vault.Send {
	q := a.globalQuery.Get()
	if q == "" {
		return nil
	}
	return a.vault.Get().SearchSends(q)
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
	a.showNew(c)
	a.selected.Set(c.ID)
	a.closeGlobal()
}
