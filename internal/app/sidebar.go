package app

import (
	"fmt"
	"strings"

	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rail is the first column: the vault's sections, and its folders under
// them. A folder narrows what the section holds; the type filter narrows it
// again, so a folder's logins is both.
func (a *app) rail() {
	ui.Column().Style(rail).Children(func() {
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("Vault").Style(railSectionText)
			a.railButton("New item", plusSVG, a.newItem)
		})
		a.railEntry(vault.ScopeAll, "All items")
		a.railEntry(vault.ScopeFavorites, "Favorites")
		// The Folders section shows even while it is empty, so a new
		// vault can make its first one.
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("Folders").Style(railSectionText)
			a.railButton("New folder", plusSVG, a.newFolder)
		})
		ui.Column().Style(railTree).Children(func() {
			ui.For(func() []vault.FolderNode { return a.vault.Get().FolderTree() }, func(n vault.FolderNode) string {
				return n.Folder.ID
			}, func(n vault.FolderNode) {
				a.folderBranch(n)
			})
		})
		ui.Box().Style(s.Grow(1), s.Basis(0))
		ui.Divider().Style(s.Margin(0, 8, 6, 8))
		a.railEntry(vault.ScopeTrash, "Trash")
	})
}

// railButton is a small icon button on a section header, as the plus that
// adds an item or a folder.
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
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).OnClick(func() {
		a.scope.Set(sc)
		a.folder.Set("")
		a.selected.Set("")
	}).Children(func() {
		ui.Icon(scopeIcon(sc)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}), s.NoShrink(true))
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		// The count follows the type filter, and nothing else here reads a
		// signal outside a binding.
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

// folderBranch is one node of the rail's folder tree: the folder's row,
// then its subfolders when it is open. A leaf has no chevron; a folder
// with subfolders can be closed and opened without choosing it.
func (a *app) folderBranch(n vault.FolderNode) {
	depth := strings.Count(n.Folder.Name, "/")
	chosen := func() bool {
		return a.folder.Get() == n.Folder.ID
	}
	hasChildren := len(n.Children) > 0

	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(float32(10+depth*14))).OnClick(func() {
		a.folder.Set(n.Folder.ID)
		a.selected.Set("")
	}).ContextMenu(func(m *ui.Menu) {
		f := n.Folder
		m.Item("New subfolder").OnClick(func() {
			a.folderDialog.Set(&folderRequest{Parent: f.ID})
		})
		m.Item("Rename folder").OnClick(func() { a.renameFolder(f) })
		m.Item("Delete folder").Danger().OnClick(func() { a.removeFolder(f) })
	}).Children(func() {
		if hasChildren {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(
				func() string {
					if a.expanded.Has(n.Folder.ID) {
						return "Collapse " + vault.FolderBase(n.Folder.Name)
					}
					return "Expand " + vault.FolderBase(n.Folder.Name)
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
						return s.Of(s.TextColor(s.Palette.AccentText), s.Rotate(rot))
					}
					return s.Of(s.TextColor(s.Palette.TextMuted), s.Rotate(rot))
				}))
			})
		} else {
			ui.Box().Style(chevronSpacer)
		}
		ui.Icon(folderSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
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
			ui.Column().Style(railTree).Children(func() {
				ui.For(n.Children, func(c vault.FolderNode) string { return c.Folder.ID }, func(c vault.FolderNode) {
					a.folderBranch(c)
				})
			})
		})
	}
}
