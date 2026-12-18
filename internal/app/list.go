package app

import (
	"fmt"
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type categoryOption struct {
	kind  vault.CipherType
	label string
	short string
}

var categoryOptions = []categoryOption{
	{0, "All categories", "All"},
	{vault.TypeLogin, "Logins", "Logins"},
	{vault.TypeCard, "Cards", "Cards"},
	{vault.TypeNote, "Secure notes", "Notes"},
	{vault.TypeIdentity, "Identities", "Identities"},
	{vault.TypeSSHKey, "SSH keys", "SSH keys"},
}

func categoryShortLabel(k vault.CipherType) string {
	for _, opt := range categoryOptions {
		if opt.kind == k {
			return opt.short
		}
	}
	return "All"
}

// items is the second column: a compact toolbar with an expandable search
// icon on the left and a category dropdown on the right, over the matching list.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Row().Style(listToolbar).Children(func() {
			a.listSearchControl()
			a.categoryDropdown()
		})
		a.itemList()
	})
}

// listSearchControl starts as a compact search icon button and morphs smoothly
// into a scoped filter input when clicked.
func (a *app) listSearchControl() {
	expanded := func() bool {
		return a.listSearchOpen.Get() || a.query.Get() != ""
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return !expanded() }, func() {
			ui.Box().Style(listSearchBtn).
				Role(ui.RoleButton).
				Label("Filter items").
				Tooltip("Filter items").
				Focusable().
				OnClick(func() { a.listSearchOpen.Set(true) }).
				Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13))
				})
		})
		ui.Show(expanded, func() {
			ui.Box().Style(listSearchWrap).Children(func() {
				ui.TextInput(a.query).
					Placeholder("Filter…").
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							a.query.Set("")
							a.listSearchOpen.Set(false)
							return true
						}
						return false
					}).
					Label("Filter these items").
					AutoFocus().
					OnFocus(func(focused bool) {
						if !focused && a.query.Peek() == "" {
							a.listSearchOpen.Set(false)
						}
					}).
					Style(listSearchField)
				ui.Box().Style(s.Position(s.Absolute), s.Left(9), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
				})
				ui.Box().Style(listSearchClose).
					Role(ui.RoleButton).
					Label("Close filter").
					Tooltip("Close filter").
					Focusable().
					OnClick(func() {
						a.query.Set("")
						a.listSearchOpen.Set(false)
					}).Children(func() {
					ui.Icon(closeSVG).Style(s.Width(11), s.Height(11))
				})
			})
		})
	})
}

// categoryDropdown filters the current scope/folder by item type from the
// right side of the middle column's toolbar.
func (a *app) categoryDropdown() {
	trigger := ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.kind.Get() != 0 {
			return catTriggerOn
		}
		return catTrigger
	})).
		Role(ui.RoleButton).
		Label("Filter by category").
		Tooltip("Filter by category").
		Focusable().
		OnClick(func() { a.categoryMenuOpen.Set(!a.categoryMenuOpen.Peek()) }).
		Children(func() {
			ui.Icon(func() *ui.SVG { return theme.TypeIcon(a.kind.Get()) }).
				Style(s.Width(13), s.Height(13), s.NoShrink(true))
			ui.Text(func() string { return categoryShortLabel(a.kind.Get()) }).Style(catTriggerLabel)
			ui.Icon(chevronSVG).Style(
				s.Width(10), s.Height(10), s.NoShrink(true),
				s.Rotate(func() float32 {
					if a.categoryMenuOpen.Get() {
						return 180
					}
					return 0
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
			)
		})
	ui.Popover(trigger, a.categoryMenuOpen, a.categoryMenu, ui.Placement{
		Side:   ui.SideBottom,
		Align:  s.End,
		Offset: 6,
	})
}

func (a *app) categoryMenu(panel ui.Element) {
	panel.Style(catPanel)
	ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
		for _, opt := range categoryOptions {
			opt := opt
			chosen := func() bool { return a.kind.Get() == opt.kind }
			count := func() int {
				return a.vault.Get().Count(vault.Filter{
					Scope:  a.scope.Get(),
					Folder: a.folder.Get(),
					Type:   opt.kind,
				})
			}
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(opt.label).Focusable().OnClick(func() {
				a.kind.Set(opt.kind)
				a.selected.Set("")
				a.categoryMenuOpen.Set(false)
			}).Children(func() {
				ui.Icon(theme.TypeIcon(opt.kind)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
					if chosen() {
						return cAccent
					}
					return cTextMuted
				}))
				ui.Text(opt.label).Style(s.Grow(1), s.SingleLine(true))
				ui.Show(func() bool { return count() > 0 }, func() {
					ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
						if chosen() {
							return railCountOn
						}
						return railCount
					}))
				})
			})
		}
	})
}

// itemList shows the ciphers the filter leaves, the chosen one tinted, or
// says there are none.
func (a *app) itemList() {
	ui.Box().Style(listBox).Children(func() {
		found := func() bool { return len(a.shown.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shown, func(c vault.Cipher) string { return c.ID }, a.itemRow).
				Select(a.selected).
				RowLabel(func(c vault.Cipher) string { return c.Name }).
				RowStyle(s.Of(s.Padding(0), s.Margin(1, 0), s.Radius(8))).
				SelectionColor(s.Transparent).
				OnActivate(func(c vault.Cipher) { a.editCipher(c) }).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
				ui.Text("No items match").Style(mutedText)
			})
		})
	})
}

// itemRow is one cipher in the list: its monogram or tinted type tile, name,
// subtitle, and quick favorite toggle.
func (a *app) itemRow(c vault.Cipher, r ui.ListRow) {
	ui.Row().Group().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowBase
	})).ContextMenu(func(m *ui.Menu) {
		a.itemMenu(c, m)
	}).Children(func() {
		cipherTile(c, 32, 8, 15, 13, false)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(rowName)
			ui.Text(c.Subtitle()).Style(rowSub)
		})
		ui.Box().Style(s.Dynamic(func() s.Attr {
			if c.Favorite {
				return rowStar
			}
			return rowStarIdle
		})).Tooltip(func() string {
			if c.Favorite {
				return "Remove from favorites"
			}
			return "Add to favorites"
		}).Label(func() string {
			if c.Favorite {
				return "Remove from favorites"
			}
			return "Add to favorites"
		}).Role(ui.RoleButton).Focusable().OnClick(func() {
			a.toggleFavorite(c)
		}).Children(func() {
			if c.Favorite {
				ui.Icon(starFilledSVG).Style(s.Width(12), s.Height(12), s.TextColor(cWarning))
			} else {
				ui.Icon(starSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted))
			}
		})
	})
}
