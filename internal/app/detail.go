package app

import (
	"strings"
	"time"

	"vanguard/internal/keys"
	"vanguard/internal/vault"

	"vanguard/internal/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// detailPane is the third column: the chosen cipher, or a note asking for
// one. The cipher changes under the pane as the choice moves, so ui.For
// makes its fields anew for each, keyed by ID.
func (a *app) detailPane() {
	chosen := func() []vault.Cipher {
		if c := a.chosenCipher.Get(); c.ID != "" {
			return []vault.Cipher{c}
		}
		return nil
	}
	ui.Box().Style(detail).Children(func() {
		ui.Show(func() bool { return a.chosenCipher.Get().ID == "" }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Box().Style(emptyTile).Children(func() {
					ui.Icon(theme.AllIcon).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.TextMuted))
				})
				ui.Text("Choose an item to see its fields").Style(emptyTitle)
				ui.Text(func() string {
					return "Pick an item from the list, or press " + keys.Keys("CmdOrCtrl+K") + " to search the whole vault."
				}).Style(mutedText)
			})
		})
		ui.For(chosen, func(c vault.Cipher) string { return c.ID }, a.detailView)
	})
}

// detailView is one cipher: its hero, a card per group of fields, and the
// times it changed.
func (a *app) detailView(c vault.Cipher) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.hero(c)
		// The fields scroll; the hero stays over them, and the times under
		// them, as a vault's client keeps both in place.
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
			// The column starts at the top and keeps its rows at their own
			// height: a scrolled child that stretches spreads the rows over
			// the room the view has, not the room they need.
			ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(contentCol).Children(func() {
					a.fieldCard(c)
					a.looseFields(c)
				})
			})
		})
		a.meta(c)
	})
}

// hero is the cipher's icon and name, with its kind and folder under them.
func (a *app) hero(c vault.Cipher) {
	fg := theme.TypeColor(c.Type)
	ui.Row().Style(hero).Children(func() {
		ui.Box().Style(heroTile, s.Background(fg.Alpha(0.13))).Children(func() {
			ui.Icon(theme.TypeIcon(c.Type)).Style(s.Width(26), s.Height(26), s.TextColor(fg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(heroTitle, s.SingleLine(true))
			ui.Text(func() string { return vault.Describe(c, a.vault.Get()) }).Style(heroSub, s.SingleLine(true))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			a.favButton(c)
			ui.Row().Style(heroButton).Tooltip("Edit item").Label("Edit item").Role(ui.RoleButton).Focusable().
				OnClick(func() { a.editCipher(c) }).Children(func() {
				ui.Icon(editSVG).Style(s.Width(13), s.Height(13))
				ui.Text("Edit")
			})
			a.actionMenu(c)
		})
	})
}

// favButton is the hero's star: a click adds the item to favorites or
// takes it out, without a menu in the way. Its fill says which state it is
// in, and the item moves to the top of its section as it changes.
func (a *app) favButton(c vault.Cipher) {
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if c.Favorite {
			return favButtonOn
		}
		return favButton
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
		ui.Icon(func() *ui.SVG {
			if c.Favorite {
				return starFilledSVG
			}
			return starSVG
		}).Style(s.Width(16), s.Height(16))
	})
}

// itemMenu is the item's actions, shared by the hero's ⋯ button and the
// list's context menu. The star is the hero's own button and the list's
// star mark, so the menu does not repeat it.
func (a *app) itemMenu(c vault.Cipher, m *ui.Menu) {
	if c.Deleted() {
		m.Item("Restore").OnClick(func() { a.TrashCipher(c, false) })
		m.Separator()
		m.Item("Delete permanently").Danger().OnClick(func() { a.deleteForever(c) })
		return
	}
	m.Item("Edit item").OnClick(func() { a.editCipher(c) })
	m.Separator()
	m.Item("Move to trash").Danger().OnClick(func() { a.TrashCipher(c, true) })
}

func (a *app) actionMenu(c vault.Cipher) {
	ui.Box().Style(actionButton, s.NoShrink(true)).Tooltip("More actions").Label("More actions").
		Role(ui.RoleButton).Focusable().
		PopoverMenuButton(func(m *ui.Menu) {
			a.itemMenu(c, m)
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
		}).Children(func() {
		ui.Icon(moreSVG).Style(s.Width(15), s.Height(15))
	})
}

// fieldCard is the cipher's own fields, in the bordered card. It holds the
// first group of every type: the credentials of a login, the numbers of a
// card, the name of an identity, the key of an SSH key.
func (a *app) fieldCard(c vault.Cipher) {
	rows := a.cardRows(c)
	if len(rows) == 0 {
		return
	}
	a.card(rows)
}

// card lays rows out in one bordered card, each row divided from the one
// above it. Every row is a group, so its actions show as it is hovered.
func (a *app) card(rows []detailRow) {
	ui.Column().Style(fieldCard).Children(func() {
		for i, row := range rows {
			row := row
			style := cardRow
			if i == 0 {
				style = cardRowFirst
			}
			ui.Row().Group().Style(style).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
					if row.label != "" {
						ui.Text(row.label).Style(fieldLabel)
					}
					row.value(a)
				})
				// The right end: the adorn the row shows, and the actions
				// that replace it on hover, both flush to the same edge.
				ui.Box().Style(rowSlot).Children(func() {
					if row.adorn != nil {
						adornStyle := adornWrap
						if len(row.actions) > 0 {
							adornStyle = adornWrapHover
						}
						ui.Row().Style(adornStyle).Children(func() { row.adorn(a) })
					}
					if len(row.actions) > 0 {
						ui.Row().Style(fieldActions).Children(func() {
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

// looseFields are the cipher's other fields, under the first card: its
// websites, its custom fields, and its notes. Each group of rows is a card
// of its own, rows of the same group sharing one.
func (a *app) looseFields(c vault.Cipher) {
	var group string
	var run []detailRow
	flush := func() {
		if len(run) == 0 {
			return
		}
		rows := run
		run = nil
		a.card(rows)
	}
	for _, row := range a.looseRows(c) {
		if row.group != group {
			flush()
			group = row.group
		}
		run = append(run, row)
	}
	flush()
}

// meta is the times of the cipher, centered under its fields.
func (a *app) meta(c vault.Cipher) {
	ui.Text(func() string {
		parts := []string{
			"Edited " + stamp(c.UpdatedAt),
			"Created " + stamp(c.CreatedAt),
		}
		if c.Login != nil && !c.Login.PasswordRevisionDate.IsZero() {
			parts = append(parts, "Password changed "+stamp(c.Login.PasswordRevisionDate))
		}
		return strings.Join(parts, "  ·  ")
	}).Style(metaLine)
}

// action is an icon button of the detail pane: its icon, its name for the
// pointer, and what it does.
func (a *app) action(icon *ui.SVG, label string, do func()) {
	ui.Box().Style(actionButton, s.NoShrink(true)).Tooltip(label).Role(ui.RoleButton).Label(label).OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15))
	})
}

// stamp writes a time as the detail pane shows it.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("Jan 2, 2006")
}

// masked is a secret as dots, of the same length. Repeat counts runes, so a
// secret of characters outside ASCII still gets one dot each.
func masked(secret string) string {
	return strings.Repeat("•", utf8RuneCount(secret))
}
