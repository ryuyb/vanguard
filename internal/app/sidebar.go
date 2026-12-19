package app

import (
	"fmt"
	"strings"
	"time"

	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rail is the first column: the vault's sections and folder tree. Scope,
// folder, and the middle column's category dropdown compose independently.
func (a *app) rail() {
	ui.Column().Style(rail).Children(func() {
		ui.Row().Style(railSectionRow, s.PaddingTop(8)).Children(func() {
			ui.Text(strings.ToUpper(locales.RailVault())).Style(railSectionText)
		})
		a.railEntry(vault.ScopeAll, locales.RailAllItems())
		a.railEntry(vault.ScopeFavorites, locales.RailFavorites())

		// The Folders section shows even while it is empty, so a new
		// vault can make its first one.
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text(strings.ToUpper(locales.RailFolders())).Style(railSectionText)
			a.railButton(locales.RailNewFolder(), plusSVG, a.newFolder)
		})
		ui.Column().Style(railTree).Children(func() {
			ui.For(func() []vault.FolderNode { return a.vault.Get().FolderTree() }, func(n vault.FolderNode) string {
				return n.Folder.ID
			}, func(n vault.FolderNode) {
				a.folderBranch(n)
			})
			a.noFolderEntry()
		})
		ui.Box().Style(s.Grow(1), s.Basis(0))
		ui.Box().Style(s.Height(1), s.Margin(8, 12, 6, 12), s.Background(cDivider))
		a.railEntry(vault.ScopeTrash, locales.RailTrash())
	})
}

// railButton is a small icon button on a section header, as the plus that
// adds a folder.
func (a *app) railButton(label string, icon *ui.SVG, do func()) {
	ui.Box().Style(railAction).Tooltip(label).Label(label).Role(ui.RoleButton).Focusable().
		OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
	})
}

// railEntry is one section of the rail: its icon, its name, and how many
// ciphers it holds with the type filter's choice.
func (a *app) railEntry(sc vault.Scope, label string) {
	chosen := func() bool {
		return a.scope.Get() == sc && a.folder.Get() == ""
	}
	dropKey := "scope:" + string(sc)
	row := ui.Row().Style(s.Dynamic(func() s.Attr {
		if sc == vault.ScopeTrash && a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cDanger.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(cDanger.Alpha(0.45)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	})).OnClick(func() {
		a.scope.Set(sc)
		a.folder.Set("")
		a.clearMultiSelection()
		a.selected.Set("")
	})
	if sc == vault.ScopeTrash {
		row.ContextMenu(func(m *ui.Menu) {
			hasTrash := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeTrash}) > 0
			m.Item(locales.TrashEmptyButton()).Danger().Disabled(!hasTrash).OnClick(a.emptyTrash)
		}).OnDragOver(func(p cipherDragPayload, over bool) {
			if over && len(p.IDs) > 0 {
				a.dragOverTarget.Set(dropKey)
			} else if a.dragOverTarget.Peek() == dropKey {
				a.dragOverTarget.Set("")
			}
		}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
			a.dragOverTarget.Set("")
			if len(p.IDs) > 0 {
				a.trashMany(p.IDs, true)
			}
		})
	}
	row.Children(func() {
		ui.Icon(scopeIcon(sc)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		ui.Show(func() bool {
			return a.vault.Get().Count(vault.Filter{Scope: sc, Type: a.kind.Get()}) > 0
		}, func() {
			ui.Text(func() string {
				return fmt.Sprint(a.vault.Get().Count(vault.Filter{Scope: sc, Type: a.kind.Get()}))
			}).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})
}

// noFolderEntry shows items that have no folder assigned, and accepts drops to
// unassign dragged items from their current folder.
func (a *app) noFolderEntry() {
	chosen := func() bool {
		return a.folder.Get() == vault.FolderNone
	}
	count := func() int {
		sc := a.scope.Get()
		if sc == vault.ScopeTrash {
			sc = vault.ScopeAll
		}
		return a.vault.Get().Count(vault.Filter{
			Scope: sc, Folder: vault.FolderNone, Type: a.kind.Get(),
		})
	}
	dropKey := "folder:" + vault.FolderNone
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.5)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(10)).OnClick(func() {
		if a.scope.Peek() == vault.ScopeTrash {
			a.scope.Set(vault.ScopeAll)
		}
		a.folder.Set(vault.FolderNone)
		a.clearMultiSelection()
		a.selected.Set("")
	}).OnDragOver(func(p cipherDragPayload, over bool) {
		if over && len(p.IDs) > 0 {
			a.dragOverTarget.Set(dropKey)
		} else if a.dragOverTarget.Peek() == dropKey {
			a.dragOverTarget.Set("")
		}
	}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
		a.dragOverTarget.Set("")
		if len(p.IDs) > 0 {
			a.moveCiphersToFolder(p.IDs, "")
		}
	}).Children(func() {
		ui.Box().Style(chevronSpacer)
		ui.Icon(folderOffSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(locales.RailNoFolder()).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.SingleLine(true))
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

// folderBranch is one node of the rail's folder tree: the folder's row,
// then its subfolders when it is open. A leaf has no chevron; a folder
// with subfolders can be closed and opened without choosing it.
func (a *app) folderBranch(n vault.FolderNode) {
	depth := strings.Count(n.Folder.Name, "/")
	chosen := func() bool {
		return a.folder.Get() == n.Folder.ID
	}
	hasChildren := len(n.Children) > 0

	dropKey := "folder:" + n.Folder.ID
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.5)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(float32(10+depth*14))).OnClick(func() {
		if a.scope.Peek() == vault.ScopeTrash {
			a.scope.Set(vault.ScopeAll)
		}
		a.folder.Set(n.Folder.ID)
		a.clearMultiSelection()
		a.selected.Set("")
	}).OnDragOver(func(p cipherDragPayload, over bool) {
		if over && len(p.IDs) > 0 {
			a.dragOverTarget.Set(dropKey)
		} else if a.dragOverTarget.Peek() == dropKey {
			a.dragOverTarget.Set("")
		}
	}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
		a.dragOverTarget.Set("")
		if len(p.IDs) > 0 {
			a.moveCiphersToFolder(p.IDs, n.Folder.ID)
		}
	}).ContextMenu(func(m *ui.Menu) {
		f := n.Folder
		m.Item(locales.FolderNewSubfolder()).OnClick(func() {
			a.folderDialog.Set(&folderRequest{Parent: f.ID})
		})
		m.Item(locales.FolderRename()).OnClick(func() { a.renameFolder(f) })
		m.Item(locales.FolderDelete()).Danger().OnClick(func() { a.removeFolder(f) })
	}).Children(func() {
		if hasChildren {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(
				func() string {
					if a.expanded.Has(n.Folder.ID) {
						return locales.FolderCollapse(vault.FolderBase(n.Folder.Name))
					}
					return locales.FolderExpand(vault.FolderBase(n.Folder.Name))
				}).Focusable().OnClick(func() {
				a.expanded.Toggle(n.Folder.ID)
			}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.Dynamic(func() s.Attr {
					rot := func() float32 {
						if a.expanded.Has(n.Folder.ID) {
							return 0
						}
						return -90
					}
					if chosen() {
						return s.Of(s.TextColor(cAccent), s.Rotate(rot))
					}
					return s.Of(s.TextColor(cTextMuted), s.Rotate(rot))
				}), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}))
			})
		} else {
			ui.Box().Style(chevronSpacer)
		}
		ui.Icon(folderSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(vault.FolderBase(n.Folder.Name)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.SingleLine(true))
		count := func() int {
			return a.vault.Get().Count(vault.Filter{
				Scope: a.scope.Get(), Folder: n.Folder.ID, Type: a.kind.Get(),
			})
		}
		ui.Show(func() bool { return count() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})

	if hasChildren {
		ui.Show(func() bool { return a.expanded.Has(n.Folder.ID) }, func() {
			ui.Column().Style(railTree,
				s.Enter(s.Opacity(0), s.Y(-4)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Opacity: true, Pose: true}),
			).Children(func() {
				ui.For(n.Children, func(c vault.FolderNode) string { return c.Folder.ID }, func(c vault.FolderNode) {
					a.folderBranch(c)
				})
			})
		})
	}
}
