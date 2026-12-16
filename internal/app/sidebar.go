package app

import (
	"fmt"
	"strings"

	"vanguard/internal/theme"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rail is the first column: the vault's sections, item categories, and folder
// tree. Scope, folder, and category compose cleanly: choosing Work and Logins
// narrows the middle column to Work's logins.
func (a *app) rail() {
	ui.Column().Style(rail).Children(func() {
		ui.Row().Style(railSectionRow, s.PaddingTop(8)).Children(func() {
			ui.Text("VAULT").Style(railSectionText)
		})
		a.railEntry(vault.ScopeAll, "All items")
		a.railEntry(vault.ScopeFavorites, "Favorites")

		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("CATEGORIES").Style(railSectionText)
		})
		for _, item := range []struct {
			kind  vault.CipherType
			label string
		}{
			{vault.TypeLogin, "Logins"},
			{vault.TypeCard, "Cards"},
			{vault.TypeNote, "Secure notes"},
			{vault.TypeIdentity, "Identities"},
			{vault.TypeSSHKey, "SSH keys"},
		} {
			a.railCategory(item.kind, item.label)
		}

		// The Folders section shows even while it is empty, so a new
		// vault can make its first one.
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text("FOLDERS").Style(railSectionText)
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
		ui.Box().Style(s.Height(1), s.Margin(8, 12, 6, 12), s.Background(cDivider))
		a.railEntry(vault.ScopeTrash, "Trash")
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
		if sc == vault.ScopeAll {
			return a.scope.Get() == sc && a.folder.Get() == "" && a.kind.Get() == 0
		}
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
		if sc == vault.ScopeAll || sc == vault.ScopeTrash {
			a.kind.Set(0)
		}
		a.selected.Set("")
	}).Children(func() {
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

// railCategory toggles a cipher type filter in the rail without disturbing
// the chosen folder or scope.
func (a *app) railCategory(t vault.CipherType, label string) {
	chosen := func() bool {
		return a.kind.Get() == t
	}
	count := func() int {
		return a.vault.Get().Count(vault.Filter{
			Scope:  a.scope.Get(),
			Folder: a.folder.Get(),
			Type:   t,
		})
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		if a.kind.Peek() == t {
			a.kind.Set(0)
		} else {
			a.kind.Set(t)
		}
		a.selected.Set("")
	}).Children(func() {
		ui.Icon(theme.TypeIcon(t)).Style(s.Dynamic(func() s.Attr {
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

	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(float32(10+depth*14))).OnClick(func() {
		if a.scope.Peek() == vault.ScopeTrash {
			a.scope.Set(vault.ScopeAll)
		}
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
						return s.Of(s.TextColor(cAccent), s.Rotate(rot))
					}
					return s.Of(s.TextColor(cTextMuted), s.Rotate(rot))
				}))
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
			ui.Column().Style(railTree).Children(func() {
				ui.For(n.Children, func(c vault.FolderNode) string { return c.Folder.ID }, func(c vault.FolderNode) {
					a.folderBranch(c)
				})
			})
		})
	}
}
