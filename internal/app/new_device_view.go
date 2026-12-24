package app

import (
	"strings"

	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// newDeviceView is the new-device email verification screen shown when the
// server rejects an unknown device with a new-device OTP challenge.
func (a *app) newDeviceView() {
	code := ui.NewSignal("")
	codeErr := ui.NewSignal("")

	submit := func() {
		codeErr.Set("")
		if strings.TrimSpace(code.Peek()) == "" {
			codeErr.Set(locales.NewDeviceErrCodeRequired())
			return
		}
		a.submitNewDeviceCode(code.Peek())
	}

	pending := a.newDevice.Get

	a.authShell(356, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(locales.NewDeviceTitle()).Style(authTitle)
		})
		ui.Text(func() string {
			p := pending()
			if p == nil {
				return ""
			}
			if p.Resent {
				return locales.NewDeviceResentSubtitle(p.Email)
			}
			return locales.NewDeviceSubtitle(p.Email, serverHost(p.Server))
		}).Style(authSubtitle)

		ui.Column().Style(authForm).Children(func() {
			ui.Field(locales.NewDeviceCodeLabel(), func() {
				ui.TextInput(code).
					Placeholder(locales.NewDeviceCodePlaceholder()).
					OnSubmit(submit).
					OnChange(func() {
						codeErr.Set("")
						a.authErr.Set("")
					}).
					Style(authInputMono).
					AutoFocus()
			}).Error(func() string { return codeErr.Get() })

			ui.Row().Style(authAlt).Children(func() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if a.newDeviceSending.Get() {
						return s.Of(authMuted, s.Opacity(0.6))
					}
					return authMuted
				})).Role(ui.RoleButton).Label(func() string {
					if a.newDeviceSending.Get() {
						return locales.NewDeviceResending()
					}
					return locales.NewDeviceResend()
				}).Focusable().OnClick(func() {
					if !a.newDeviceSending.Peek() && !a.loggingIn.Peek() {
						a.resendNewDeviceCode()
					}
				}).Children(func() {
					ui.Text(func() string {
						if a.newDeviceSending.Get() {
							return locales.NewDeviceResending()
						}
						return locales.NewDeviceResend()
					}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				})
			})
		})

		a.authErrorLine()

		ui.PrimaryButton(func() string {
			if a.loggingIn.Get() {
				return locales.NewDeviceVerifying()
			}
			return locales.NewDeviceVerify()
		}).Style(authSubmit).OnClick(func() {
			if !a.loggingIn.Peek() {
				submit()
			}
		})

		ui.Text(locales.NewDeviceRememberNote()).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.TextAlign(s.Center), s.Wrap(true), s.LineHeight(1.4))

		ui.Row().Style(authAlt).Children(func() {
			ui.Link(locales.NewDeviceBack(), "").OnClick(func() {
				a.clearNewDevice()
			}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}
