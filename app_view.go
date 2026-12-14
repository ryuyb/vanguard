package main

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	root = s.Of(s.Width(s.Fill), s.Height(s.Fill))

	// The top bar spans the window above all three columns, and drags it.
	topBar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Height(44), s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(s.Palette.Border),
	)

	// The global search is a pill, filled rather than outlined: it reads as
	// a field without a border of its own.
	globalSearch = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.NoShrink(false),
		s.Height(26), s.Padding(0, 10), s.Radius(99),
		s.Background(s.Palette.SurfaceHover),
		s.Hover(s.Background(s.Palette.SurfacePressed)),
	)
	globalHint = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	shortcut   = s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.FontSize(10))

	userChip = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true),
		s.Padding(3, 8, 3, 3), s.Radius(99),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	userName = s.Of(s.FontSize(12), s.FontWeight(s.Medium))

	/* the rail */

	rail = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 0, 10, 0),
		s.Background(s.Palette.Surface),
	)
	railSection = s.Of(
		s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted),
		s.Padding(14, 14, 4, 14),
	)
	railItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(6, 14), s.Margin(0, 8), s.Radius(6),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	railItemOn  = s.Of(railItem, s.Background(s.Palette.Accent))
	railLabel   = s.Of(s.FontSize(13), s.SingleLine(true))
	railLabelOn = s.Of(railLabel, s.TextColor(s.Palette.AccentText))
	railCount   = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	railCountOn = s.Of(railCount, s.TextColor(s.Palette.AccentText), s.Opacity(0.75))

	/* the middle column */

	column = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface))

	// tools holds the search's icon at one end and the type filter at the
	// other: the icon becomes the field in place, so nothing moves.
	tools = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Gap(8), s.Padding(9, 10, 7, 10), s.Height(40),
	)
	iconButton = s.Of(
		s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
	// The field takes the room the icon leaves, and no more: SearchField
	// brings its own magnifier, so the row adds no icon of its own beside
	// it.
	scopedField = s.Of(s.Height(26), s.Grow(1), s.Basis(0), s.NoShrink(false))
	typeButton  = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true),
		s.Height(26), s.Padding(0, 7), s.Radius(6),
		s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	typeButtonOn = s.Of(typeButton, s.BorderColor(s.Palette.Accent))
	typeLabel    = s.Of(s.FontSize(11.5), s.SingleLine(true))
	typeLabelOn  = s.Of(typeLabel, s.TextColor(s.Palette.Accent))

	listHead = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(2, 14, 6, 14))

	rowBase = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(7, 9), s.Radius(6),
	)
	rowOn      = s.Of(rowBase, s.Background(s.Palette.Accent))
	rowName    = s.Of(s.FontSize(13), s.SingleLine(true))
	rowNameOn  = s.Of(rowName, s.TextColor(s.Palette.AccentText))
	rowSub     = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	rowSubOn   = s.Of(rowSub, s.TextColor(s.Palette.AccentText), s.Opacity(0.8))
	listBox    = s.Of(s.Grow(1), s.Basis(0), s.Padding(0, 6, 6, 6))
	emptyState = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Gap(10), s.Padding(24),
	)
	mutedText = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	/* the detail pane */

	detail = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Basis(0))

	hero = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(15),
		s.Padding(22, 28, 20, 28),
	)
	heroIcon = s.Of(
		s.Width(54), s.Height(54), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
	)
	heroTitle = s.Of(s.FontSize(25), s.FontWeight(s.Medium))
	heroSub   = s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))

	// The first group is a card; the rest are loose fields, as 1Password
	// lays a login out.
	fieldCard = s.Of(
		s.Margin(0, 28, 22, 28),
		s.BorderWidth(0.5), s.BorderColor(s.Palette.Border), s.Radius(10),
	)
	cardRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12),
		s.Padding(10, 14),
		s.BorderWidth(0.5, 0, 0, 0), s.BorderColor(s.Palette.Border),
	)
	cardRowFirst = s.Of(cardRow, s.BorderWidth(0))
	cardRowHover = s.Of(cardRow, s.Hover(s.Background(s.Palette.SurfaceHover)))

	loose = s.Of(s.Margin(0, 28, 20, 28))

	fieldLabel   = s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent), s.SingleLine(true))
	fieldValue   = s.Of(s.FontSize(16.5), s.SingleLine(true))
	fieldValueSm = s.Of(s.FontSize(15), s.SingleLine(true))
	fieldMono    = s.Of(s.FontSize(15), s.Font("SF Mono"), s.SingleLine(true))
	fieldWrap    = s.Of(s.FontSize(14.5), s.LineHeight(1.55))

	// The actions of a row show as it is hovered: the row is a group, and
	// they are the elements that follow its pointer.
	fieldActions = s.Of(
		s.Direction(s.Horizontal), s.Gap(2), s.NoShrink(true),
		s.Opacity(0), s.GroupHover(s.Opacity(1)),
	)
	actionButton = s.Of(
		s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
	)

	metaLine = s.Of(
		s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center),
		s.Padding(0, 20, 14, 20), s.LineHeight(1.75),
	)

	/* the user's menu */

	menuPanel = s.Of(s.Width(242), s.Padding(4))
	menuHead  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 10, 11, 10))
	menuName  = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
	menuEmail = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	menuItem  = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(5, 10), s.Radius(6), s.FontSize(12.5),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	menuKey       = s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Font("SF Mono"))
	menuDanger    = s.Of(menuItem, s.TextColor(s.Palette.Danger))
	menuDangerHov = s.Of(menuDanger, s.Hover(s.Background(s.Palette.SurfacePressed)))
	menuStatus    = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(7, 10, 5, 10))
	statusDot     = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success))
)

// view makes the window's interface: the bar over everything, then the
// sections, the items of the chosen one, and the chosen item's fields.
func (a *app) view() {
	ui.Column().Style(root).Children(func() {
		a.topBar()
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Split(a.railWidth, a.rail, func() {
				ui.Split(a.listWidth, a.items, a.detailPane).
					Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 300}).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			}).Limits(ui.SplitLimits{FirstMin: 150, SecondMin: 220 + 1 + 300}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

// topBar draws the window's bar: the room the traffic lights take, a global
// search, and the user. The bar drags the window, so the whole strip moves
// it, as a native title bar does.
func (a *app) topBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(topBar).Children(func() {
		// The traffic lights sit over the rail, so the bar keeps their
		// room: it is zero in full screen, where they hide.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(bar.Get().Left+8), s.NoShrink(true))
		}))
		a.globalField()
		a.userChip()
	})
}

// globalField is the search over the whole vault, whatever the filter is.
// Typing in it narrows every cipher, and choosing one opens it.
func (a *app) globalField() {
	ui.Box().Style(s.Grow(1), s.Basis(0), s.NoShrink(false)).Children(func() {
		ui.Show(func() bool { return !a.globalOpen.Get() }, func() {
			ui.Row().Style(globalSearch).OnClick(func() { a.globalOpen.Set(true) }).Children(func() {
				ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				ui.Text("Search all items").Style(globalHint, s.Grow(1))
				ui.Text("⌘K").Style(shortcut)
			})
		})
		ui.Show(a.globalOpen.Get, func() {
			ui.SearchField(a.globalQuery).
				Placeholder("Search all items").
				Label("Search all items").
				Style(s.Width(s.Fill), s.Height(26))
		})
	})
}

// userChip is the person the vault is open for, and the menu they act
// through: lock, sync, preferences, and the way out.
func (a *app) userChip() {
	open := a.userMenuOpen
	chip := ui.Row().Style(userChip).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Avatar(a.user.Name, nil).Style(s.Width(22), s.Height(22))
		ui.Text(a.user.Name).Style(userName)
		ui.Icon(chevronSVG).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
	})
	ui.Popover(chip, open, a.userMenu, ui.Placement{Side: ui.SideBottom, Align: s.End})
}

// userMenu is the panel under the chip.
func (a *app) userMenu(panel ui.Element) {
	panel.Style(menuPanel)
	ui.Column().Children(func() {
		ui.Row().Style(menuHead).Children(func() {
			ui.Avatar(a.user.Name, nil).Style(s.Width(34), s.Height(34))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(a.user.Name).Style(menuName)
				ui.Text(a.user.Email).Style(menuEmail)
			})
		})
		ui.Divider()
		ui.Row().Style(menuStatus).Children(func() {
			ui.Box().Style(statusDot)
			ui.Text(func() string {
				if a.locked.Peek() {
					return "Locked"
				}
				return "Unlocked"
			})
		})
		ui.Divider()
		a.menuEntry("Lock now", "⌘L", lockSVG, a.lock, false)
		a.menuEntry("Sync now", "⌘R", syncSVG, a.sync, false)
		ui.Divider()
		a.menuEntry("Preferences…", "⌘,", settingsSVG, a.preferences, false)
		a.menuEntry("About vanguard", "", infoSVG, a.about, false)
		ui.Divider()
		a.menuEntry("Sign out", "⇧⌘Q", signOutSVG, a.signOut, true)
	})
}

// menuEntry is one line of the user's menu: its icon, its name, and the key
// that does the same, if one does.
func (a *app) menuEntry(label, key string, icon *ui.SVG, do func(), danger bool) {
	style := menuItem
	if danger {
		style = menuDanger
	}
	ui.Row().Style(style).OnClick(func() {
		a.userMenuOpen.Set(false)
		do()
	}).Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
		ui.Text(label).Style(s.Grow(1), s.Basis(0))
		if key != "" {
			ui.Text(key).Style(menuKey)
		}
	})
}

// rail is the first column: the vault's sections, and its folders under
// them. A folder narrows what the section holds; the type filter narrows it
// again, so a folder's logins is both.
func (a *app) rail() {
	ui.Column().Style(rail).Children(func() {
		ui.Text("Vault").Style(railSection)
		a.railEntry(scopeAll, "All items")
		a.railEntry(scopeFavorites, "Favorites")
		if len(a.vault.folders) > 0 {
			ui.Text("Folders").Style(railSection)
			for _, f := range a.vault.folders {
				a.folderEntry(f)
			}
		}
		ui.Box().Style(s.Grow(1), s.Basis(0))
		a.railEntry(scopeTrash, "Trash")
	})
}

// railEntry is one section of the rail: its icon, its name, and how many
// ciphers it holds with the type filter's choice.
func (a *app) railEntry(sc scope, label string) {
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
				return s.Of(s.Width(15), s.Height(15), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
		}))
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		// The count follows the type filter, and nothing else here reads a
		// signal outside a binding.
		ui.Show(func() bool {
			return a.vault.count(filter{Scope: sc, Type: a.kind.Get()}) > 0
		}, func() {
			ui.Text(func() string {
				return fmt.Sprint(a.vault.count(filter{Scope: sc, Type: a.kind.Get()}))
			}).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})
}

// folderEntry is one folder: as a section's entry, but it chooses a folder
// within the section chosen, not the section itself.
func (a *app) folderEntry(f folder) {
	chosen := func() bool {
		return a.folder.Get() == f.ID
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).OnClick(func() {
		a.folder.Set(f.ID)
		a.selected.Set("")
	}).Children(func() {
		ui.Icon(folderSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
		}))
		ui.Text(f.Name).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		count := func() int {
			return a.vault.count(filter{
				Scope: a.scope.Get(), Folder: f.ID, Type: a.kind.Get(),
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
}

// items is the second column: the filter's field and type, then the items
// they leave.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		a.tools()
		ui.Text(func() string {
			n := len(a.shown.Get())
			if n == 1 {
				return fmt.Sprintf("%s · 1 item", a.where())
			}
			return fmt.Sprintf("%s · %d items", a.where(), n)
		}).Style(listHead)
		a.itemList()
	})
}

// tools holds the scoped search and the type filter, at opposite ends: the
// icon becomes the field where it stands, so the filter does not move.
func (a *app) tools() {
	ui.Row().Style(tools).Children(func() {
		ui.Box().Style(
			s.Grow(1), s.Basis(0), s.Direction(s.Horizontal), s.Align(s.Center),
		).Children(func() {
			ui.Show(func() bool { return !a.searchOpen.Get() }, func() {
				ui.Box().Style(iconButton, s.NoShrink(true)).
					Tooltip("Filter these items").
					OnClick(func() { a.searchOpen.Set(true) }).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(15), s.Height(15))
				})
			})
			ui.Show(a.searchOpen.Get, func() {
				ui.Box().Style(s.Grow(1), s.Basis(0), s.NoShrink(false)).Children(func() {
					ui.SearchField(a.query).
						Placeholder("Filter in " + a.where()).
						Label("Filter these items").
						Style(scopedField)
				})
			})
		})
		a.typeFilter()
	})
}

// typeFilter is the drop-down over the types, at the tool row's end.
func (a *app) typeFilter() {
	options := []string{"", "login", "note", "card", "identity", "ssh"}
	chosen := func() bool { return a.kind.Peek() != 0 }
	button := ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return typeButtonOn
		}
		return typeButton
	})).Children(func() {
		ui.Text(func() string {
			if t := a.kind.Get(); t != 0 {
				return t.label()
			}
			return "All types"
		}).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return typeLabelOn
			}
			return typeLabel
		}))
		ui.Icon(chevronSVG).Style(s.Width(9), s.Height(9), s.TextColor(s.Palette.TextMuted))
	})
	open := a.typeMenuOpen
	ui.Popover(button, open, func(panel ui.Element) {
		panel.Style(s.Of(menuPanel, s.Width(168)))
		ui.Column().Children(func() {
			for _, o := range options {
				value := o
				selected := func() bool { return typeOf(value) == a.kind.Peek() }
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if selected() {
						return s.Of(menuItem, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
					}
					return menuItem
				})).OnClick(func() {
					a.kind.Set(typeOf(value))
					open.Set(false)
					a.selected.Set("")
				}).Children(func() {
					ui.Text(typeName(value)).Style(s.Grow(1), s.Basis(0))
					if t := typeOf(value); t != 0 {
						// The count follows the section and folder chosen,
						// as the badge does.
						ui.Text(func() string {
							return fmt.Sprint(a.vault.count(filter{
								Scope: a.scope.Get(), Folder: a.folder.Get(), Type: t,
							}))
						}).Style(menuKey)
					}
				})
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, MatchWidth: false})
}

// typeOf is the type a filter value stands for, 0 for every type.
func typeOf(v string) cipherType {
	switch v {
	case "login":
		return typeLogin
	case "note":
		return typeNote
	case "card":
		return typeCard
	case "identity":
		return typeIdentity
	case "ssh":
		return typeSSHKey
	}
	return 0
}

// typeName is the name a filter value shows.
func typeName(v string) string {
	if t := typeOf(v); t != 0 {
		return t.label()
	}
	return "All types"
}

// where names what the list shows: the section, and the folder under it.
func (a *app) where() string {
	if id := a.folder.Peek(); id != "" {
		if name := a.vault.folderName(id); name != "" {
			return name
		}
	}
	switch a.scope.Peek() {
	case scopeFavorites:
		return "Favorites"
	case scopeTrash:
		return "Trash"
	}
	return "All items"
}

// itemList shows the ciphers the filter leaves, the chosen one in the
// accent, or says there are none.
func (a *app) itemList() {
	ui.Box().Style(listBox).Children(func() {
		found := func() bool { return len(a.shown.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shown, func(c cipher) string { return c.ID }, a.itemRow).
				Select(a.selected).
				RowLabel(func(c cipher) string { return c.Name }).
				RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.TextMuted))
				ui.Text("No items match").Style(mutedText)
			})
		})
	})
}

// itemRow is one cipher in the list: its type's icon, its name, and the
// line under it.
func (a *app) itemRow(c cipher, r ui.ListRow) {
	on := func() bool { return r.Selected() }
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if on() {
			return rowOn
		}
		return rowBase
	})).Children(func() {
		ui.Icon(typeIcon(c.Type)).Style(s.Dynamic(func() s.Attr {
			if on() {
				return s.Of(s.Width(17), s.Height(17), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Width(17), s.Height(17), s.TextColor(s.Palette.TextMuted))
		}), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(c.Name).Style(s.Dynamic(func() s.Attr {
				if on() {
					return rowNameOn
				}
				return rowName
			}))
			ui.Text(c.subtitle()).Style(s.Dynamic(func() s.Attr {
				if on() {
					return rowSubOn
				}
				return rowSub
			}))
		})
		if c.Favorite {
			ui.Icon(starFilledSVG).Style(s.Dynamic(func() s.Attr {
				if on() {
					return s.Of(s.Width(11), s.Height(11), s.TextColor(s.Palette.AccentText))
				}
				return s.Of(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			}), s.NoShrink(true))
		}
	})
}

// detailPane is the third column: the chosen cipher, or a note asking for
// one. The cipher changes under the pane as the choice moves, so ui.For
// makes its fields anew for each, keyed by ID.
func (a *app) detailPane() {
	chosen := func() []cipher {
		if c := a.chosenCipher.Get(); c.ID != "" {
			return []cipher{c}
		}
		return nil
	}
	ui.Box().Style(detail).Children(func() {
		ui.Show(func() bool { return a.chosenCipher.Get().ID == "" }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
				ui.Text("Choose an item to see its fields").Style(mutedText)
			})
		})
		ui.For(chosen, func(c cipher) string { return c.ID }, a.detailView)
	})
}

// detailView is one cipher, as 1Password lays one out: its icon and name, a
// card of its own fields, then the loose ones, and the times it changed.
func (a *app) detailView(c cipher) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.hero(c)
		// The fields scroll; the hero stays over them, and the times under
		// them, as 1Password keeps both in place.
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
			// The column starts at the top and keeps its rows at their own
			// height: a scrolled child that stretches spreads the rows over
			// the room the view has, not the room they need.
			ui.Column().Style(s.Grow(0)).Children(func() {
				a.fieldCard(c)
				a.looseFields(c)
			})
		})
		a.meta(c)
	})
}

// hero is the cipher's icon and name, with its kind and folder under them.
func (a *app) hero(c cipher) {
	ui.Row().Style(hero).Children(func() {
		ui.Box().Style(heroIcon).Children(func() {
			ui.Icon(typeIcon(c.Type)).Style(s.Width(29), s.Height(29))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(heroTitle, s.SingleLine(true))
			ui.Text(c.describe(a.vault)).Style(heroSub, s.SingleLine(true))
		})
		ui.Row().Style(s.Gap(2)).Children(func() {
			a.action(editSVG, "Edit", a.edit)
			a.action(moreSVG, "More", func() {})
		})
	})
}

// fieldCard is the cipher's own fields, in the bordered card. It holds the
// first group of every type: the credentials of a login, the numbers of a
// card, the name of an identity, the key of an SSH key.
func (a *app) fieldCard(c cipher) {
	rows := a.cardRows(c)
	if len(rows) == 0 {
		return
	}
	ui.Column().Style(fieldCard).Children(func() {
		for i, row := range rows {
			row := row
			style := cardRow
			if i == 0 {
				style = cardRowFirst
			}
			ui.Row().Style(s.Of(style, s.Hover(s.Background(s.Palette.SurfaceHover)))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
					ui.Text(row.label).Style(fieldLabel)
					row.value(a)
				})
				if row.adorn != nil {
					row.adorn(a)
				}
				a.rowActions(row.actions)
			})
		}
	})
}

// looseFields are the cipher's other fields, under the card and without a
// border: its websites, its custom fields, and its notes.
//
// Rows with no label of their own follow the one above them closely: they
// are the second and later websites of a login, which the first names for
// all of them.
func (a *app) looseFields(c cipher) {
	// Rows gather into runs: a run is a row with a label and the label-less
	// rows that follow it, as a login's websites. The runs are spaced
	// apart; the rows within one are close, since they are one thing.
	var run []detailRow
	flush := func() {
		if len(run) == 0 {
			return
		}
		rows := run
		run = nil
		ui.Column().Style(loose, s.Gap(10)).Children(func() {
			for _, row := range rows {
				row := row
				// The row is its label over its value, with the actions at
				// its end. A wrapping value, a note or an address, takes
				// the whole width, so the actions go under it rather than
				// squeezing it into a column.
				ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
					if row.label != "" {
						ui.Text(row.label).Style(fieldLabel)
					}
					ui.Row().Style(s.Align(s.Start), s.Gap(10), s.Width(s.Fill)).Children(func() {
						ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
							row.value(a)
						})
						if len(row.actions) > 0 {
							ui.Row().Style(fieldActions, s.Padding(2, 0, 0, 0)).Children(func() {
								for _, act := range row.actions {
									act := act
									a.action(act.icon, act.label, act.do)
								}
							})
						}
					})
				})
			}
		})
	}
	for _, row := range a.looseRows(c) {
		if row.label != "" {
			flush()
		}
		run = append(run, row)
	}
	flush()
}

// meta is the times of the cipher, centered under its fields.
func (a *app) meta(c cipher) {
	ui.Text(func() string {
		line := "modified: " + stamp(c.UpdatedAt) + "\ncreated: " + stamp(c.CreatedAt)
		if c.Login != nil && !c.Login.PasswordRevisionDate.IsZero() {
			line += "\npassword changed: " + stamp(c.Login.PasswordRevisionDate)
		}
		return line
	}).Style(metaLine)
}

// action is an icon button of the detail pane: its icon, its name for the
// pointer, and what it does.
func (a *app) action(icon *ui.SVG, label string, do func()) {
	ui.Box().Style(actionButton, s.NoShrink(true)).Tooltip(label).OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15))
	})
}

// rowActions is the actions of a card's row, which show as the row is
// hovered.
func (a *app) rowActions(actions []rowAction) {
	if len(actions) == 0 {
		return
	}
	ui.Row().Style(fieldActions, s.Padding(14, 0, 0, 0)).Children(func() {
		for _, act := range actions {
			act := act
			a.action(act.icon, act.label, act.do)
		}
	})
}

// stamp writes a time as the detail pane shows it.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("1/2/2006, 3:04:05 PM")
}

// describe names what the cipher is: its type, and its folder, as the
// header under its name says.
func (c cipher) describe(v vault) string {
	kind := c.Type.noun()
	if name := v.folderName(c.FolderID); name != "" {
		return kind + " · " + name
	}
	return kind
}

// masked is a secret as dots, of the same length. Repeat counts runes, so a
// secret of characters outside ASCII still gets one dot each.
func masked(secret string) string {
	return strings.Repeat("•", utf8RuneCount(secret))
}
