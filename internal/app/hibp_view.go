package app

import (
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// hibpDialogMode is which HIBP dialog a window shows.
type hibpDialogMode int

const (
	hibpDialogClosed hibpDialogMode = iota
	hibpDialogConfirm
	hibpDialogPrivacy
)

// setHIBPEnabled persists the machine-wide opt-in, starts a scan when it
// is turned on, and stops any request and clears the in-memory cache when
// it is turned off.
func (a *app) setHIBPEnabled(on bool) {
	if on {
		if !a.prefs.HIBPEnabled {
			a.prefs.HIBPEnabled = true
			a.savePreferences()
		}
		if a.prefHIBPEnabled != nil {
			a.prefHIBPEnabled.Set(true)
		}
		a.scheduleWatchtowerScan(0, false)
		return
	}
	if a.prefs.HIBPEnabled {
		a.prefs.HIBPEnabled = false
		a.savePreferences()
	}
	if a.prefHIBPEnabled != nil {
		a.prefHIBPEnabled.Set(false)
	}
	a.cancelWatchtowerScan()
	if a.hibp != nil {
		a.hibp.Clear()
	}
	if a.wtHIBPRev != nil {
		a.wtHIBPRev.Update(func(n int) int { return n + 1 })
	}
	if a.wtScanTick != nil {
		a.wtScanTick.Update(func(n int) int { return n + 1 })
	}
	if a.hibpDialogMain != nil {
		a.hibpDialogMain.Set(hibpDialogClosed)
	}
	if a.hibpDialogPrefs != nil {
		a.hibpDialogPrefs.Set(hibpDialogClosed)
	}
	a.bumpQuickSecurity()
}

// requestHIBPEnable opens the first-time privacy confirmation from the main
// window (the Watchtower's "Enable and check" button) or preferences.
func (a *app) requestHIBPEnable(sig *ui.Signal[hibpDialogMode]) {
	if sig == nil || a.prefs.HIBPEnabled {
		return
	}
	sig.Set(hibpDialogConfirm)
}

func (a *app) requestHIBPEnableMain() {
	a.requestHIBPEnable(a.hibpDialogMain)
}

func (a *app) requestHIBPEnablePrefs() {
	a.requestHIBPEnable(a.hibpDialogPrefs)
}

func (a *app) openHIBPPrivacy(sig *ui.Signal[hibpDialogMode]) {
	if sig == nil {
		return
	}
	sig.Set(hibpDialogPrivacy)
}

func (a *app) openHIBPPrivacyMain() {
	a.openHIBPPrivacy(a.hibpDialogMain)
}

func (a *app) openHIBPPrivacyPrefs() {
	a.openHIBPPrivacy(a.hibpDialogPrefs)
}

func (a *app) confirmHIBPEnable(sig *ui.Signal[hibpDialogMode]) {
	if sig != nil {
		sig.Set(hibpDialogClosed)
	}
	a.setHIBPEnabled(true)
}

// hibpHubRow is one privacy row: destination, sent data, data never sent,
// cache behaviour and how to turn the feature off.
func hibpDialogRow(icon *ui.SVG, tone, title, body string) {
	bg, fg := wtToneColors(tone)
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(10),
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	).Children(func() {
		ui.Box().Style(
			s.Width(26), s.Height(26), s.Radius(7), s.NoShrink(true),
			s.Background(bg), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(fg), s.NoShrink(true))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
			ui.Text(body).Style(
				s.FontSize(11.5), s.TextColor(cTextSecondary),
				s.LineHeight(1.45), s.Wrap(true),
			)
		})
	})
}

func (a *app) hibpPrivacyBody() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		hibpDialogRow(infoSVG, "accent", locales.HibpDialogDestinationTitle(), locales.HibpDialogDestination())
		hibpDialogRow(shieldSVG, "success", locales.HibpDialogSentTitle(), locales.HibpDialogSent())
		hibpDialogRow(lockSVG, "neutral", locales.HibpDialogNotSentTitle(), locales.HibpDialogNotSent())
		hibpDialogRow(keySVG, "neutral", locales.HibpDialogCacheTitle(), locales.HibpDialogCache())
		hibpDialogRow(warnSVG, "warning", locales.HibpDialogOffTitle(), locales.HibpDialogOff())
	})
}

// hibpDialog lays out the enable confirmation and the privacy explanation
// over a window. Both windows mount their own signal.
func (a *app) hibpDialog(open *ui.Signal[hibpDialogMode]) {
	ui.DialogFor(open, func(mode hibpDialogMode, panel ui.Element) {
		title := locales.HibpDialogTitle()
		if mode == hibpDialogPrivacy {
			title = locales.HibpPrivacyTitle()
		}
		panel.Label(title).Style(dialogAnim)
		ui.Column().Style(dlgBody, s.Width(460)).Children(func() {
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(title).Style(dlgTitle)
					ui.Text(locales.HibpDialogSubtitle()).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).
					Tooltip(locales.CommonClose()).Focusable().
					OnClick(func() { open.Set(hibpDialogClosed) }).Children(func() {
					ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
				})
			})
			a.hibpPrivacyBody()
			ui.Row().Style(dlgFoot).Children(func() {
				ui.Row().Style(dlgFootNote).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(13), s.Height(13), s.TextColor(cSuccess), s.NoShrink(true))
					ui.Text(locales.HibpDialogFooterNote())
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					if mode == hibpDialogConfirm {
						ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(func() {
							open.Set(hibpDialogClosed)
						})
						ui.PrimaryButton(locales.HibpDialogEnable()).Style(dlgSave).OnClick(func() {
							a.confirmHIBPEnable(open)
						})
						return
					}
					if a.prefHIBPEnabled.Peek() {
						ui.Button(locales.HibpPrivacyTurnOff()).
							Style(dlgCancel, s.TextColor(cDanger), s.BorderColor(cDanger.Alpha(0.35))).
							OnClick(func() { a.setHIBPEnabled(false) })
						ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(func() {
							open.Set(hibpDialogClosed)
						})
						return
					}
					ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(func() {
						open.Set(hibpDialogClosed)
					})
					ui.PrimaryButton(locales.HibpDialogEnable()).Style(dlgSave).OnClick(func() {
						open.Set(hibpDialogConfirm)
					})
				})
			})
		})
	})
}
