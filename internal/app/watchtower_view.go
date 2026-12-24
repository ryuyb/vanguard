package app

import (
	"fmt"
	"sort"
	"strings"

	"vanguard/internal/security"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The security watchtower's styles: a calm report column, one elevated
// category header, and rows that borrow the vault's own list styling.
var (
	wtPane    = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(cListBg))
	wtToolbar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(8, 12), s.Height(46), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	wtTitle  = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	wtSub    = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
	wtRescan = s.Of(
		s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	wtScroll = s.Of(s.Grow(1), s.Basis(0))
	wtBody   = s.Of(s.Width(s.Fill), s.Padding(14, 14, 20, 14), s.Gap(10))

	wtSummaryStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
		s.Width(s.Fill), s.Padding(12, 14), s.Radius(12),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	wtSummaryIcon = s.Of(
		s.Width(36), s.Height(36), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true),
	)
	wtSummaryTitle = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	wtSummarySub   = s.Of(s.FontSize(11.5), s.TextColor(cTextMuted), s.LineHeight(1.35), s.Wrap(true))
	wtAccountLabel = s.Of(
		s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cTextSecondary),
		s.Padding(4, 2, 0, 2),
	)
	wtSectionRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Padding(6, 4, 0, 4), s.Width(s.Fill),
	)
	wtSectionLabel = s.Of(
		s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.6),
		s.TextColor(cTextMuted),
	)
	wtSectionAside = s.Of(s.FontSize(10.5), s.TextColor(cTextMuted), s.SingleLine(true))

	wtCheckRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(9, 10), s.Width(s.Fill), s.Radius(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	wtCheckRowOn = s.Of(
		wtCheckRow,
		s.Background(cListActiveBg), s.BorderColor(cListActiveBorder),
		s.Hover(s.Background(cListActiveBg)),
	)
	wtCheckIconBox = s.Of(
		s.Width(30), s.Height(30), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	wtCheckName = s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	wtCheckSub  = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
	wtNote      = s.Of(
		s.Padding(4, 2), s.FontSize(11), s.TextColor(cTextMuted),
		s.LineHeight(1.45), s.Wrap(true),
	)

	wtDetailBody = s.Of(
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(18, 24, 26, 24), s.Gap(12),
	)
	wtDetailHeadRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12), s.Width(s.Fill),
	)
	wtDetailHeadIcon = s.Of(
		s.Width(38), s.Height(38), s.Radius(10), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	wtDetailTitle   = s.Of(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	wtDetailDesc    = s.Of(s.FontSize(12), s.TextColor(cTextMuted), s.LineHeight(1.45), s.Wrap(true))
	wtMetaRow       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill))
	wtMetaChipStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
		s.Padding(3, 8), s.Radius(99), s.Background(cInputBg),
		s.FontSize(10.5), s.TextColor(cTextSecondary), s.NoShrink(true),
	)

	wtListCard = s.Of(
		s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	wtItemRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(9, 11), s.Width(s.Fill), s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	wtItemRowFirst = s.Of(wtItemRow, s.BorderWidth(0, 0, 0, 0))
	wtItemRowRest  = s.Of(wtItemRow, s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider))

	wtGroupCard = s.Of(
		s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	wtGroupHead = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Padding(8, 11), s.Width(s.Fill), s.Background(cInputBg),
	)
	wtGroupHeadTitle = s.Of(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cTextSecondary))
	wtGroupHeadMeta  = s.Of(s.FontSize(10.5), s.TextColor(cTextMuted), s.SingleLine(true))

	wtStateCard = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12),
		s.Width(s.Fill), s.Padding(13, 14), s.Radius(12),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	wtStateTitle = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	wtStateBody  = s.Of(s.FontSize(12), s.TextColor(cTextSecondary), s.LineHeight(1.45), s.Wrap(true))
	wtStateSteps = s.Of(s.FontSize(11.5), s.TextColor(cTextSecondary), s.LineHeight(1.5), s.Wrap(true))

	wtHintBannerStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Width(s.Fill), s.Padding(9, 12), s.Radius(10),
		s.BorderWidth(1),
	)
	wtHintTitle = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.LineHeight(1.4), s.Wrap(true))
	wtHintNote  = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.LineHeight(1.4), s.Wrap(true))
	wtHintsCol  = s.Of(s.Width(s.Fill), s.Gap(6))

	wtBackBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
		s.AlignSelf(s.Start), s.Padding(3, 8, 3, 2), s.Radius(7),
		s.Hover(s.Background(cHoverBg)), uiColorFast,
	)
	wtLinkBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(2, 4),
		s.Radius(6), s.NoShrink(true), s.Hover(s.Background(cHoverBg)), uiColorFast,
	)
	wtPrimaryBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
		s.Height(30), s.Padding(0, 12), s.Radius(7), s.NoShrink(true),
		s.Background(cAccent), s.Hover(s.Background(cAccentHover)),
		uiColorFast,
	)
	wtSecondaryBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
		s.Height(30), s.Padding(0, 12), s.Radius(7), s.NoShrink(true),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	wtBtnRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingTop(4))
)

func wtToneColors(tone string) (bg, fg s.Color) {
	switch tone {
	case "warning":
		return cWarningSoft, cWarning
	case "danger":
		return cDangerSoft, cDanger
	case "success":
		return cSuccessSoft, cSuccess
	case "accent":
		return cAccentSoft, cAccent
	default:
		return cInputBg, cTextSecondary
	}
}

func wtCheckTitle(kind security.CheckKind) string {
	switch kind {
	case security.CheckWeak:
		return locales.WatchtowerCheckWeak()
	case security.CheckReuse:
		return locales.WatchtowerCheckReuse()
	case security.CheckBreach:
		return locales.WatchtowerCheckBreach()
	default:
		return locales.WatchtowerCheckTwoFactor()
	}
}

func wtCheckIcon(kind security.CheckKind) *ui.SVG {
	switch kind {
	case security.CheckWeak:
		return keySVG
	case security.CheckReuse:
		return linkSVG
	case security.CheckBreach:
		return warnSVG
	default:
		return shieldSVG
	}
}

func wtCheckTone(kind security.CheckKind, st security.CheckStatus) string {
	switch st {
	case security.CheckFinding:
		if kind == security.CheckBreach || kind == security.CheckTwoFactor {
			return "danger"
		}
		return "warning"
	case security.CheckPassed:
		return "success"
	}
	return "neutral"
}

func wtCheckSubtitle(r security.Report, kind security.CheckKind, scanning bool) string {
	switch kind {
	case security.CheckWeak:
		if r.Empty() {
			return locales.WatchtowerCheckNoLogins()
		}
		if n := r.WeakCount(); n > 0 {
			return locales.WatchtowerWeakSubtitle(n)
		}
		return locales.WatchtowerWeakNone()
	case security.CheckReuse:
		if r.Empty() {
			return locales.WatchtowerCheckNoLogins()
		}
		if g := r.ReuseGroupCount(); g > 0 {
			return locales.WatchtowerReuseSubtitle(g, r.ReuseItemCount())
		}
		return locales.WatchtowerReuseNone()
	case security.CheckBreach:
		if r.Empty() {
			return locales.WatchtowerCheckNoLogins()
		}
		if !r.BreachEnabled {
			return locales.WatchtowerBreachDisabled()
		}
		if n := r.BreachCount(); n > 0 {
			return locales.WatchtowerBreachSubtitle(n)
		}
		if scanning {
			return locales.WatchtowerScanning()
		}
		if r.BreachFailed || r.BreachUnavailable {
			return locales.WatchtowerBreachUnavailable()
		}
		return locales.WatchtowerBreachNone()
	default:
		switch r.TwoFactor {
		case security.TwoFactorEnabled:
			return locales.WatchtowerTwoFactorEnabledSub()
		case security.TwoFactorDisabled:
			return locales.WatchtowerTwoFactorDisabledSub()
		}
		return locales.WatchtowerStatusUnavailable()
	}
}

func wtSummary(r security.Report) (headline, subline, tone string) {
	if r.Empty() {
		return locales.WatchtowerEmptyHeadline(), locales.WatchtowerEmptySubline(), "neutral"
	}
	if pending := r.PendingCount(); pending > 0 {
		tone = "warning"
		if r.Status(security.CheckTwoFactor) == security.CheckFinding &&
			r.Status(security.CheckWeak) != security.CheckFinding &&
			r.Status(security.CheckReuse) != security.CheckFinding {
			tone = "danger"
		}
		sub := locales.WatchtowerSublinePassed(r.PassedCount())
		if u := r.UncheckedCount(); u > 0 {
			sub = locales.WatchtowerSublinePassedUnchecked(r.PassedCount(), u)
		} else if r.BreachUnavailable && r.BreachUnchecked > 0 {
			sub = locales.WatchtowerSublinePassedUncheckedItems(r.PassedCount(), r.BreachUnchecked)
		}
		return locales.WatchtowerHeadlinePending(pending), sub, tone
	}
	if u := r.UncheckedCount(); u > 0 {
		return locales.WatchtowerHeadlinePartial(), locales.WatchtowerSublinePassedUnchecked(r.PassedCount(), u), "accent"
	}
	return locales.WatchtowerHeadlineAllPassed(), locales.WatchtowerSublineAllPassed(), "success"
}

func wtCountBadge(n int, tone string) {
	bg, fg := wtToneColors(tone)
	ui.Text(fmt.Sprint(n)).Style(
		s.Padding(1, 6), s.Radius(99), s.Background(bg),
		s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoShrink(true),
	)
}

func wtPill(label, tone string) {
	bg, fg := wtToneColors(tone)
	ui.Text(label).Style(
		s.Padding(2, 7), s.Radius(99), s.Background(bg),
		s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(fg), s.NoShrink(true),
	)
}

func wtStatusPill(kind security.CheckKind, r security.Report) {
	st := r.Status(kind)
	switch st {
	case security.CheckFinding:
		wtPill(locales.WatchtowerNeedsAttention(), "warning")
	case security.CheckPassed:
		bg, fg := wtToneColors("success")
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3),
			s.Padding(2, 7), s.Radius(99), s.Background(bg), s.NoShrink(true),
		).Children(func() {
			ui.Icon(checkSVG).Style(s.Width(10), s.Height(10), s.TextColor(fg))
			ui.Text(locales.WatchtowerStatusPassed()).Style(
				s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(fg),
			)
		})
	default:
		switch {
		case kind == security.CheckTwoFactor && r.TwoFactor == security.TwoFactorUnknown:
			wtPill(locales.WatchtowerStatusUnknown(), "neutral")
		case kind == security.CheckBreach && r.BreachEnabled:
			wtPill(locales.WatchtowerStatusUnavailable(), "neutral")
		default:
			wtPill(locales.WatchtowerStatusUnchecked(), "neutral")
		}
	}
}

func wtSection(title, aside string) {
	ui.Row().Style(wtSectionRow).Children(func() {
		ui.Text(strings.ToUpper(title)).Style(wtSectionLabel)
		if aside != "" {
			ui.Text(aside).Style(wtSectionAside)
		}
	})
}

func wtMetaChip(label string, icon *ui.SVG) {
	ui.Row().Style(wtMetaChipStyle).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
		}
		ui.Text(label)
	})
}

func wtNoteCard(icon *ui.SVG, tone, title, body string) {
	bg, fg := wtToneColors(tone)
	ui.Row().Style(
		wtStateCard,
		s.Background(bg), s.BorderColor(fg.Alpha(0.22)),
	).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(fg), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			if title != "" {
				ui.Text(title).Style(wtStateTitle)
			}
			ui.Text(body).Style(wtStateBody)
		})
	})
}

func wtStateCardView(icon *ui.SVG, tone, title, body string, actions func()) {
	bg, fg := wtToneColors(tone)
	ui.Row().Style(wtStateCard).Children(func() {
		ui.Box().Style(wtDetailHeadIcon, s.Background(bg)).Children(func() {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(fg), s.NoShrink(true))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(4)).Children(func() {
			ui.Text(title).Style(wtStateTitle)
			ui.Text(body).Style(wtStateBody)
			if actions != nil {
				actions()
			}
		})
	})
}

func wtDetailHead(icon *ui.SVG, title, desc, tone string, status func()) {
	bg, fg := wtToneColors(tone)
	ui.Row().Style(wtDetailHeadRow).Children(func() {
		ui.Box().Style(wtDetailHeadIcon, s.Background(bg)).Children(func() {
			ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(fg), s.NoShrink(true))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(title).Style(wtDetailTitle)
				if status != nil {
					status()
				}
			})
			ui.Text(desc).Style(wtDetailDesc)
		})
	})
}

// watchtowerPane is the middle column while the Watchtower is open: the
// last-checked header, one summary card per account, the four check rows,
// and the privacy note.
func (a *app) watchtowerPane() {
	ui.Column().Style(wtPane).Children(func() {
		ui.Row().Style(wtToolbar).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(locales.WatchtowerTitle()).Style(wtTitle)
				ui.Text(func() string {
					if a.wtScanning.Get() {
						return locales.WatchtowerScanning()
					}
					return locales.WatchtowerLastChecked(a.watchtowerCheckedLabel())
				}).Style(wtSub)
			})
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if a.wtScanning.Get() {
					return s.Of(wtRescan, s.Opacity(0.45))
				}
				return wtRescan
			})).Role(ui.RoleButton).Label(locales.WatchtowerRescan()).
				Tooltip(locales.WatchtowerRescan()).Focusable().
				OnClick(func() {
					if !a.wtScanning.Peek() {
						a.rescanWatchtower()
					}
				}).Children(func() {
				ui.Icon(refreshSVG).Style(s.Width(14), s.Height(14))
			})
		})
		ui.ScrollView().Style(wtScroll).Children(func() {
			ui.DynamicOn(a.wtReportsKey, func(_ string) {
				reps := a.wtReports.Peek()
				scanning := a.wtScanning.Peek()
				ui.Column().Style(wtBody).Children(func() {
					if len(reps) == 0 {
						ui.Column().Style(emptyState).Children(func() {
							ui.Icon(shieldSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
							ui.Text(locales.WatchtowerEmptyHeadline()).Style(emptyTitle)
						})
						return
					}
					merged := a.isMergedViewPeek() && len(reps) > 1
					for _, r := range reps {
						if merged {
							ui.Text(r.Name).Style(wtAccountLabel)
						}
						a.wtSummaryCard(r.Report)
						if r.Report.Empty() {
							wtSection(locales.WatchtowerCheckAccountSection(), "")
							a.wtCheckRow(r.SlotID, r.Report, security.CheckTwoFactor, scanning)
						} else {
							wtSection(locales.WatchtowerCheckSection(), "")
							for _, kind := range security.CheckKinds {
								a.wtCheckRow(r.SlotID, r.Report, kind, scanning)
							}
						}
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(8)).Children(func() {
						ui.Text(locales.WatchtowerPrivacyNote()).Style(wtNote, s.Grow(1), s.Basis(0))
						ui.Row().Style(wtLinkBtn).Role(ui.RoleButton).Label(locales.WatchtowerPrivacyLink()).
							Focusable().OnClick(a.openHIBPPrivacyMain).Children(func() {
							ui.Text(locales.WatchtowerPrivacyLink()).Style(
								s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cAccent),
							)
						})
					})
				})
			})
		})
	})
}

func (a *app) watchtowerCheckedLabel() string {
	reps := a.wtReports.Get()
	if len(reps) == 0 || reps[0].Report.CheckedAt.IsZero() {
		return "—"
	}
	return reps[0].Report.CheckedAt.Local().Format("15:04")
}

func (a *app) wtSummaryCard(r security.Report) {
	headline, subline, tone := wtSummary(r)
	bg, fg := wtToneColors(tone)
	icon := shieldSVG
	if tone == "warning" || tone == "danger" {
		icon = warnSVG
	}
	ui.Row().Style(wtSummaryStyle).Children(func() {
		ui.Box().Style(wtSummaryIcon, s.Background(bg)).Children(func() {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(fg), s.NoShrink(true))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(headline).Style(wtSummaryTitle)
			ui.Text(subline).Style(wtSummarySub)
		})
	})
}

func (a *app) wtCheckRow(slotID string, r security.Report, kind security.CheckKind, scanning bool) {
	st := r.Status(kind)
	tone := wtCheckTone(kind, st)
	chosen := func() bool {
		return a.wtSelected.Get() == kind && a.wtAccount.Get() == slotID
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return wtCheckRowOn
		}
		return wtCheckRow
	})).Role(ui.RoleButton).Label(wtCheckTitle(kind)).Focusable().
		OnClick(func() { a.selectWatchtowerCheck(slotID, kind) }).
		Children(func() {
			bg, fg := wtToneColors(tone)
			ui.Box().Style(wtCheckIconBox, s.Background(bg)).Children(func() {
				ui.Icon(wtCheckIcon(kind)).Style(s.Width(15), s.Height(15), s.TextColor(fg), s.NoShrink(true))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(wtCheckTitle(kind)).Style(wtCheckName)
				ui.Text(wtCheckSubtitle(r, kind, scanning)).Style(wtCheckSub)
			})
			switch st {
			case security.CheckFinding:
				switch kind {
				case security.CheckWeak:
					wtCountBadge(r.WeakCount(), "warning")
				case security.CheckReuse:
					wtCountBadge(r.ReuseItemCount(), "warning")
				case security.CheckBreach:
					wtCountBadge(r.BreachCount(), "danger")
				default:
					wtPill(locales.WatchtowerStatusOff(), "danger")
				}
			case security.CheckPassed:
				ui.Icon(checkSVG).Style(s.Width(14), s.Height(14), s.TextColor(cSuccess), s.NoShrink(true))
			default:
				if kind == security.CheckTwoFactor {
					wtPill(locales.WatchtowerStatusUnknown(), "neutral")
				} else {
					wtPill(locales.WatchtowerStatusUnchecked(), "neutral")
				}
			}
			ui.Icon(chevronRightSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
		})
}

// watchtowerDetailPane is the right column while the Watchtower is open:
// the selected check's explanation and affected items.
func (a *app) watchtowerDetailPane() {
	ui.Box().Style(detail).Children(func() {
		ui.DynamicOn(a.wtDetailKey, func(_ string) {
			rep, ok := a.selectedWTReportPeek()
			if !ok {
				ui.Column().Style(emptyState).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
					ui.Text(locales.WatchtowerEmptyHeadline()).Style(emptyTitle)
					ui.Text(locales.WatchtowerEmptySubline()).Style(mutedText)
				})
				return
			}
			kind := a.wtSelected.Peek()
			if kind == "" {
				kind = security.CheckWeak
			}
			ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
				ui.Column().Style(wtDetailBody).Children(func() {
					switch kind {
					case security.CheckWeak:
						a.wtWeakDetail(rep)
					case security.CheckReuse:
						a.wtReuseDetail(rep)
					case security.CheckBreach:
						a.wtBreachDetail(rep)
					default:
						a.wtTwoFactorDetail(rep)
					}
				})
			})
		})
	})
}

func (a *app) wtMetaRow(rep wtAccountReport, extra ...func()) {
	ui.Row().Style(wtMetaRow).Children(func() {
		wtMetaChip(locales.WatchtowerLocalBadge(), lockSVG)
		if rep.Report.Empty() {
			wtMetaChip(locales.WatchtowerCheckNoLogins(), shieldSVG)
		} else {
			wtMetaChip(locales.WatchtowerCheckedCount(rep.Report.ItemCount), shieldSVG)
		}
		for _, f := range extra {
			f()
		}
	})
}

// wtLoginItems returns the checked login items of a report's vault, with
// the report's finding for each, skipping items deleted since the scan.
func (a *app) wtLoginItems(rep wtAccountReport) []struct {
	Cipher  vault.Cipher
	Finding security.ItemFinding
} {
	v := a.wtVaultPeek(rep.SlotID)
	out := make([]struct {
		Cipher  vault.Cipher
		Finding security.ItemFinding
	}, 0, len(rep.Report.Items))
	for _, c := range v.Ciphers {
		f, ok := rep.Report.Finding(c.ID)
		if !ok {
			continue
		}
		out = append(out, struct {
			Cipher  vault.Cipher
			Finding security.ItemFinding
		}{Cipher: c, Finding: f})
	}
	return out
}

func (a *app) wtWeakDetail(rep wtAccountReport) {
	r := rep.Report
	st := r.Status(security.CheckWeak)
	tone := wtCheckTone(security.CheckWeak, st)
	wtDetailHead(keySVG, locales.WatchtowerCheckWeak(), locales.WatchtowerWeakDesc(r.WeakThreshold), tone, func() {
		wtStatusPill(security.CheckWeak, r)
	})
	a.wtMetaRow(rep, func() {
		wtMetaChip(locales.WatchtowerThresholdMeta(r.WeakThreshold), nil)
	})
	if r.ItemCount == 0 {
		wtStateCardView(keySVG, "neutral", locales.WatchtowerWeakEmptyTitle(), locales.WatchtowerWeakEmptyBody(), nil)
		return
	}
	type row struct {
		c     vault.Cipher
		score int
	}
	var rows []row
	if len(r.Weak) > 0 {
		v := a.wtVaultPeek(rep.SlotID)
		for _, f := range r.Weak {
			c := v.ByID(f.CipherID)
			if c.ID == "" {
				continue
			}
			rows = append(rows, row{c: c, score: f.Score})
		}
	} else {
		for _, it := range a.wtLoginItems(rep) {
			rows = append(rows, row{c: it.Cipher, score: it.Finding.Strength})
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].score != rows[j].score {
				return rows[i].score < rows[j].score
			}
			return rows[i].c.ID < rows[j].c.ID
		})
	}
	title := locales.WatchtowerAffectedItems()
	if len(r.Weak) == 0 {
		title = locales.WatchtowerAllItems()
	}
	wtSection(title, locales.WatchtowerItemCount(len(rows)))
	ui.Column().Style(wtListCard).Children(func() {
		for i, it := range rows {
			a.wtItemRow(rep.SlotID, it.c, i == 0, it.score, true, "")
		}
	})
	if len(r.Weak) == 0 {
		wtNoteCard(checkSVG, "success", locales.WatchtowerWeakAllPassed(), locales.WatchtowerWeakAllPassedBody(r.ItemCount))
	}
}

func (a *app) wtReuseDetail(rep wtAccountReport) {
	r := rep.Report
	st := r.Status(security.CheckReuse)
	tone := wtCheckTone(security.CheckReuse, st)
	wtDetailHead(linkSVG, locales.WatchtowerCheckReuse(), locales.WatchtowerReuseDesc(), tone, func() {
		wtStatusPill(security.CheckReuse, r)
	})
	a.wtMetaRow(rep, func() {
		wtMetaChip(locales.WatchtowerReuseOnlyAccount(), nil)
	})
	if r.ItemCount == 0 {
		wtStateCardView(linkSVG, "neutral", locales.WatchtowerWeakEmptyTitle(), locales.WatchtowerReuseEmptyBody(), nil)
		return
	}
	if len(r.Duplicates) == 0 {
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(checkSVG, "success", locales.WatchtowerReuseNoneTitle(), locales.WatchtowerReuseNoneBody(r.ItemCount), nil)
		return
	}
	wtSection(locales.WatchtowerReuseGroups(), locales.WatchtowerReuseGroupsAside(len(r.Duplicates), r.ReuseItemCount()))
	v := a.wtVaultPeek(rep.SlotID)
	for _, g := range r.Duplicates {
		ui.Column().Style(wtGroupCard).Children(func() {
			ui.Row().Style(wtGroupHead).Children(func() {
				ui.Text(locales.WatchtowerReuseGroups()).Style(wtGroupHeadTitle)
				ui.Text(locales.WatchtowerReuseHidden(len(g.CipherIDs))).Style(wtGroupHeadMeta)
			})
			first := true
			for _, id := range g.CipherIDs {
				c := v.ByID(id)
				if c.ID == "" {
					continue
				}
				a.wtItemRow(rep.SlotID, c, first, 0, false, "")
				first = false
			}
		})
	}
	wtNoteCard(infoSVG, "neutral", "", locales.WatchtowerReuseHint())
}

func (a *app) wtBreachDetail(rep wtAccountReport) {
	r := rep.Report
	st := r.Status(security.CheckBreach)
	tone := wtCheckTone(security.CheckBreach, st)
	wtDetailHead(warnSVG, locales.WatchtowerCheckBreach(), locales.WatchtowerBreachDesc(), tone, func() {
		wtStatusPill(security.CheckBreach, r)
	})
	a.wtMetaRow(rep, func() {
		if r.BreachEnabled {
			wtMetaChip(locales.WatchtowerBreachEnabledMeta(), nil)
			if !r.BreachCheckedAt.IsZero() {
				wtMetaChip(locales.WatchtowerBreachCheckedMeta(r.BreachCheckedAt.Local().Format("15:04")), nil)
			}
		} else {
			wtMetaChip(locales.WatchtowerBreachMeta(), nil)
		}
	})
	if r.ItemCount == 0 {
		wtStateCardView(warnSVG, "neutral", locales.WatchtowerWeakEmptyTitle(), locales.WatchtowerBreachEmptyBody(), nil)
		return
	}
	if !r.BreachEnabled {
		wtSection(locales.WatchtowerBreachDisabled(), "")
		wtStateCardView(warnSVG, "neutral", locales.WatchtowerBreachDisabledTitle(), locales.WatchtowerBreachDisabledBody(), func() {
			ui.Row().Style(wtBtnRow).Children(func() {
				ui.Row().Style(wtPrimaryBtn).Role(ui.RoleButton).Label(locales.WatchtowerBreachEnable()).Focusable().
					Tooltip(locales.WatchtowerBreachEnableHint()).OnClick(a.requestHIBPEnableMain).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
					ui.Text(locales.WatchtowerBreachEnable()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cAccentText))
				})
			})
		})
		return
	}
	scanning := a.wtScanning.Peek()
	if scanning {
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(infoSVG, "neutral", locales.WatchtowerBreachCheckingTitle(), locales.WatchtowerBreachCheckingBody(), nil)
	}
	if len(r.Breach) > 0 {
		wtSection(locales.WatchtowerBreachAffected(), locales.WatchtowerItemCount(len(r.Breach)))
		v := a.wtVaultPeek(rep.SlotID)
		ui.Column().Style(wtListCard).Children(func() {
			first := true
			for _, b := range r.Breach {
				c := v.ByID(b.CipherID)
				if c.ID == "" {
					continue
				}
				a.wtItemRow(rep.SlotID, c, first, 0, false, locales.WatchtowerBreachTimes(b.Count))
				first = false
			}
		})
	}
	if r.BreachUnavailable && !scanning {
		tone := "warning"
		if r.BreachFailed {
			tone = "danger"
		}
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(warnSVG, tone, locales.WatchtowerBreachUnavailableTitle(), locales.WatchtowerBreachUnavailableBody(), func() {
			ui.Row().Style(wtBtnRow).Children(func() {
				ui.Row().Style(wtPrimaryBtn).Role(ui.RoleButton).Label(locales.WatchtowerRescan()).Focusable().
					OnClick(a.rescanWatchtower).Children(func() {
					ui.Icon(refreshSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
					ui.Text(locales.WatchtowerRescan()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cAccentText))
				})
			})
		})
		if !r.BreachCheckedAt.IsZero() {
			wtNoteCard(infoSVG, "neutral", "", locales.WatchtowerBreachStaleNote(r.BreachCheckedAt.Local().Format("15:04")))
		}
	} else if !scanning && !r.BreachUnavailable && len(r.Breach) == 0 {
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(checkSVG, "success", locales.WatchtowerBreachNone(), locales.WatchtowerBreachAllPassedBody(r.ItemCount), nil)
	}
	wtNoteCard(infoSVG, "neutral", "", locales.WatchtowerBreachPrivacyNote())
}

func (a *app) wtTwoFactorDetail(rep wtAccountReport) {
	r := rep.Report
	st := r.Status(security.CheckTwoFactor)
	tone := wtCheckTone(security.CheckTwoFactor, st)
	wtDetailHead(shieldSVG, locales.WatchtowerCheckTwoFactor(), locales.WatchtowerTwoFactorDesc(), tone, func() {
		wtStatusPill(security.CheckTwoFactor, r)
	})
	ui.Row().Style(wtMetaRow).Children(func() {
		wtMetaChip(locales.WatchtowerServerBadge(), nil)
		wtMetaChip(locales.WatchtowerTwoFactorField(), nil)
	})
	switch r.TwoFactor {
	case security.TwoFactorEnabled:
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(shieldSVG, "success", locales.WatchtowerTwoFactorEnabledTitle(), locales.WatchtowerTwoFactorEnabledBody(), nil)
	case security.TwoFactorDisabled:
		wtSection(locales.WatchtowerTwoFactorCurrentStatus(), "")
		wtStateCardView(warnSVG, "danger", locales.WatchtowerTwoFactorOffTitle(), locales.WatchtowerTwoFactorOffBody(), func() {
			ui.Row().Style(wtBtnRow).Children(func() {
				ui.Row().Style(wtPrimaryBtn).Role(ui.RoleButton).Label(locales.WatchtowerTwoFactorOpen()).Focusable().
					Tooltip(locales.WatchtowerTwoFactorOpenHint()).
					OnClick(func() { a.openWatchtowerWebVault(rep.SlotID) }).Children(func() {
					ui.Text(locales.WatchtowerTwoFactorOpen()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cAccentText))
					ui.Icon(externalSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
				})
				ui.Row().Style(wtSecondaryBtn).Role(ui.RoleButton).Label(locales.WatchtowerRescan()).Focusable().
					OnClick(a.rescanWatchtower).Children(func() {
					ui.Icon(refreshSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextSecondary))
					ui.Text(locales.WatchtowerRescan()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
				})
			})
		})
		ui.Column().Style(wtStateCard).Children(func() {
			ui.Text(locales.WatchtowerTwoFactorStepsTitle()).Style(wtStateTitle)
			ui.Text(locales.WatchtowerTwoFactorSteps()).Style(wtStateSteps)
		})
		wtNoteCard(infoSVG, "neutral", "", locales.WatchtowerTwoFactorSourceNote())
	default:
		wtSection(locales.WatchtowerResult(), "")
		wtStateCardView(infoSVG, "neutral", locales.WatchtowerTwoFactorUnknownTitle(), locales.WatchtowerTwoFactorUnknownBody(), nil)
		wtNoteCard(infoSVG, "neutral", "", locales.WatchtowerTwoFactorSourceNote())
	}
}

func wtStrengthBars(score int) {
	if score < 0 {
		score = 0
	}
	if score > 4 {
		score = 4
	}
	fg := cSuccess
	switch {
	case score <= 1:
		fg = cDanger
	case score == 2:
		fg = cWarning
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
		for i := range 4 {
			col := cDivider
			if i < score {
				col = fg
			}
			ui.Box().Style(s.Width(10), s.Height(3), s.Radius(2), s.Background(col))
		}
	})
}

func wtStrengthWord(score int) string {
	switch {
	case score <= 1:
		return locales.WatchtowerStrengthWeak()
	case score == 2:
		return locales.WatchtowerStrengthFair()
	case score == 3:
		return locales.WatchtowerStrengthGood()
	}
	return locales.WatchtowerStrengthStrong()
}

func (a *app) wtItemRow(slotID string, c vault.Cipher, first bool, score int, showStrength bool, meta string) {
	style := wtItemRowFirst
	if !first {
		style = wtItemRowRest
	}
	ui.Row().Style(style).Role(ui.RoleButton).Label(c.Name).Focusable().
		OnClick(func() { a.openWatchtowerCipher(slotID, c.ID) }).Children(func() {
		a.cipherTile(c, 26, 7, 13, 11.5, false)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(c.Name).Style(wtCheckName)
			ui.Text(wtItemSubtitle(c, a.wtVaultPeek(slotID))).Style(wtCheckSub)
		})
		if showStrength {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
				wtStrengthBars(score)
				ui.Text(locales.WatchtowerStrengthLabel(score, wtStrengthWord(score))).Style(
					s.FontSize(10.5), s.TextColor(cTextMuted), s.NoShrink(true),
				)
			})
		}
		if meta != "" {
			ui.Text(meta).Style(
				s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(cDanger), s.NoShrink(true),
			)
		}
		ui.Icon(chevronRightSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
	})
}

func wtItemSubtitle(c vault.Cipher, v vault.Vault) string {
	parts := make([]string, 0, 2)
	if c.Login != nil && c.Login.Username != "" {
		parts = append(parts, c.Login.Username)
	}
	if c.IsOrg() {
		if name := v.OrganizationName(c.OrganizationID); name != "" {
			parts = append(parts, name)
		}
	}
	if len(parts) == 0 {
		return locales.WatchtowerLocalBadge()
	}
	return strings.Join(parts, " · ")
}

// watchtowerHints is the item detail's safety area: a way back when the item
// was opened from the Watchtower, and a warning row for each finding that
// hit this login (weak and/or reused). A login with no finding shows no
// dangerous-looking banner.
func (a *app) watchtowerHints(c vault.Cipher) {
	ui.DynamicOn(func() string {
		back := a.wtReturnCipher.Get() == c.ID
		showHints := a.prefShowDetailSecurity.Get()
		if !back && !showHints {
			return ""
		}
		f, rep, ok := a.wtFindingFor(c.ID)
		if !back && !ok {
			return ""
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%v|%v|%v|%v|%d|%d|%d|%v|%d|%v",
			back, showHints, ok, f.Weak, f.WeakScore, f.ReuseGroupSize, f.BreachCount, rep.BreachEnabled, rep.WeakThreshold, a.isMergedViewPeek())
		return b.String()
	}, func(key string) {
		if key == "" {
			return
		}
		back := a.wtReturnCipher.Peek() == c.ID
		showHints := a.prefShowDetailSecurity.Peek()
		f, rep, ok := a.wtFindingForPeek(c.ID)
		ui.Column().Style(wtHintsCol).Children(func() {
			if back {
				ui.Row().Style(wtBackBtn).Role(ui.RoleButton).Label(locales.WatchtowerBackTo()).Focusable().
					OnClick(a.backToWatchtower).Children(func() {
					ui.Icon(chevronLeftSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent), s.NoShrink(true))
					ui.Text(locales.WatchtowerBackTo()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cAccent))
				})
			}
			if !showHints || !ok {
				return
			}
			if f.Weak {
				wtHintBanner(keySVG, "warning", locales.WatchtowerHintWeak(f.WeakScore))
			}
			if f.ReuseGroupSize > 1 {
				wtHintBanner(linkSVG, "warning", locales.WatchtowerHintReuse(f.ReuseGroupSize-1))
			}
			if rep.BreachEnabled && f.BreachCount > 0 {
				wtHintBanner(warnSVG, "danger", locales.WatchtowerHintBreach(f.BreachCount))
			}
		})
	})
}

func wtHintBanner(icon *ui.SVG, tone, text string) {
	bg, fg := wtToneColors(tone)
	ui.Row().Style(
		wtHintBannerStyle,
		s.Background(bg), s.BorderColor(fg.Alpha(0.25)),
	).Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(fg), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(text).Style(wtHintTitle)
			ui.Text(locales.WatchtowerHintAdvice()).Style(wtHintNote)
		})
	})
}
