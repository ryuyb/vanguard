package app

import (
	"fmt"
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var sendTypeFilters = []vault.SendTypeFilter{
	vault.SendFilterAll,
	vault.SendFilterText,
	vault.SendFilterFile,
}

var sendSortOptions = []vault.SendSortBy{
	vault.SendSortDefault,
	vault.SendSortExpiresAsc,
	vault.SendSortUpdatedDesc,
	vault.SendSortNameAsc,
	vault.SendSortNameDesc,
}

func sendTypeFilterLabel(f vault.SendTypeFilter) string {
	switch f {
	case vault.SendFilterText:
		return locales.SendTypeText()
	case vault.SendFilterFile:
		return locales.SendTypeFiles()
	}
	return locales.SendTypeAllFull()
}

func sendTypeFilterShortLabel(f vault.SendTypeFilter) string {
	switch f {
	case vault.SendFilterText:
		return locales.SendTypeText()
	case vault.SendFilterFile:
		return locales.SendTypeFiles()
	}
	return locales.SendTypeAll()
}

func sendTypeFilterIcon(f vault.SendTypeFilter) *ui.SVG {
	switch f {
	case vault.SendFilterText:
		return theme.NoteIcon
	case vault.SendFilterFile:
		return paperclipSVG
	}
	return sendSVG
}

func sendSortLabel(by vault.SendSortBy) string {
	switch by {
	case vault.SendSortExpiresAsc:
		return locales.SendSortExpiresAsc()
	case vault.SendSortUpdatedDesc:
		return locales.SendSortUpdatedDesc()
	case vault.SendSortNameAsc:
		return locales.SortNameAsc()
	case vault.SendSortNameDesc:
		return locales.SortNameDesc()
	}
	return locales.SendSortDefault()
}

// railSendEntry is the pinned Send navigation row in the sidebar's bottom
// utility zone, directly above Trash (Proposal A).
func (a *app) railSendEntry() {
	chosen := a.inSendScope
	count := func() int {
		return a.vault.Get().CountSends(vault.SendFilter{
			Type:   vault.SendFilterAll,
			Status: vault.SendStatusAll,
		})
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).Role(ui.RoleButton).Label(locales.RailSend()).Focusable().OnClick(a.selectSendScope).Children(func() {
		ui.Icon(sendSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(locales.RailSend()).Style(s.Dynamic(func() s.Attr {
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

// sendListPane is Column 2 when viewing Send: compact toolbar (search + sort +
// type dropdown), lightweight status filter pills, and the matching Send list.
func (a *app) sendListPane() {
	ui.Column().Style(column).Children(func() {
		ui.Row().Style(listToolbar).Children(func() {
			a.sendSearchControl()
			a.sendSortDropdown()
			a.sendTypeDropdown()
		})
		a.sendStatusStrip()
		a.sendList()
	})
}

func (a *app) sendSearchControl() {
	expanded := func() bool {
		return a.sendSearchOpen.Get() || a.sendQuery.Get() != ""
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return !expanded() }, func() {
			ui.Box().Style(listSearchBtn).
				Role(ui.RoleButton).
				Label(locales.SendFilterLabel()).
				Tooltip(locales.SendFilterLabel()).
				Focusable().
				OnClick(func() { a.sendSearchOpen.Set(true) }).
				Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13))
				})
		})
		ui.Show(expanded, func() {
			ui.Box().Style(listSearchWrap).Children(func() {
				ui.TextInput(a.sendQuery).
					Placeholder(locales.SendFilterPlaceholder()).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							a.sendQuery.Set("")
							a.sendSearchOpen.Set(false)
							return true
						}
						return false
					}).
					Label(locales.SendFilterLabel()).
					AutoFocus().
					OnFocus(func(focused bool) {
						if !focused && a.sendQuery.Peek() == "" {
							a.sendSearchOpen.Set(false)
						}
					}).
					Style(listSearchField)
				ui.Box().Style(s.Position(s.Absolute), s.Left(9), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
				})
				ui.Box().Style(listSearchClose).
					Role(ui.RoleButton).
					Label(locales.ListCloseFilter()).
					Tooltip(locales.ListCloseFilter()).
					Focusable().
					OnClick(func() {
						a.sendQuery.Set("")
						a.sendSearchOpen.Set(false)
					}).Children(func() {
					ui.Icon(closeSVG).Style(s.Width(11), s.Height(11))
				})
			})
		})
	})
}

func (a *app) sendSortDropdown() {
	trigger := ui.Box().Style(s.Dynamic(func() s.Attr {
		if a.sendSortBy.Get() != vault.SendSortDefault {
			return s.Of(listSearchBtn, s.Background(cAccentSoft), s.TextColor(cAccent))
		}
		return listSearchBtn
	})).
		Role(ui.RoleButton).
		Label(locales.ListSortLabel()).
		Tooltip(locales.ListSortLabel()).
		Focusable().
		OnClick(func() { a.sendSortMenuOpen.Set(!a.sendSortMenuOpen.Peek()) }).
		Children(func() {
			ui.Icon(sortSVG).Style(s.Width(13), s.Height(13))
		})
	ui.Popover(trigger, a.sendSortMenuOpen, func(panel ui.Element) {
		panel.Style(catPanel, s.MinWidth(176))
		ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
			for _, opt := range sendSortOptions {
				chosen := func() bool { return a.sendSortBy.Get() == opt }
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if chosen() {
						return catItemOn
					}
					return catItem
				})).Role(ui.RoleButton).Label(sendSortLabel(opt)).Focusable().OnClick(func() {
					a.sendSortBy.Set(opt)
					a.sendSortMenuOpen.Set(false)
				}).Children(func() {
					ui.Text(sendSortLabel(opt)).Style(s.Grow(1), s.SingleLine(true))
				})
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

func (a *app) sendTypeDropdown() {
	trigger := ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.sendTypeFilter.Get() != vault.SendFilterAll {
			return catTriggerOn
		}
		return catTrigger
	})).
		Role(ui.RoleButton).
		Label(locales.ListFilterByCategory()).
		Tooltip(locales.ListFilterByCategory()).
		Focusable().
		OnClick(func() { a.sendTypeMenuOpen.Set(!a.sendTypeMenuOpen.Peek()) }).
		Children(func() {
			ui.Icon(func() *ui.SVG { return sendTypeFilterIcon(a.sendTypeFilter.Get()) }).
				Style(s.Width(13), s.Height(13), s.NoShrink(true))
			ui.Text(func() string { return sendTypeFilterShortLabel(a.sendTypeFilter.Get()) }).Style(catTriggerLabel)
			ui.Icon(chevronSVG).Style(
				s.Width(10), s.Height(10), s.NoShrink(true),
				s.Rotate(func() float32 {
					if a.sendTypeMenuOpen.Get() {
						return 180
					}
					return 0
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
			)
		})
	ui.Popover(trigger, a.sendTypeMenuOpen, func(panel ui.Element) {
		panel.Style(catPanel)
		ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
			for _, tf := range sendTypeFilters {
				chosen := func() bool { return a.sendTypeFilter.Get() == tf }
				count := func() int {
					return a.vault.Get().CountSends(vault.SendFilter{
						Type:   tf,
						Status: a.sendStatusFilter.Get(),
					})
				}
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if chosen() {
						return catItemOn
					}
					return catItem
				})).Role(ui.RoleButton).Label(sendTypeFilterLabel(tf)).Focusable().OnClick(func() {
					a.sendTypeFilter.Set(tf)
					a.selectedSend.Set("")
					a.sendTypeMenuOpen.Set(false)
				}).Children(func() {
					ui.Icon(sendTypeFilterIcon(tf)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
						if chosen() {
							return cAccent
						}
						return cTextMuted
					}))
					ui.Text(sendTypeFilterLabel(tf)).Style(s.Grow(1), s.SingleLine(true))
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
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

func (a *app) sendStatusStrip() {
	pill := func(status vault.SendStatus, label func() string) {
		on := func() bool { return a.sendStatusFilter.Get() == status }
		ui.Row().Style(s.Dynamic(func() s.Attr {
			base := s.Of(
				s.Padding(3, 8), s.Radius(99), s.NoShrink(true),
				s.FontSize(11), s.Cursor(s.CursorPointer), uiColorFast,
			)
			if on() {
				return s.Of(base,
					s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
					s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
					s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.05)}),
				)
			}
			return s.Of(base,
				s.BorderWidth(1), s.BorderColor(s.Transparent),
				s.TextColor(cTextMuted), s.FontWeight(s.Medium),
				s.Hover(s.TextColor(cTextPrimary)),
			)
		})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
			a.sendStatusFilter.Set(status)
		}).Children(func() {
			ui.Text(label).Style(s.SingleLine(true))
		})
	}

	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Wrap(true),
		s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
		s.Background(cDetailBg), s.NoShrink(true),
	).Children(func() {
		pill(vault.SendStatusAll, func() string {
			return locales.SendStatusAll(a.vault.Get().CountSends(vault.SendFilter{
				Type: a.sendTypeFilter.Get(), Status: vault.SendStatusAll,
			}))
		})
		pill(vault.SendStatusActive, func() string {
			return locales.SendStatusActive(a.vault.Get().CountSends(vault.SendFilter{
				Type: a.sendTypeFilter.Get(), Status: vault.SendStatusActive,
			}))
		})
		pill(vault.SendStatusInactive, func() string {
			return locales.SendStatusInactive(a.vault.Get().CountSends(vault.SendFilter{
				Type: a.sendTypeFilter.Get(), Status: vault.SendStatusInactive,
			}))
		})
	})
}

func (a *app) sendList() {
	ui.Box().Style(listBox).Children(func() {
		found := func() bool { return len(a.shownSends.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shownSends, func(item vault.Send) string { return item.ID }, a.sendRow).
				Select(a.selectedSend).
				MenuKeepsSelection().
				RowLabel(func(item vault.Send) string { return item.Name }).
				RowStyle(s.Of(s.Padding(0), s.Margin(1, 0), s.Radius(8))).
				SelectionColor(s.Transparent).
				OnActivate(func(item vault.Send) {
					a.openEditSend(item)
				}).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(sendSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
				ui.Text(locales.SendNoMatches()).Style(mutedText)
			})
		})
	})
}

func sendTile(item vault.Send, size, radius, iconSz float32) {
	active := item.IsActive()
	bg := cAccentSoft
	fg := cAccent
	icon := theme.NoteIcon
	if item.Type == vault.SendTypeFile {
		bg = cTealSoft
		fg = cTeal
		icon = paperclipSVG
	}
	if !active {
		bg = cInputBg
		fg = cTextMuted
	}
	ui.Box().Style(
		s.Width(size), s.Height(size), s.Radius(radius), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Background(bg),
	).Children(func() {
		ui.Icon(icon).Style(s.Width(iconSz), s.Height(iconSz), s.TextColor(fg))
	})
}

func (a *app) sendRow(item vault.Send, r ui.ListRow) {
	active := item.IsActive()
	ui.Row().Group().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowBase
	})).ContextMenu(func(m *ui.Menu) {
		a.sendContextMenu(item, m)
	}).Children(func() {
		sendTile(item, 32, 8, 15)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				nameStyle := rowName
				if !active {
					nameStyle = s.Of(rowName, s.TextColor(cTextSecondary))
				}
				ui.Text(item.Name).Style(nameStyle, s.Grow(1), s.Basis(0))
				if item.HasPassword {
					ui.Icon(lockSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true)).Tooltip(locales.SendPasswordProtected())
				}
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
				if item.Disabled {
					ui.Row().Style(s.Padding(1, 5), s.Radius(4), s.Background(cWarningSoft), s.NoShrink(true)).Children(func() {
						ui.Text(locales.SendBadgeDisabled()).Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(cWarning), s.SingleLine(true))
					})
				} else if item.IsExpired() {
					ui.Row().Style(s.Padding(1, 5), s.Radius(4), s.Background(cInputBg), s.NoShrink(true)).Children(func() {
						ui.Text(locales.SendBadgeExpired()).Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(cTextMuted), s.SingleLine(true))
					})
				}
				ui.Text(formatSendSubtitle(item)).Style(rowSub, s.Grow(1), s.Basis(0))
			})
		})
		if active {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if r.Selected() {
					return s.Of(rowStar, s.TextColor(cAccent))
				}
				return s.Of(rowStarIdle, s.TextColor(cAccent))
			})).Tooltip(locales.SendCopyLinkTooltip()).Label(locales.SendCopyLinkTooltip()).Role(ui.RoleButton).Focusable().
				OnClick(func() { a.copySendLink(item) }).Children(func() {
				ui.Icon(linkSVG).Style(s.Width(12), s.Height(12))
			})
		}
	})
}

func (a *app) sendContextMenu(item vault.Send, m *ui.Menu) {
	if link := a.sendShareURL(item); link != "" {
		m.Item(locales.SendCopyLink()).OnClick(func() { a.copySendLink(item) })
		m.Item(locales.SendOpenInBrowser()).OnClick(func() { openURL(link) })
		m.Separator()
	}
	m.Item(locales.DetailEdit()).OnClick(func() { a.openEditSend(item) })
	if !item.IsExpired() {
		if item.Disabled {
			m.Item(locales.SendEnable()).OnClick(func() { a.toggleSendDisabled(item) })
		} else {
			m.Item(locales.SendDisable()).OnClick(func() { a.toggleSendDisabled(item) })
		}
	}
	if item.HasPassword {
		m.Item(locales.SendRemovePassword()).OnClick(func() { a.removeSendPassword(item) })
	}
	m.Separator()
	m.Item(locales.CommonDelete()).Danger().OnClick(func() { a.confirmDeleteSend(item) })
}

// sendDetailPane is Column 3 when viewing Send: empty state or the chosen Send.
func (a *app) sendDetailPane() {
	chosen := func() []vault.Send {
		if item := a.chosenSend.Get(); item.ID != "" {
			return []vault.Send{item}
		}
		return nil
	}
	ui.Box().Style(detail).Children(func() {
		ui.Show(func() bool { return a.chosenSend.Get().ID == "" }, func() {
			isEmpty := func() bool { return len(a.vault.Get().Sends) == 0 }
			ui.Column().Style(emptyState).Children(func() {
				ui.Box().Style(emptyTile).Children(func() {
					ui.Icon(sendSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
				})
				ui.Text(func() string {
					if isEmpty() {
						return locales.SendEmptyTitle()
					}
					return locales.SendChooseTitle()
				}).Style(emptyTitle)
				ui.Text(func() string {
					if isEmpty() {
						return locales.SendEmptyHint()
					}
					return locales.SendChooseHint()
				}).Style(mutedText)
				ui.Show(isEmpty, func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingTop(6)).Children(func() {
						ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.TopNewSend()).Focusable().
							OnClick(a.openNewSend).
							Children(func() { ui.Text(locales.TopNewSend()) })
					})
				})
			})
		})
		ui.For(chosen, func(item vault.Send) string { return item.ID }, a.sendDetailView)
	})
}

func (a *app) sendDetailView(item vault.Send) {
	ui.Column().Style(detailEnter).Children(func() {
		a.sendHero(item)
		if item.Disabled {
			a.sendDisabledBanner(item)
		} else if item.IsExpired() {
			a.sendExpiredBanner(item)
		}
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(contentCol).Children(func() {
					a.sendShareLinkCard(item)
					a.sendContentCard(item)
					a.sendLifecycleCard(item)
					if item.Notes != "" {
						a.sendNotesCard(item)
					}
				})
			})
		})
		a.sendMetaBar(item)
	})
}

func (a *app) sendHero(item vault.Send) {
	active := item.IsActive()
	ui.Row().Style(hero).Children(func() {
		sendTile(item, 50, 13, 22)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(4), s.MinWidth(0)).Children(func() {
			ui.Text(item.Name).Style(heroTitle)
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.MinWidth(0)).Children(func() {
				a.sendStatusBadge(item)
				ui.Text(formatSendHeroSub(item)).Style(heroSub, s.Grow(1), s.Basis(0))
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
			if active && a.sendShareURL(item) != "" {
				ui.Row().Style(topNewButton, s.Height(30), s.Radius(8), s.Padding(0, 12)).
					Role(ui.RoleButton).Label(locales.SendCopyLink()).Tooltip(locales.SendCopyLinkTooltip()).Focusable().
					OnClick(func() { a.copySendLink(item) }).Children(func() {
					ui.Icon(linkSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccentText), s.NoShrink(true))
					ui.Text(locales.SendCopyLink()).Style(topNewLabel)
				})
			}
			ui.Row().Style(heroButton).Tooltip(locales.DetailEdit()).Label(locales.DetailEdit()).Role(ui.RoleButton).Focusable().
				OnClick(func() { a.openEditSend(item) }).Children(func() {
				ui.Icon(editSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
				ui.Text(locales.DetailEdit())
			})
			if !item.IsExpired() {
				tip := locales.SendDisable()
				icon := pauseSVG
				if item.Disabled {
					tip = locales.SendEnable()
					icon = playSVG
				}
				ui.Box().Style(heroIconButton).Tooltip(tip).Label(tip).Role(ui.RoleButton).Focusable().
					OnClick(func() { a.toggleSendDisabled(item) }).Children(func() {
					ui.Icon(icon).Style(s.Width(13), s.Height(13))
				})
			}
			ui.Box().Style(heroIconButton, s.NoShrink(true)).Tooltip(locales.DetailMoreActions()).Label(locales.DetailMoreActions()).
				Role(ui.RoleButton).Focusable().
				PopoverMenuButton(func(m *ui.Menu) {
					a.sendContextMenu(item, m)
				}, ui.PopoverMenuButtonOptions{
					Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
				}).Children(func() {
				ui.Icon(moreSVG).Style(s.Width(14), s.Height(14))
			})
		})
	})
}

func (a *app) sendStatusBadge(item vault.Send) {
	switch {
	case item.Disabled:
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(2, 8), s.Radius(99), s.Background(cWarningSoft),
		).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(cWarning))
			ui.Text(locales.SendBadgeDisabled()).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cWarning))
		})
	case item.IsExpired():
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(2, 8), s.Radius(99), s.Background(cInputBg), s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		).Children(func() {
			ui.Text(locales.SendBadgeExpired()).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
		})
	default:
		ui.Row().Style(strengthPill).Children(func() {
			ui.Box().Style(strengthDot)
			ui.Text(locales.SendBadgeActive()).Style(strengthText)
		})
	}
}

func (a *app) sendDisabledBanner(item vault.Send) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(9, 12), s.Radius(10),
		s.Background(cWarningSoft), s.BorderWidth(1), s.BorderColor(cWarning.Alpha(0.28)),
		s.Margin(0, 28, 12, 28),
	).Children(func() {
		ui.Text(locales.SendDisabledBanner()).Style(
			s.FontSize(12), s.TextColor(cTextPrimary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
		)
		ui.Row().Style(heroButton, s.Height(26), s.Padding(0, 10), s.Radius(7), s.NoShrink(true)).
			Role(ui.RoleButton).Label(locales.SendEnable()).Focusable().
			OnClick(func() { a.toggleSendDisabled(item) }).Children(func() {
			ui.Text(locales.SendEnable()).Style(s.FontSize(11.5), s.FontWeight(s.Semibold))
		})
	})
}

func (a *app) sendExpiredBanner(item vault.Send) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(9, 12), s.Radius(10),
		s.Background(cInputBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Margin(0, 28, 12, 28),
	).Children(func() {
		ui.Text(locales.SendExpiredBanner(stamp(item.DeletionDate))).Style(
			s.FontSize(12), s.TextColor(cTextSecondary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
		)
		ui.Row().Style(
			s.Padding(4, 10), s.Radius(7), s.NoShrink(true),
			s.Background(cDangerSoft), s.Hover(s.Background(cDanger.Alpha(0.18))),
			s.Cursor(s.CursorPointer), uiColorFast,
		).Role(ui.RoleButton).Label(locales.SendDeleteNow()).Focusable().
			OnClick(func() { a.confirmDeleteSend(item) }).Children(func() {
			ui.Text(locales.SendDeleteNow()).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cDanger))
		})
	})
}

func (a *app) sendShareLinkCard(item vault.Send) {
	link := a.sendShareURL(item)
	if link == "" {
		return
	}
	linkColor := cAccent
	if !item.IsActive() {
		linkColor = cTextMuted
	}
	a.card([]detailRow{{
		label: locales.SendShareLinkLabel(),
		value: func(a *app) {
			ui.Text(link).Style(fieldMono, s.FontSize(13), s.TextColor(linkColor), s.SingleLine(true))
		},
		primary: &rowAction{
			cue:   locales.DetailCopyCue(),
			label: locales.SendCopyLink(),
			do:    func() { a.copySendLink(item) },
		},
		moreSubject: locales.SendShareLinkLabel(),
		more: []rowMenuAction{
			staticMenuAction(locales.SendOpenInBrowser(), func() { openURL(link) }),
		},
	}})
}

func (a *app) sendContentCard(item vault.Send) {
	if item.Type == vault.SendTypeFile {
		a.sendFileContentCard(item)
		return
	}
	if item.Text == nil {
		return
	}
	textBody := item.Text.Text
	hiddenByDefault := item.Text.Hidden
	var shown *ui.Signal[bool]
	if hiddenByDefault {
		shown = a.reveal("sendtext:" + item.ID)
	}

	row := detailRow{
		label: locales.SendTextLabel(),
		value: func(a *app) {
			ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
				if hiddenByDefault {
					ui.Row().Style(
						s.AlignSelf(s.Start), s.Padding(1, 6), s.Radius(5),
						s.Background(cInputBg),
					).Children(func() {
						ui.Text(locales.SendTextHiddenTag()).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
					})
				}
				ui.Text(func() string {
					if !hiddenByDefault || shown.Get() {
						return textBody
					}
					return "••••••••••••••••••••••••••••"
				}).Style(fieldMono, s.FontSize(13), s.LineHeight(1.5), s.Wrap(true))
			})
		},
		primary: &rowAction{
			cue:   locales.DetailCopyCue(),
			label: locales.SendCopyText(),
			do:    func() { a.copySecretText(textBody) },
		},
	}
	if hiddenByDefault {
		row.moreSubject = locales.SendTextLabel()
		row.more = []rowMenuAction{{
			label: func() string {
				if shown.Peek() {
					return locales.SendHideText()
				}
				return locales.SendShowText()
			},
			do: func() { shown.Set(!shown.Peek()) },
		}}
	}
	a.card([]detailRow{row})
}

func (a *app) sendFileContentCard(item vault.Send) {
	if item.File == nil {
		return
	}
	ui.Row().Style(fieldCard, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(13, 16)).Children(func() {
		ui.Box().Style(
			s.Width(40), s.Height(40), s.Radius(10), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), s.Background(cTealSoft),
		).Children(func() {
			ui.Icon(paperclipSVG).Style(s.Width(18), s.Height(18), s.TextColor(cTeal))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2), s.MinWidth(0)).Children(func() {
			ui.Text(locales.SendFileLabel()).Style(fieldLabel)
			ui.Text(item.File.FileName).Style(fieldValueSm, s.SingleLine(true))
			ui.Text(locales.SendFileEncryptedMeta(sendFileSizeLabel(item.File))).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
		})
		if item.IsActive() {
			ui.Row().Style(heroButton, s.NoShrink(true)).Role(ui.RoleButton).Label(locales.SendFileDownload()).Focusable().
				OnClick(func() { a.downloadSendFile(item) }).Children(func() {
				ui.Icon(importSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
				ui.Text(locales.SendFileDownload())
			})
		}
	})
}

func (a *app) sendLifecycleCard(item vault.Send) {
	ui.Column().Style(fieldCard).Children(func() {
		// Row 1: Access count | Security
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Stretch)).Children(func() {
			// Top-left: Access count (+ sleek progress bar when capped)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(12, 16), s.Gap(5), s.BorderWidth(0, 1, 0, 0), s.BorderColor(cDivider)).Children(func() {
				ui.Text(locales.SendAccessCountLabel()).Style(fieldLabel)
				if item.MaxAccessCount != nil && *item.MaxAccessCount > 0 {
					maxC := *item.MaxAccessCount
					pct := min(100, (item.AccessCount*100)/maxC)
					barColor := cAccent
					if item.AccessCount >= maxC {
						barColor = cDanger
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Text(locales.SendViewsOfMax(item.AccessCount, maxC)).Style(fieldValueSm, s.NoShrink(true))
						ui.Box().Style(s.Grow(1), s.Basis(0), s.MaxWidth(130), s.Height(5), s.Radius(99), s.Background(cInputBg), s.Overflow(s.Clip)).Children(func() {
							ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(float32(pct))), s.Radius(99), s.Background(barColor))
						})
					})
				} else {
					ui.Text(locales.SendViewsUnlimited(item.AccessCount)).Style(fieldValueSm)
				}
			})

			// Top-right: Security badges
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(12, 16), s.Gap(6)).Children(func() {
				ui.Text(locales.SendSecurityLabel()).Style(fieldLabel)
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					if item.HasPassword {
						ui.Row().Style(
							s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
							s.Padding(2, 8), s.Radius(6), s.Background(cAccentSoft),
						).Children(func() {
							ui.Icon(lockSVG).Style(s.Width(11), s.Height(11), s.TextColor(cAccent), s.NoShrink(true))
							ui.Text(locales.SendPasswordProtected()).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cAccent))
						})
						ui.Text(locales.SendRemovePasswordShort()).Style(
							s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextMuted),
							s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(cHoverBg), s.TextColor(cDanger)),
							s.Cursor(s.CursorPointer), uiColorFast,
						).Role(ui.RoleButton).Label(locales.SendRemovePassword()).Focusable().OnClick(func() {
							a.removeSendPassword(item)
						})
					} else {
						ui.Row().Style(s.Padding(2, 8), s.Radius(6), s.Background(cInputBg)).Children(func() {
							ui.Text(locales.SendNoPassword()).Style(s.FontSize(11), s.TextColor(cTextMuted))
						})
					}
					if item.HideEmail {
						ui.Row().Style(s.Padding(2, 8), s.Radius(6), s.Background(cInputBg)).Children(func() {
							ui.Text(locales.SendEmailHidden()).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
						})
					}
				})
			})
		})

		// Row 2: Expiration date | Deletion date
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Stretch), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(11, 16), s.Gap(3), s.BorderWidth(0, 1, 0, 0), s.BorderColor(cDivider)).Children(func() {
				ui.Text(locales.SendExpirationLabel()).Style(fieldLabel)
				expVal := locales.SendExpirationSameAsDeletion()
				if item.ExpirationDate != nil && !item.ExpirationDate.IsZero() {
					expVal = formatSendDateTime(*item.ExpirationDate)
				}
				ui.Text(expVal).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(11, 16), s.Gap(3)).Children(func() {
				ui.Text(locales.SendDeletionLabel()).Style(fieldLabel)
				ui.Text(formatSendDateTime(item.DeletionDate)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
			})
		})
	})
}

func (a *app) sendNotesCard(item vault.Send) {
	ui.Column().Style(fieldCard, s.Padding(12, 16), s.Gap(5)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.SendNotesLabel()).Style(fieldLabel)
			ui.Text(locales.SendNotesOnlyYou()).Style(s.FontSize(10.5), s.TextColor(cTextMuted))
		})
		ui.Text(item.Notes).Style(fieldWrap, s.Wrap(true))
	})
}

func (a *app) sendMetaBar(item vault.Send) {
	ui.Row().Style(metaBar).Children(func() {
		ui.Text(locales.SendMetaUpdated(stamp(item.RevisionDate))).Style(metaText)
		if item.AccessID != "" {
			ui.Text(locales.SendMetaAccessID(item.AccessID)).Style(metaText, s.Font("SF Mono"))
		}
	})
}
