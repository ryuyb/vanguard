package app

import (
	"fmt"
	"time"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) openPasswordHistory(c vault.Cipher) {
	if !c.CanViewPassword() {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailHiddenNoCopy(), "")
		return
	}
	a.withReprompt(c, func() {
		cp := c
		a.historyCipher.Set(&cp)
	})
}

func (a *app) restorePasswordFromHistory(c vault.Cipher, password string) {
	if !a.canEditCipher(c) {
		return
	}
	a.ask(locales.HistoryRestoreTitle(), locales.HistoryRestoreMessage(), func() {
		latest := a.vault.Peek().ByID(c.ID)
		if latest.ID == "" || latest.Login == nil {
			return
		}
		l := *latest.Login
		now := time.Now().UTC()
		if l.Password != "" && l.Password != password {
			latest.RecordPasswordHistory(l.Password, now)
		}
		l.Password = password
		l.PasswordRevisionDate = now
		latest.Login = &l
		a.historyCipher.Set(nil)
		a.commit(latest, true)
		a.toast(locales.HistoryRestoredToast(), latest.Name, "success")
	})
}

func (a *app) passwordHistoryDialog() {
	ui.DialogFor(a.historyCipher, func(c *vault.Cipher, panel ui.Element) {
		panel.Label(locales.HistoryDialogTitle()).Style(dialogAnim, dlgBody, s.Width(500))
		closeDlg := func() { a.historyCipher.Set(nil) }

		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(historySVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.HistoryDialogTitle()).Style(dlgTitle)
				ui.Text(locales.HistoryDialogSubtitle(len(c.PasswordHistory), c.Name)).Style(dlgSub)
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(closeDlg).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		ui.ScrollView().Style(dlgScroll).Children(func() {
			ui.Column().Style(dlgSection).Children(func() {
				if len(c.PasswordHistory) == 0 {
					ui.Text(locales.HistoryEmpty()).Style(dlgHint)
					return
				}
				for i, entry := range c.PasswordHistory {
					idx := i
					shown := ui.NewSignal(false)
					rowStyle := s.Of(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
						s.Padding(8, 10), s.Radius(8), s.Background(cCardBg),
						s.BorderWidth(1), s.BorderColor(cCardBorder),
					)
					ui.Row().Style(rowStyle).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
							ui.Text(func() string {
								if shown.Get() {
									return entry.Password
								}
								return masked(entry.Password)
							}).Style(fieldMono, s.FontSize(13))
							ui.Text(stamp(entry.LastUsedDate)).Style(dlgHint)
						})
						ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
							ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).
								Label(func() string {
									if shown.Get() {
										return locales.AuthHidePassword()
									}
									return locales.AuthShowPassword()
								}).
								Tooltip(func() string {
									if shown.Get() {
										return locales.AuthHidePassword()
									}
									return locales.AuthShowPassword()
								}).
								Focusable().
								OnClick(func() { shown.Set(!shown.Peek()) }).
								Children(func() {
									ui.Icon(func() *ui.SVG {
										if shown.Get() {
											return eyeOffSVG
										}
										return eyeSVG
									}).Style(s.Width(13), s.Height(13))
								})
							ui.Row().Style(dlgCancel, s.Height(28), s.Padding(0, 10), s.FontSize(11.5)).
								Role(ui.RoleButton).Label(fmt.Sprintf("%s #%d", locales.DetailCopyPassword(), idx+1)).Focusable().
								OnClick(func() { a.copySecretText(entry.Password) }).
								Children(func() { ui.Text(locales.DetailCopyCue()) })
							if c.Login != nil && !c.Deleted() && c.CanEdit() {
								ui.Row().Style(dlgLink, s.Height(28), s.Align(s.Center), s.Padding(0, 10)).
									Role(ui.RoleButton).Label(locales.HistoryRestore()).Focusable().
									OnClick(func() { a.restorePasswordFromHistory(*c, entry.Password) }).
									Children(func() { ui.Text(locales.HistoryRestore()) })
							}
						})
					})
				}
			})
		})

		ui.Row().Style(dlgFoot).Children(func() {
			ui.Box()
			ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(closeDlg)
		})
	})
}
