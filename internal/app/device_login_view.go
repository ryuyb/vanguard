package app

import (
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	deviceLoginCard = s.Of(
		s.Width(s.Fill), s.Padding(14, 16), s.Radius(12), s.Gap(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	deviceLoginPhraseBox = s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Radius(10), s.Gap(4), s.Align(s.Center),
		s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.24)),
	)
	deviceLoginPhraseText = s.Of(
		s.Font("SF Mono"), s.FontSize(13.5), s.FontWeight(s.Semibold),
		s.TextColor(cTextPrimary), s.TextAlign(s.Center), s.Wrap(true),
	)
	deviceLoginMetaRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10), s.Width(s.Fill),
	)
	deviceLoginMetaKey = s.Of(s.FontSize(12), s.TextColor(cTextMuted), s.NoShrink(true))
	deviceLoginMetaVal = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
)

// deviceLoginView displays the requesting device's pending Login-with-Device
// status, account/server/device metadata, and the 5-word matching code while
// waiting for approval, denial, cancellation, or timeout.
func (a *app) deviceLoginView() {
	pending := a.deviceLogin.Get
	isTerminal := func() bool {
		p := pending()
		if p == nil {
			return false
		}
		return p.Status == deviceLoginDenied || p.Status == deviceLoginExpired || p.Status == deviceLoginError
	}

	a.authShell(380, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(locales.DeviceLoginTitle()).Style(authTitle)
		})

		ui.Text(func() string {
			p := pending()
			if p == nil {
				return ""
			}
			switch p.Status {
			case deviceLoginStarting:
				return locales.DeviceLoginStarting()
			case deviceLoginCompleting:
				return locales.DeviceLoginCompleting()
			case deviceLoginDenied, deviceLoginExpired, deviceLoginError:
				return p.ErrorMsg
			default:
				return locales.DeviceLoginWaiting()
			}
		}).Style(s.Dynamic(func() s.Attr {
			if isTerminal() {
				return s.Of(authSubtitle, s.TextColor(s.Palette.Danger), s.Wrap(true))
			}
			return s.Of(authSubtitle, s.Wrap(true))
		}))

		ui.Show(func() bool {
			p := pending()
			return p != nil && p.FingerprintPhrase != ""
		}, func() {
			ui.Column().Style(deviceLoginPhraseBox).Children(func() {
				ui.Text(locales.DeviceLoginPhraseLabel()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				ui.Text(func() string {
					if p := pending(); p != nil {
						return p.FingerprintPhrase
					}
					return ""
				}).Style(deviceLoginPhraseText)
				ui.Text(locales.DeviceLoginPhraseHint()).Style(s.FontSize(11), s.TextColor(cTextSecondary), s.TextAlign(s.Center), s.Wrap(true), s.LineHeight(1.4))
			})
		})

		ui.Show(func() bool { return pending() != nil }, func() {
			ui.Column().Style(deviceLoginCard).Children(func() {
				ui.Row().Style(deviceLoginMetaRow).Children(func() {
					ui.Text(locales.DeviceLoginAccountLabel()).Style(deviceLoginMetaKey)
					ui.Text(func() string {
						if p := pending(); p != nil {
							return p.Email
						}
						return ""
					}).Style(deviceLoginMetaVal)
				})
				ui.Row().Style(deviceLoginMetaRow).Children(func() {
					ui.Text(locales.DeviceLoginServerLabel()).Style(deviceLoginMetaKey)
					ui.Text(func() string {
						if p := pending(); p != nil {
							return serverHost(p.Server)
						}
						return ""
					}).Style(deviceLoginMetaVal)
				})
				ui.Show(func() bool {
					p := pending()
					return p != nil && p.DeviceType != ""
				}, func() {
					ui.Row().Style(deviceLoginMetaRow).Children(func() {
						ui.Text(locales.DeviceLoginDeviceLabel()).Style(deviceLoginMetaKey)
						ui.Text(func() string {
							if p := pending(); p != nil {
								return p.DeviceType
							}
							return ""
						}).Style(deviceLoginMetaVal)
					})
				})
			})
		})

		ui.Show(isTerminal, func() {
			ui.PrimaryButton(locales.DeviceLoginRetry()).Style(authSubmit).OnClick(func() {
				if p := a.deviceLogin.Peek(); p != nil {
					a.startDeviceLogin(p.Email, p.Server)
				}
			})
		})

		ui.Show(func() bool { return !isTerminal() }, func() {
			ui.Row().Style(authTouchIDBtn).
				Role(ui.RoleButton).
				Label(locales.DeviceLoginCancel()).
				Focusable().
				OnClick(a.cancelDeviceLogin).
				Children(func() {
					ui.Text(locales.DeviceLoginCancel())
				})
		})

		ui.Row().Style(authAlt).Children(func() {
			ui.Link(locales.DeviceLoginBackToPassword(), "").OnClick(a.cancelDeviceLogin).
				Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}
