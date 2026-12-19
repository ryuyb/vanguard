package app

import (
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type repromptRequest struct {
	cipherName string
	onVerified func()
}

// withReprompt gates a sensitive action on c behind master password
// verification whenever c.Reprompt is enabled.
func (a *app) withReprompt(c vault.Cipher, do func()) {
	if c.Reprompt == 0 {
		do()
		return
	}
	a.repromptReq.Set(&repromptRequest{
		cipherName: c.Name,
		onVerified: do,
	})
}

// verifyMasterPasswordAsync checks password against the active session's
// wrapped user key (offline, works even after Touch ID / PIN unlock) or the
// local test account's master password, invoking done on the UI thread.
func (a *app) verifyMasterPasswordAsync(password string, done func(bool)) {
	if a.session != nil {
		sess := a.session
		go func() {
			ok := sess.VerifyMasterPassword(password) == nil
			a.post(func() { done(ok) })
		}()
		return
	}
	ok := password != "" && password == a.account.MasterPassword
	done(ok)
}

func (a *app) repromptDialog() {
	ui.DialogFor(a.repromptReq, func(req *repromptRequest, panel ui.Element) {
		panel.Label(locales.RepromptTitle()).Style(dialogAnim, dlgBody, s.Width(420))
		pw := ui.NewSignal("")
		show := ui.NewSignal(false)
		errMsg := ui.NewSignal("")
		busy := ui.NewSignal(false)

		closeDlg := func() {
			a.repromptReq.Set(nil)
		}
		submit := func() {
			if busy.Peek() {
				return
			}
			val := pw.Peek()
			if val == "" {
				errMsg.Set(locales.AuthErrWrongPassword())
				return
			}
			busy.Set(true)
			errMsg.Set("")
			a.verifyMasterPasswordAsync(val, func(ok bool) {
				if a.repromptReq.Peek() != req {
					return
				}
				busy.Set(false)
				if !ok {
					errMsg.Set(locales.AuthErrWrongPassword())
					return
				}
				a.repromptReq.Set(nil)
				if req.onVerified != nil {
					req.onVerified()
				}
			})
		}

		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.RepromptTitle()).Style(dlgTitle)
				ui.Text(locales.RepromptSubtitle(req.cipherName)).Style(dlgSub, s.Wrap(true))
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(closeDlg).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Column().Style(dlgSection).Children(func() {
			ui.Field(locales.AuthMasterPasswordLabel(), func() {
				ui.Box().Style(s.Width(s.Fill)).Children(func() {
					ui.TextInput(pw).
						Password(func() bool { return !show.Get() }).
						Placeholder(locales.AuthMasterPasswordLabel()).
						OnSubmit(submit).
						AutoFocus().
						Label(locales.AuthMasterPasswordLabel()).
						Style(dlgInput, s.PaddingRight(36))
					ui.Box().Style(dlgEye).Role(ui.RoleButton).
						Tooltip(func() string { return eyeLabel(show) }).
						Label(func() string { return eyeLabel(show) }).
						Focusable().
						OnClick(func() { show.Set(!show.Peek()) }).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if show.Get() {
									return eyeOffSVG
								}
								return eyeSVG
							}).Style(s.Width(14), s.Height(14))
						})
				})
			})
			ui.Show(func() bool { return errMsg.Get() != "" }, func() {
				ui.Text(errMsg).Style(dlgError)
			})
		})

		ui.Row().Style(dlgFoot).Children(func() {
			ui.Box()
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
				ui.PrimaryButton(func() string {
					if busy.Get() {
						return locales.RepromptVerifying()
					}
					return locales.RepromptVerifyButton()
				}).Style(dlgSave).OnClick(submit)
			})
		})
	})
}
