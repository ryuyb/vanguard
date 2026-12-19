package app

import (
	"fmt"
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The types the category dropdown offers, in its order: every type first,
// then each of them. Their names come from the app's catalogs.
var categoryKinds = []vault.CipherType{
	0,
	vault.TypeLogin,
	vault.TypeCard,
	vault.TypeNote,
	vault.TypeIdentity,
	vault.TypeSSHKey,
}

// categoryLabel is a type as the category dropdown names it.
func categoryLabel(k vault.CipherType) string {
	if k == 0 {
		return locales.ListCategoryAll()
	}
	return typeGroupLabel(k)
}

// categoryShortLabel is a type as the dropdown's button names it, in a
// word: "All" for every type, "Notes" for secure notes.
func categoryShortLabel(k vault.CipherType) string {
	switch k {
	case 0:
		return locales.ListCategoryAllShort()
	case vault.TypeNote:
		return locales.TypeNotes()
	}
	return typeGroupLabel(k)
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
				Label(locales.ListFilterItems()).
				Tooltip(locales.ListFilterItems()).
				Focusable().
				OnClick(func() { a.listSearchOpen.Set(true) }).
				Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13))
				})
		})
		ui.Show(expanded, func() {
			ui.Box().Style(listSearchWrap).Children(func() {
				ui.TextInput(a.query).
					Placeholder(locales.ListFilterPlaceholder()).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							a.query.Set("")
							a.listSearchOpen.Set(false)
							return true
						}
						return false
					}).
					Label(locales.ListFilterLabel()).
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
					Label(locales.ListCloseFilter()).
					Tooltip(locales.ListCloseFilter()).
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
		Label(locales.ListFilterByCategory()).
		Tooltip(locales.ListFilterByCategory()).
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
		for _, kind := range categoryKinds {
			kind := kind
			chosen := func() bool { return a.kind.Get() == kind }
			count := func() int {
				return a.vault.Get().Count(vault.Filter{
					Scope:  a.scope.Get(),
					Folder: a.folder.Get(),
					Type:   kind,
				})
			}
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(categoryLabel(kind)).Focusable().OnClick(func() {
				a.kind.Set(kind)
				a.selected.Set("")
				a.categoryMenuOpen.Set(false)
			}).Children(func() {
				ui.Icon(theme.TypeIcon(kind)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
					if chosen() {
						return cAccent
					}
					return cTextMuted
				}))
				ui.Text(categoryLabel(kind)).Style(s.Grow(1), s.SingleLine(true))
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
				ui.Text(locales.ListNoMatches()).Style(mutedText)
			})
		})
	})
}

// favoriteLabel is the star button's word and accessible name for c.
func favoriteLabel(c vault.Cipher) string {
	if c.Favorite {
		return locales.DetailFavRemove()
	}
	return locales.DetailFavAdd()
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
		})).Tooltip(favoriteLabel(c)).Label(favoriteLabel(c)).Role(ui.RoleButton).Focusable().OnClick(func() {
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
