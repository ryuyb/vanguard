package app

import (
	"vanguard/internal/kbd"
	"vanguard/internal/keys"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// globalField is the search over the whole vault, whatever the filter is.
// Typing in it narrows every cipher, and the results show in a panel under
// the field: ↑ and ↓ move through them, Enter chooses the one they are on,
// and a click chooses any. It sits centered on the bar with a measure of
// its own, rather than spanning it.
func (a *app) globalField() {
	anchor := ui.Box().Style(s.Width(s.Fill), s.MaxWidth(440), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return !a.globalOpen.Get() }, func() {
			ui.Row().Style(globalSearch).OnClick(func() { a.globalOpen.Set(true) }).Children(func() {
				ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.SearchAllItems()).Style(globalHint)
				kbd.Key(keys.Keys("CmdOrCtrl+K"))
			})
		})
		ui.Show(a.globalOpen.Get, func() {
			ui.TextInput(a.globalQuery).
				Placeholder(locales.SearchAllItems()).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEscape:
						a.closeGlobal()
						return true
					case ui.KeyDown:
						a.moveGlobal(1)
						return true
					case ui.KeyUp:
						a.moveGlobal(-1)
						return true
					case ui.KeyEnter:
						if item := a.globalChosenItem(); item.Cipher.ID != "" {
							a.chooseGlobalItem(item)
						}
						return true
					}
					return false
				}).
				Label(locales.SearchAllItems()).
				AutoFocus().
				Style(globalFieldOpen).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(10), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
				})
			})
		})
	})
	ui.Watch(a.globalOpen.Get, func(on, _ bool) {
		if !on {
			a.globalQuery.Set("")
			a.globalCursor.Set(0)
		}
	})
	ui.Watch(func() int { return len(a.globalResults.Get()) }, func(n, _ int) {
		if cur := a.globalCursor.Peek(); cur >= n {
			a.globalCursor.Set(max(n-1, 0))
		}
	})
	ui.Popover(anchor, a.globalOpen, a.globalPanel, ui.Placement{
		Side:       ui.SideBottom,
		Align:      s.Start,
		Offset:     6,
		MatchWidth: true,
	})
}

// globalPanel is the panel under the search field: when multiple accounts are
// signed in it shows account filter chips, a Combined / By-account toggle,
// cross-account results with subtle provenance labels, and a locked-account
// notice footer.
func (a *app) globalPanel(panel ui.Element) {
	panel.Style(s.Padding(5), s.Width(s.Fill), globalPanelAnim)

	// Account filter bar (shown only when > 1 account is signed in).
	ui.Show(a.hasMultipleAccounts, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Wrap(true),
			s.Padding(4, 8, 6, 8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
		).Children(func() {
			allOn := func() bool { return a.globalAccountFilter.Len() == 0 }
			ui.Row().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
					s.Padding(2, 7), s.Radius(6), s.FontSize(11), uiColorFast)
				if allOn() {
					return s.Of(base, s.Background(cRailActiveBg), s.TextColor(cTextPrimary), s.FontWeight(s.Semibold))
				}
				return s.Of(base, s.TextColor(cTextMuted), s.Hover(s.Background(cHoverBg)))
			})).Role(ui.RoleButton).Label(locales.AccountSearchAllUnlocked()).Focusable().
				OnClick(func() {
					a.globalAccountFilter.Clear()
					a.globalCursor.Set(0)
				}).Children(func() {
				ui.Text(locales.AccountSearchAllUnlocked())
			})

			ui.For(func() []*accountSlot {
				a.accountsRev.Get()
				return a.slots
			}, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
				slotID := sl.ID
				chipOn := func() bool { return a.globalAccountFilter.Has(slotID) }
				ui.Row().Style(s.Dynamic(func() s.Attr {
					base := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
						s.Padding(2, 7), s.Radius(6), s.FontSize(11), uiColorFast)
					if chipOn() {
						return s.Of(base, s.Background(cRailActiveBg), s.TextColor(cTextPrimary), s.FontWeight(s.Semibold))
					}
					return s.Of(base, s.TextColor(cTextSecondary), s.Hover(s.Background(cHoverBg)))
				})).Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
					OnClick(func() {
						if sl.Locked.Peek() {
							a.closeGlobal()
							a.switchAccount(slotID)
							return
						}
						a.globalAccountFilter.Toggle(slotID)
						a.globalCursor.Set(0)
					}).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()), s.NoShrink(true))
					ui.Text(sl.displayLabel()).Style(s.SingleLine(true))
					ui.Show(sl.Locked.Get, func() {
						ui.Icon(lockSVG).Style(s.Width(10), s.Height(10), s.TextColor(cTextMuted), s.NoShrink(true))
					})
				})
			})
		})
	})

	ui.Show(func() bool { return a.globalQuery.Get() == "" }, func() {
		ui.Text(locales.SearchPrompt()).Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && len(a.globalItems.Get()) == 0 && len(a.globalSendResults()) == 0
	}, func() {
		ui.Text(locales.SearchNoMatches()).Style(globalEmpty)
	})
	ui.Show(func() bool {
		return a.globalQuery.Get() != "" && (len(a.globalItems.Get()) > 0 || len(a.globalSendResults()) > 0)
	}, func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(4, 10, 4, 10)).Children(func() {
			ui.Show(func() bool { return len(a.globalItems.Get()) > 1 }, func() {
				ui.Text(locales.SearchKeyHint()).Style(s.FontSize(10.5), s.TextColor(cTextMuted))
			})
			ui.Show(a.hasMultipleAccounts, func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.Padding(2), s.Radius(6), s.Background(cInputBg)).Children(func() {
					toggleBtn := func(label string, grouped bool) {
						on := func() bool { return a.globalGrouped.Get() == grouped }
						ui.Row().Style(s.Dynamic(func() s.Attr {
							base := s.Of(s.Padding(2, 6), s.Radius(5), s.FontSize(10.5))
							if on() {
								return s.Of(base, s.Background(cCardBg), s.TextColor(cTextPrimary), s.FontWeight(s.Semibold))
							}
							return s.Of(base, s.TextColor(cTextMuted))
						})).Role(ui.RoleButton).Label(label).Focusable().
							OnClick(func() { a.globalGrouped.Set(grouped) }).Children(func() {
							ui.Text(label)
						})
					}
					toggleBtn(locales.AccountSearchCombined(), false)
					toggleBtn(locales.AccountSearchGrouped(), true)
				})
			})
		})

		ui.Show(func() bool { return !a.hasMultipleAccounts() || !a.globalGrouped.Get() }, func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.For(a.globalItems, func(it globalSearchItem) string { return it.Key() }, func(it globalSearchItem) {
					a.globalResultRow(it, true)
				})
			})
		})

		ui.Show(func() bool { return a.hasMultipleAccounts() && a.globalGrouped.Get() }, func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.For(func() []*accountSlot {
					items := a.globalItems.Get()
					seen := map[string]bool{}
					var groups []*accountSlot
					for _, it := range items {
						if !seen[it.AccountID] {
							seen[it.AccountID] = true
							if sl := a.slotByID(it.AccountID); sl != nil {
								groups = append(groups, sl)
							}
						}
					}
					return groups
				}, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
					slotID := sl.ID
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Padding(4, 10, 2, 10)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()), s.NoShrink(true))
							ui.Text(sl.displayLabel()+" · "+sl.host()).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(cTextMuted), s.SingleLine(true))
						})
						ui.For(func() []globalSearchItem {
							var sub []globalSearchItem
							for _, it := range a.globalItems.Get() {
								if it.AccountID == slotID {
									sub = append(sub, it)
								}
							}
							return sub
						}, func(it globalSearchItem) string { return it.Key() }, func(it globalSearchItem) {
							a.globalResultRow(it, false)
						})
					})
				})
			})
		})

		ui.Show(func() bool { return len(a.globalSendResults()) > 0 }, func() {
			ui.Text(locales.SearchSectionSends()).Style(globalHintLine, s.FontWeight(s.Semibold), s.PaddingTop(8))
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.For(a.globalSendResults, func(item vault.Send) string { return item.ID }, func(item vault.Send) {
					ui.Row().Style(globalResult).Role(ui.RoleButton).Label(item.Name).Focusable().
						OnClick(func() {
							a.showSend(item)
							a.closeGlobal()
						}).Children(func() {
						sendTile(item, 26, 7, 13)
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
							ui.Text(item.Name).Style(globalResultName)
							ui.Text(formatSendHeroSub(item)).Style(globalResultSub)
						})
					})
				})
			})
		})
	})

	// Locked accounts notice at bottom of search panel.
	ui.Show(func() bool { return len(a.lockedSlots()) > 0 }, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8),
			s.MarginTop(4), s.Padding(6, 10), s.Radius(7), s.Background(cDetailBg),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Grow(1), s.Basis(0)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(func() string {
					return locales.AccountSearchLockedNotice(len(a.lockedSlots()))
				}).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
			})
			ui.Link(locales.AuthUnlockButton(), "").OnClick(func() {
				if locked := a.lockedSlotsPeek(); len(locked) > 0 {
					a.closeGlobal()
					a.switchAccount(locked[0].ID)
				}
			}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent), s.NoShrink(true))
		})
	})
}

func (a *app) globalResultRow(it globalSearchItem, showBadge bool) {
	c := it.Cipher
	key := it.Key()
	cursor := func() int {
		cur := a.globalCursor.Get()
		if n := len(a.globalItems.Get()); cur >= n {
			return max(n-1, 0)
		}
		return cur
	}
	idx := func() int {
		for i, r := range a.globalItems.Get() {
			if r.Key() == key {
				return i
			}
		}
		return -1
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if idx() == cursor() {
			return globalResultOn
		}
		return globalResult
	})).Role(ui.RoleButton).Label(cipherDisplayName(c)).Focusable().
		OnClick(func() { a.chooseGlobalItem(it) }).Children(func() {
		a.cipherTile(c, 26, 7, 13, 11.5, false)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(cipherDisplayName(c)).Style(globalResultName)
			ui.Text(func() string {
				v := a.displayVault()
				if sl := a.slotByID(it.AccountID); sl != nil {
					v = sl.Vault.Get()
				}
				base := describeCipher(c, v)
				if c.IsOrg() {
					if org := v.OrganizationName(c.OrganizationID); org != "" {
						return org + " · " + base
					}
				}
				return base
			}).Style(globalResultSub)
		})
		if showBadge && it.AccountID != "" {
			ui.Show(a.hasMultipleAccounts, func() {
				if sl := a.slotByID(it.AccountID); sl != nil {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()))
						ui.Text(sl.displayLabel()).Style(s.FontSize(10.5), s.TextColor(cTextMuted), s.SingleLine(true))
					})
				}
			})
		}
	})
}

func (a *app) globalSendResults() []vault.Send {
	q := a.globalQuery.Get()
	if q == "" {
		return nil
	}
	return a.mergedUnlockedVaultTracked().SearchSends(q)
}

// closeGlobal closes the global search, clearing the query.
func (a *app) closeGlobal() {
	a.globalOpen.Set(false)
}

// moveGlobal moves the choice through the results by delta, wrapping.
func (a *app) moveGlobal(delta int) {
	n := len(a.globalItems.Peek())
	if n == 0 {
		return
	}
	cur := a.globalCursor.Peek()
	if cur >= n {
		cur = n - 1
	}
	a.globalCursor.Set((cur + delta + n) % n)
}

// globalChosenItem is the cross-account item under the cursor.
func (a *app) globalChosenItem() globalSearchItem {
	res := a.globalItems.Peek()
	if len(res) == 0 {
		return globalSearchItem{}
	}
	cur := a.globalCursor.Peek()
	if cur >= len(res) {
		cur = len(res) - 1
	}
	return res[cur]
}

// globalChosen is the cipher the cursor is on, or the zero cipher when
// there are no results.
func (a *app) globalChosen() vault.Cipher {
	return a.globalChosenItem().Cipher
}

// chooseGlobalItem opens an item from cross-account search, switching accounts
// cleanly when the user is focused on a different single account.
func (a *app) chooseGlobalItem(it globalSearchItem) {
	a.leaveWatchtower()
	if it.AccountID != "" && !a.isMergedViewPeek() && a.activeAccountID.Peek() != it.AccountID {
		a.switchAccount(it.AccountID)
	}
	a.selectedAccount.Set(it.AccountID)
	a.showNew(it.Cipher)
	a.selected.Set(it.Cipher.ID)
	a.closeGlobal()
}
