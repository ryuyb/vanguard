package app

import (
	"fmt"

	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// items is the second column: the active scope heading, a scoped filter input
// that narrows only the current folder/category/scope, and the matching list.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Column().Style(listHeaderWrap).Children(func() {
			ui.Row().Style(listHeadRow).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.Basis(0)).Children(func() {
					ui.Text(func() string { return a.where() }).Style(listTitle)
					ui.Text(func() string {
						return fmt.Sprint(len(a.shown.Get()))
					}).Style(listCountPill)
				})
				ui.Show(func() bool { return a.kind.Get() != 0 }, func() {
					ui.Row().Style(activeTypePill).
						Tooltip("Clear category filter").
						Label("Clear category filter").
						Role(ui.RoleButton).
						Focusable().
						OnClick(func() {
							a.kind.Set(0)
							a.selected.Set("")
						}).Children(func() {
						ui.Text(func() string { return a.kind.Get().Label() }).Style(activeTypeLabel)
						ui.Icon(closeSVG).Style(s.Width(10), s.Height(10), s.TextColor(cAccent), s.NoShrink(true))
					})
				})
			})
			ui.SearchField(a.query).
				Placeholder(func() string { return "Filter " + a.where() + "…" }).
				Label("Filter these items").
				Style(searchField)
		})
		a.itemList()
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
