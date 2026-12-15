package app

import (
	"fmt"

	"vanguard/internal/vault"

	"vanguard/internal/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// items is the second column: the filter's field and type, the heading,
// then the items they leave.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Box().Style(searchRow).Children(func() {
			ui.SearchField(a.query).
				Placeholder("Filter items").
				Label("Filter these items").
				Style(searchField)
		})
		a.typeChips()
		ui.Row().Style(listHead).Children(func() {
			ui.Text(func() string { return a.where() }).Style(listTitle)
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(func() string {
					n := len(a.shown.Get())
					if n == 1 {
						return "1 item"
					}
					return fmt.Sprintf("%d items", n)
				}).Style(listCount)
				ui.Box().Style(railAction).Tooltip("New item").Label("New item").Role(ui.RoleButton).Focusable().
					OnClick(a.newItem).Children(func() {
					ui.Icon(plusSVG).Style(s.Width(13), s.Height(13))
				})
			})
		})
		a.itemList()
	})
}

// typeChips is the type filter as a segmented picker of icons: one segment
// per type, the chosen one filled in the accent. It takes less room than a
// drop-down and shows every choice at once.
func (a *app) typeChips() {
	ui.Row().Style(chipTrack).Children(func() {
		for _, t := range []vault.CipherType{0, vault.TypeLogin, vault.TypeCard, vault.TypeNote, vault.TypeIdentity, vault.TypeSSHKey} {
			t := t
			name := "All types"
			if t != 0 {
				name = t.Label()
			}
			chosen := func() bool { return a.kind.Get() == t }
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return chipOn
				}
				return chip
			})).Tooltip(name).Label(name).Role(ui.RoleButton).Focusable().
				OnClick(func() {
					a.kind.Set(t)
					a.selected.Set("")
				}).Children(func() {
				ui.Icon(theme.TypeIcon(t)).Style(s.Width(15), s.Height(15))
			})
		}
	})
}

// where names what the list shows: the section, and the folder under it.
// It reads its signals through Get, so a binding calling it follows them.
func (a *app) where() string {
	if id := a.folder.Get(); id != "" {
		if name := a.vault.Get().FolderName(id); name != "" {
			return name
		}
	}
	switch a.scope.Get() {
	case vault.ScopeFavorites:
		return "Favorites"
	case vault.ScopeTrash:
		return "Trash"
	}
	return "All items"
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
				RowStyle(s.Of(s.Padding(0), s.Radius(8))).
				SelectionColor(s.Transparent).
				OnActivate(func(c vault.Cipher) { a.editCipher(c) }).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.TextMuted))
				ui.Text("No items match").Style(mutedText)
			})
		})
	})
}

// itemRow is one cipher in the list: its type's tinted tile, its name, and
// the line under it. The row paints its own chosen look, so that hovering
// it does not cover the tint.
func (a *app) itemRow(c vault.Cipher, r ui.ListRow) {
	fg := theme.TypeColor(c.Type)
	ui.Row().Group().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowBase
	})).ContextMenu(func(m *ui.Menu) {
		a.itemMenu(c, m)
	}).Children(func() {
		ui.Box().Style(rowTile, s.Background(fg.Alpha(0.13))).Children(func() {
			ui.Icon(theme.TypeIcon(c.Type)).Style(s.Width(15), s.Height(15), s.TextColor(fg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(c.Name).Style(rowName)
			ui.Text(c.Subtitle()).Style(rowSub)
		})
		// The row's star toggles the favorite: a click adds the item to
		// favorites or takes it out without a menu in the way.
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
				ui.Icon(starFilledSVG).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Warning))
			} else {
				ui.Icon(starSVG).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}
