package launcher

import (
	"fmt"
	"time"

	"vanguard/internal/kbd"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var searchIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/></svg>`))

var (
	shieldIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2.5 4.5 6v5.5c0 5 3.2 8.7 7.5 10 4.3-1.3 7.5-5 7.5-10V6L12 2.5z"/></svg>`))
	shieldCheckIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2.5 4.5 6v5.5c0 5 3.2 8.7 7.5 10 4.3-1.3 7.5-5 7.5-10V6L12 2.5z"/><path d="m9.2 12 2 2 3.8-4"/></svg>`))
	warnIcon        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><path d="M12 9v4M12 17h.01"/></svg>`))
)

var (
	// Translucent glass tokens for the vibrant Quick Access panel so
	// surfaces, selection highlights, dividers, and muted text blend
	// naturally with macOS vibrancy without affecting the opaque main window.
	glassScrim      = s.LightDark(s.RGBA(252, 253, 255, 0.58), s.RGBA(24, 27, 34, 0.58))
	glassDivider    = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.10))
	glassSubDivider = s.LightDark(s.RGBA(15, 23, 42, 0.055), s.RGBA(255, 255, 255, 0.07))
	glassSelBg      = s.LightDark(s.Hex("#2457D6").Alpha(0.12), s.Hex("#5B8DEF").Alpha(0.22))
	glassSelBorder  = s.LightDark(s.Hex("#2457D6").Alpha(0.18), s.Hex("#5B8DEF").Alpha(0.28))
	glassCopyBg     = s.LightDark(s.Hex("#2457D6").Alpha(0.25), s.Hex("#5B8DEF").Alpha(0.38))
	glassCopyBorder = s.LightDark(s.Hex("#2457D6").Alpha(0.42), s.Hex("#5B8DEF").Alpha(0.55))
	glassHoverBg    = s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(255, 255, 255, 0.06))
	glassBtnBg      = s.LightDark(s.RGBA(15, 23, 42, 0.055), s.RGBA(255, 255, 255, 0.08))
	glassBtnHoverBg = s.LightDark(s.RGBA(15, 23, 42, 0.10), s.RGBA(255, 255, 255, 0.14))
	glassBtnBorder  = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.10))
	glassMuted      = s.LightDark(s.RGBA(17, 24, 39, 0.58), s.RGBA(243, 245, 248, 0.58))
	glassSecondary  = s.LightDark(s.RGBA(17, 24, 39, 0.76), s.RGBA(243, 245, 248, 0.78))

	panelPage     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0))
	listPageEnter = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Gap(0),
		s.Enter(s.Opacity(0), s.X(-10)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}),
	)
	detailPageEnter = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Gap(0),
		s.Enter(s.Opacity(0), s.X(12)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Opacity: true, Pose: true}),
	)
	glassColorAnim = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 100 * time.Millisecond}, Colors: true})
	search         = s.Of(s.Direction(s.Horizontal), s.Padding(16, 20), s.Gap(14), s.Align(s.Center))
	glass          = s.Of(s.Width(22), s.Height(22), s.TextColor(theme.Accent), s.NoShrink(true))
	input          = s.Of(s.Grow(1), s.FontSize(21), s.FontWeight(s.Medium), s.TextColor(theme.TextPrimary), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Focused(s.BorderColor(s.Transparent)))
	// results grows into the room the panel gives it, and asks for no more
	// than its rows: the panel is as tall as they are.
	results = s.Of(s.Grow(1), s.Basis(0))
	list    = s.Of(s.Grow(1), s.Padding(6, 10, 8, 10), s.Background(s.Transparent))
	// empty is the note the panel shows in place of results.
	empty  = s.Of(s.Padding(16, 20), s.FontSize(13), s.TextColor(glassMuted))
	row    = s.Of(s.Direction(s.Horizontal), s.Padding(8, 12), s.Gap(12), s.Align(s.Center), s.Radius(9), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(glassHoverBg)), glassColorAnim)
	rowSel = s.Of(row, s.Background(glassSelBg), s.BorderColor(glassSelBorder), s.Hover(s.Background(glassSelBg)))
	names  = s.Of(s.Grow(1), s.Gap(2))
	// title is the item's name with its type; place is the username or
	// folder it belongs to, under it.
	title        = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary), s.SingleLine(true))
	place        = s.Of(s.FontSize(11.5), s.TextColor(glassMuted), s.SingleLine(true))
	footer       = s.Of(s.Direction(s.Horizontal), s.Padding(10, 20), s.Gap(16), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(glassDivider))
	hint         = s.Of(s.FontSize(11), s.TextColor(glassMuted))
	searchShield = s.Of(
		s.Width(28), s.Height(28), s.Radius(7), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(glassBtnBg), s.BorderWidth(0.5), s.BorderColor(glassBtnBorder),
		s.Hover(s.Background(glassBtnHoverBg)), glassColorAnim,
	)
	searchShieldCount = s.Of(
		s.Padding(1, 6), s.Radius(99), s.NoShrink(true),
		s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(theme.Danger),
		s.Background(theme.DangerSoft),
	)
	// section labels the list before a search.
	section = s.Of(s.Padding(10, 22, 4, 22), s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.6), s.TextColor(glassMuted))
)

// view makes the panel's interface, once at creation.
func (l *Launcher) view() {
	c := ui.Current()
	l.viewCtx = c
	l.results = ui.NewMemoFunc(func() []vault.Cipher { return l.find() }, sameCiphers)
	// The sizer steps the height as the rows change. Its frame loop belongs
	// to this view, so it is made here, and closes with the window.
	l.size = newSizer(l.win, c)

	l.watchResults()
	l.watchDetail()
	l.watchDetailSecurity()
	l.bindKeys()
	// A light frosted scrim over the vibrancy material softens busy wallpapers
	// while keeping the glass translucent.
	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(glassScrim)
		}
		return s.Background(theme.DetailBg)
	}))

	// The panel has three states: the list, the detail page of the item →
	// opened, or the inline master password prompt for a Reprompt item.
	pageKey := func() string {
		if rp := l.repromptItem.Get(); rp != nil {
			return "reprompt:" + rp.ID
		}
		return l.detailID.Get()
	}
	ui.Column().Style(panelPage).Children(func() {
		ui.DynamicOn(pageKey, func(key string) {
			if rp := l.repromptItem.Peek(); rp != nil {
				l.repromptPage(*rp)
				return
			}
			if key == "" {
				l.listPage()
				return
			}
			l.detailPage()
		})
	})
}

// listPage is the search field, the rows under it, and the footer.
func (l *Launcher) listPage() {
	ui.Column().Style(listPageEnter).Children(func() {
		l.searchRow()
		ui.Divider().Style(s.Background(glassDivider))
		l.resultsPane()
		l.footer()
	})
}

func sameCiphers(a, b []vault.Cipher) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Type != b[i].Type ||
			a[i].Notes != b[i].Notes || a[i].Favorite != b[i].Favorite || a[i].FolderID != b[i].FolderID ||
			!a[i].UpdatedAt.Equal(b[i].UpdatedAt) {
			return false
		}
	}
	return true
}

// watchResults keeps the choice, the scroll and the height with the rows:
// the first row is chosen as they change, so that Enter opens it at once,
// and a new set of rows starts at its top, since the list would otherwise
// scroll along with the row that was at the top.
func (l *Launcher) watchResults() {
	ui.WatchFunc(l.results.Get, func(r, _ []vault.Cipher) {
		if len(r) > 0 {
			l.chosen.Set(r[0].ID)
		} else {
			l.chosen.Set("")
		}
		if l.list != nil {
			l.list.ScrollTo(0, s.Start)
		}
		l.Fit()
	}, sameCiphers)
}

// bindKeys binds the panel's keys. Escape clears the query first, then
// hides the panel, as Spotlight does; → opens the chosen item's details.
// The list's keys do nothing while the detail page shows, which binds its
// own.
func (l *Launcher) bindKeys() {
	onList := func(fn func()) func() {
		return func() {
			if l.detailID.Peek() == "" && l.repromptItem.Peek() == nil {
				fn()
			}
		}
	}
	ui.Shortcut(0, ui.KeyEscape, onList(func() {
		if l.query.Peek() != "" {
			l.query.Set("")
			return
		}
		l.hide()
	}))
	ui.Shortcut(0, ui.KeyRight, onList(l.enterDetail))
	ui.Shortcut(0, ui.KeyDown, onList(func() { l.move(1) }))
	ui.Shortcut(0, ui.KeyUp, onList(func() { l.move(-1) }))
	ui.Shortcut(0, ui.KeyEnter, onList(l.open))
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyH, func() {
		if l.OpenSecurity == nil {
			return
		}
		if l.SecuritySummary != nil {
			if _, state := l.SecuritySummary(); state == SecurityHidden || state == "" {
				return
			}
		}
		l.hide()
		l.OpenSecurity()
	})
	// The copy shortcuts work on both pages: on the list they take the
	// chosen row's item, on the detail page the item shown. The search
	// field takes Cmd+C first, in listKey, when it has the focus.
	for _, q := range quickKeys {
		ui.Shortcut(q.mods, q.key, func() {
			if l.repromptItem.Peek() != nil {
				return
			}
			l.quickCopy(q.kind)
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
}

// searchRow is the field the user types a query into, over the magnifier.
func (l *Launcher) searchRow() {
	ui.Row().Style(search).Children(func() {
		ui.Icon(searchIcon).Style(glass)
		// → leaves the field for the chosen item's details, as an input
		// would otherwise keep it to move the caret.
		l.input = ui.TextInput(l.query).Placeholder(locales.QaSearchVault()).OnSubmit(l.open).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyRight && k.Mods == 0 {
					l.enterDetail()
					return true
				}
				if k.Key == ui.KeyTab && k.Mods == 0 && l.Accounts != nil && len(l.Accounts()) > 1 {
					l.cycleAccountScope()
					return true
				}
				return l.listKey(k)
			})
		l.input.AutoFocus().Label(locales.QaSearchVault()).Style(input)
		ui.Show(func() bool { return l.Accounts != nil && len(l.Accounts()) > 1 }, func() {
			ui.Row().Style(
				s.Padding(3, 8), s.Radius(6), s.NoShrink(true),
				s.Background(glassBtnBg), s.BorderWidth(1), s.BorderColor(glassBtnBorder),
			).Role(ui.RoleButton).Label(locales.AccountAllTitle()).Focusable().
				OnClick(l.cycleAccountScope).Children(func() {
				ui.Text(func() string {
					cur := l.accountScope.Get()
					if cur == "" {
						return locales.AccountAllShort()
					}
					if l.Accounts != nil {
						for _, acc := range l.Accounts() {
							if acc.ID == cur {
								return acc.Label
							}
						}
					}
					return locales.AccountAllShort()
				}).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(glassSecondary), s.SingleLine(true))
			})
		})
		l.securityShieldButton()
	})
}

// securityShieldButton is the fixed shield entry at the right of the search
// row: it shows the pending check count (1–4), turns green when all checks
// passed, and opens the main window's Watchtower.
func (l *Launcher) securityShieldButton() {
	if l.SecuritySummary == nil {
		return
	}
	ui.DynamicOn(func() string {
		if l.SecurityRev != nil {
			l.SecurityRev.Get()
		}
		count, state := l.SecuritySummary()
		return fmt.Sprintf("%s:%d", state, count)
	}, func(string) {
		count, state := l.SecuritySummary()
		if state == SecurityHidden || state == "" {
			return
		}
		tooltip := locales.QaSecurityTitle()
		switch state {
		case SecurityFinding:
			tooltip = locales.QaSecurityPending(count)
		case SecurityPassed:
			tooltip = locales.QaSecurityPassed()
		case SecurityChecking:
			tooltip = locales.QaSecurityChecking()
		}
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
			if state == SecurityFinding && count > 0 {
				ui.Text(fmt.Sprint(count)).Style(searchShieldCount)
			}
			icon := shieldIcon
			color := theme.TextMuted
			switch state {
			case SecurityFinding:
				icon = warnIcon
				color = theme.Warning
			case SecurityPassed:
				icon = shieldCheckIcon
				color = theme.Success
			case SecurityChecking:
				color = theme.Accent
			}
			ui.Row().Style(searchShield).Role(ui.RoleButton).Label(tooltip).Tooltip(tooltip).
				Focusable().OnClick(func() {
				l.hide()
				if l.OpenSecurity != nil {
					l.OpenSecurity()
				}
			}).Children(func() {
				ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(color), s.NoShrink(true))
			})
		})
	})
}

// resultsPane holds the rows, or the note that says why there are none.
func (l *Launcher) resultsPane() {
	ui.Box().Style(results).Children(func() {
		found := func() bool { return len(l.results.Get()) > 0 }
		// The heading says what the rows are only before a search: the
		// items used last. A search's results speak for themselves.
		ui.Show(func() bool { return l.query.Get() == "" && found() }, func() {
			ui.Text(locales.QaRecent()).Style(section)
		})
		// The list and the note take turns: the list alone grows, so the
		// note stays under the heading.
		ui.Show(found, l.rows)
		ui.Show(func() bool { return !found() }, l.note)
	})
}

// rows is the list of ciphers, with the chosen row in the accent.
func (l *Launcher) rows() {
	l.list = ui.List(l.results, func(c vault.Cipher) string { return c.ID }, l.row).
		Select(l.chosen).
		RowLabel(func(c vault.Cipher) string { return c.Name }).
		RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
		OnActivate(func(vault.Cipher) { l.open() }).Style(list)
}

// note says why no row shows: the vault is locked or closed, nothing was
// used yet, or the query found nothing.
func (l *Launcher) note() {
	ui.Text(func() string {
		if l.enabled != nil && !l.enabled() {
			return locales.QaUnlockToSearch()
		}
		if l.query.Get() == "" {
			return locales.QaNoItems()
		}
		return locales.QaNoResults()
	}).Style(empty)
}

// footer says the keys the list page takes: the copy shortcuts, what → ends
// at, and the word on the field just copied for a moment.
func (l *Launcher) footer() {
	ui.Row().Style(footer).Children(func() {
		for _, q := range quickKeys {
			// Only the shortcuts the chosen item has are named: a card
			// has no password to copy, so says nothing of Cmd+Shift+C.
			ui.Show(func() bool {
				_, _, _, ok := l.quickTarget(q.kind)
				return ok
			}, func() {
				kbd.Hint(q.mods, q.key, q.text())
			})
		}
		kbd.Hint(0, ui.KeyRight, locales.QaDetails())
		ui.Text(func() string { return l.quickNote() }).
			Style(hint, s.Grow(1), s.TextAlign(s.End), s.TextColor(theme.Success))
	})
}

// row shows a cipher with its type's tinted icon tile, its name, and the
// line under it: its username, or where it lives.
func (l *Launcher) row(c vault.Cipher, r ui.ListRow) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowSel
		}
		return row
	})).Children(func() {
		l.tile(c)
		ui.Column().Style(names).Children(func() {
			ui.Text(c.Name).Style(title)
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(func() string { return subtitle(c) }).Style(place, s.Grow(1), s.Basis(0))
				if c.IsOrg() {
					ui.Row().Style(
						s.Padding(1, 5), s.Radius(4), s.NoShrink(true),
						s.Background(theme.OrgSoft),
					).Children(func() {
						ui.Text(func() string {
							return l.vault.Get().OrganizationName(c.OrganizationID)
						}).Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(theme.Org), s.SingleLine(true))
					})
				}
				if l.AccountBadge != nil {
					if badge := l.AccountBadge(c.ID); badge != "" {
						ui.Text(badge).Style(s.FontSize(10.5), s.TextColor(glassMuted), s.SingleLine(true), s.NoShrink(true))
					}
				}
			})
		})
	})
}

// tile draws the cipher's website logo (when enabled and cached), monogram, or
// tinted type tile, matching the main window's list.
func (l *Launcher) tile(c vault.Cipher) {
	l.cipherTile(c, 30, 8, 15, 12.5)
}

func (l *Launcher) cipherTile(c vault.Cipher, size, radius, iconSz, fontSz float32) {
	if c.Type != vault.TypeLogin || l.WebsiteIcon == nil {
		theme.CipherTile(c, size, radius, iconSz, fontSz, false)
		return
	}
	lookup := func() ui.ImageSource {
		if l.WebsiteIconRev != nil {
			l.WebsiteIconRev.Get()
		}
		return l.WebsiteIcon(c)
	}
	ui.Show(func() bool {
		return lookup() != nil
	}, func() {
		theme.CipherTileWithIconFunc(c, lookup, size, radius, iconSz, fontSz, false)
	}, func() {
		theme.CipherTile(c, size, radius, iconSz, fontSz, false)
	})
}

// subtitle is the line under the item's name: its username for a login,
// its holder for a card, its company for an identity, its type otherwise.
func subtitle(c vault.Cipher) string {
	return c.Subtitle()
}
