package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	root = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// The sidebar and the list share the surface behind the detail pane,
	// as vaults show a source list beside their material.
	rail     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface))
	railHead = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(14, 12, 8))

	column   = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface))
	title    = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	muted    = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	heading  = s.Of(s.FontSize(20), s.FontWeight(s.Bold))
	labelSty = s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
	valueSty = s.Of(s.FontSize(13))

	rowSty = s.Of(s.Direction(s.Horizontal), s.Padding(8, 10), s.Gap(10), s.Align(s.Center), s.Radius(8), s.Width(s.Fill))
	rowOn  = s.Of(rowSty, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))

	detail  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Background(s.Palette.Background))
	noItems = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10))
)

// view makes the window's interface: the categories, the items of the
// chosen one, and the chosen item's fields, side by side.
func (a *app) view() {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Column().Style(root).Children(func() {
		a.titleBar(bar)
		ui.Split(a.railWidth, a.sidebar, func() {
			ui.Split(a.listWidth, a.items, a.detailPane).
				Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 320}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}).Limits(ui.SplitLimits{FirstMin: 160, SecondMin: 220 + 1 + 320}).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

// titleBar draws where the system's title bar was: a strip the view fills,
// under the window controls, which drags the window. It takes the room the
// controls need, which is zero in full screen.
func (a *app) titleBar(bar ui.Reader[ui.TitleBar]) {
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Width(s.Fill), s.Height(max(b.Bottom+10, 40)))
	}))
}

// sidebar is the first column: the categories, each with the count of
// items it holds.
func (a *app) sidebar() {
	ui.Column().Style(rail).Children(func() {
		ui.Row().Style(railHead).Children(func() {
			ui.Icon(lockSVG).Style(s.Width(18), s.Height(18))
			ui.Text("vanguard").Style(title, s.Grow(1))
		})
		ui.Sidebar(a.category, func() {
			for _, cat := range categories {
				ui.SidebarItem(cat.ID, categoryIcon(cat.ID), cat.Label).Children(func() {
					// The count follows the vault, not the query: it says
					// what the category holds.
					n := a.vault.count(cat.ID)
					ui.Show(func() bool { return n > 0 }, func() {
						ui.Badge(fmt.Sprint(n))
					})
				})
			}
		}).Label("Categories")
	})
}

// items is the second column: the search field over the items of the
// chosen category.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Column().Style(s.Padding(12, 10), s.Gap(8)).Children(func() {
			ui.SearchField(a.query).Placeholder("Search").Label("Search items")
			ui.Text(func() string {
				n := len(a.shown.Get())
				if n == 1 {
					return fmt.Sprintf("%s · 1 item", categoryLabel(a.category.Get()))
				}
				return fmt.Sprintf("%s · %d items", categoryLabel(a.category.Get()), n)
			}).Style(muted)
		})
		ui.Divider()
		a.itemList()
	})
}

// itemList shows the matching items, the chosen one in the accent, or says
// there are none.
func (a *app) itemList() {
	ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
		found := func() bool { return len(a.shown.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shown, func(it item) string { return it.ID }, a.itemRow).
				Select(a.selected).RowLabel(func(it item) string { return it.Name }).
				RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
				Style(s.Grow(1), s.Padding(6), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(noItems).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.TextMuted))
				ui.Text("No items match").Style(muted)
			})
		})
	})
}

// itemRow is one item in the list: its icon, its name, and its username.
func (a *app) itemRow(it item, r ui.ListRow) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowSty
	})).Children(func() {
		ui.Icon(itemIcon(it)).Style(s.Width(20), s.Height(20), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(it.Name).Style(s.FontSize(13), s.SingleLine(true))
			sub := it.Username
			if sub == "" {
				sub = categoryLabel(it.Category)
			}
			ui.Text(sub).Style(s.FontSize(11), s.SingleLine(true), s.Opacity(0.75))
		})
		if it.Favorite {
			ui.Icon(starFilledSVG).Style(s.Width(13), s.Height(13))
		}
	})
}

// detailPane is the third column: the chosen item, or a note asking for one.
// The item changes under the pane as the choice moves, so `ui.For` makes
// its fields anew for each item, keyed by ID.
func (a *app) detailPane() {
	ui.Box().Style(detail).Children(func() {
		// chosen is the item as a list of one, for ui.For; the note asks
		// the signal itself, so it makes no list to ask.
		chosen := func() []item {
			if it := a.chosenItem.Get(); it.ID != "" {
				return []item{it}
			}
			return nil
		}
		ui.Show(func() bool { return a.chosenItem.Get().ID == "" }, func() {
			ui.Column().Style(noItems).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
				ui.Text("Choose an item to see its fields").Style(muted)
			})
		})
		ui.For(chosen, func(it item) string { return it.ID }, func(it item) {
			ui.Column().Style(s.Gap(18), s.Width(s.Fill)).Children(func() {
				a.detailHead(it)
				ui.Divider()
				a.detailFields(it)
			})
		})
	})
}

// detailHead is the item's name and category, with the action on all of it.
func (a *app) detailHead(it item) {
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Icon(itemIcon(it)).Style(s.Width(34), s.Height(34), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(it.Name).Style(heading, s.SingleLine(true))
			ui.Text(categoryLabel(it.Category)).Style(muted)
		})
		if it.Password != "" {
			ui.Button("Copy password").Style(s.FontSize(12)).OnClick(func() {
				copyText(it.Password)
			})
		}
	})
}

// detailFields is what the item holds: its username, its password, and the
// rest, each under its label with the buttons that act on it.
func (a *app) detailFields(it item) {
	ui.Column().Style(s.Gap(16), s.Width(s.Fill)).Children(func() {
		if it.Username != "" {
			a.fieldRow("Username", func() { ui.Text(it.Username).Style(valueSty) },
				func() ui.Element {
					return ui.Button("Copy").Style(s.FontSize(12)).OnClick(func() { copyText(it.Username) })
				})
		}
		if it.Password != "" {
			a.passwordRow(it)
		}
		if it.URL != "" {
			a.fieldRow("Website", func() { ui.Text(it.URL).Style(valueSty) },
				func() ui.Element {
					return ui.Button("Open").Style(s.FontSize(12)).OnClick(func() { openURL(it.URL) })
				})
		}
		if it.Notes != "" {
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Text("NOTES").Style(labelSty)
				ui.Text(it.Notes).Style(valueSty)
			})
		}
	})
}

// passwordRow shows the password as dots until Show is pressed, with the
// buttons that copy and reveal it.
func (a *app) passwordRow(it item) {
	shown := a.reveal(it.ID)
	a.fieldRow("Password", func() {
		ui.Text(func() string {
			if shown.Get() {
				return it.Password
			}
			return masked(it.Password)
		}).Style(valueSty, s.Font("SF Mono"), s.FontSize(13))
	},
		func() ui.Element {
			return ui.Button(func() string {
				// Get, not Peek: the label follows what it shows.
				if shown.Get() {
					return "Hide"
				}
				return "Show"
			}).Style(s.FontSize(12)).OnClick(func() { shown.Update(func(v bool) bool { return !v }) })
		},
		func() ui.Element {
			return ui.Button("Copy").Style(s.FontSize(12)).OnClick(func() { copyText(it.Password) })
		})
}

// fieldRow is one labelled line: its label, what it holds, and the buttons
// beside it. The buttons keep their size; only the value takes the room.
//
// The buttons are made by the functions given, not before: an element made
// as an argument belongs to the parent current then, which is not the row
// below, so it would show in the wrong place.
func (a *app) fieldRow(label string, valueFn func(), buttons ...func() ui.Element) {
	ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(labelSty)
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Basis(0)).Children(valueFn)
			for _, make := range buttons {
				// AlignSelf keeps a button at its own width in the row,
				// rather than stretched across it.
				make().Style(s.AlignSelf(s.Start))
			}
		})
	})
}

// masked is a password as dots, of the same length. Repeat counts runes,
// so a password of characters outside ASCII still gets one dot each.
func masked(pw string) string {
	return strings.Repeat("•", utf8.RuneCountInString(pw))
}
