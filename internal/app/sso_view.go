package app

import (
	"strings"

	"vanguard/internal/bitwarden"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	ssoOrgCard = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10),
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg), s.BorderColor(cInputBorderFocus.Alpha(0.45))),
		uiColorFast,
	)
	ssoOrgCardSelected = s.Of(
		ssoOrgCard,
		s.Background(cAccentSoft), s.BorderColor(cAccent.Alpha(0.5)),
	)
	ssoBadge = s.Of(
		s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cSuccess),
		s.Padding(3, 10), s.Radius(99),
		s.Background(cSuccessSoft), s.BorderWidth(1), s.BorderColor(cSuccess.Alpha(0.25)),
	)
	ssoProviderPill = s.Of(
		s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(cAccent),
		s.Padding(2, 7), s.Radius(99),
		s.Background(cAccentSoft),
	)
)

// ssoView renders the enterprise SSO/OIDC sign-in flow: server discovery,
// organization selection, system browser loopback wait, optional 2FA/new-device
// challenge, post-SSO local master-password vault decryption, and actionable
// error/unsupported states.
func (a *app) ssoView() {
	initialOrg := ""
	if p := a.sso.Peek(); p != nil {
		initialOrg = p.OrgIdentifier
	}
	orgInput := ui.NewSignal(initialOrg)
	orgErr := ui.NewSignal("")
	unlockPw := ui.NewSignal("")
	showPw := ui.NewSignal(false)
	unlockErr := ui.NewSignal("")
	codeInput := ui.NewSignal("")
	codeErr := ui.NewSignal("")

	ui.Watch(func() string {
		if p := a.sso.Get(); p != nil {
			return p.OrgIdentifier
		}
		return ""
	}, func(next, prev string) {
		if next != prev && next != orgInput.Peek() {
			orgInput.Set(next)
		}
	})

	pending := a.sso.Get
	phase := func() string {
		if p := pending(); p != nil {
			return p.Phase
		}
		return ""
	}

	submitBrowser := func() {
		p := a.sso.Peek()
		if p == nil || p.Busy {
			return
		}
		ident := strings.TrimSpace(orgInput.Peek())
		if p.RequiresOrgIdentifier && ident == "" {
			orgErr.Set(locales.SsoErrOrgRequired())
			return
		}
		orgErr.Set("")
		a.startSSOBrowserFlow(ident)
	}

	submitUnlock := func() {
		pw := unlockPw.Peek()
		if pw == "" {
			unlockErr.Set(locales.AuthErrPasswordRequired())
			return
		}
		unlockErr.Set("")
		a.submitSSOUnlock(pw, func(msg string) {
			unlockErr.Set(msg)
			unlockPw.Set("")
		})
	}

	submitCode := func() {
		p := a.sso.Peek()
		if p == nil || p.Busy {
			return
		}
		code := strings.TrimSpace(codeInput.Peek())
		if code == "" {
			if p.Phase == ssoPhaseNewDevice {
				codeErr.Set(locales.NewDeviceErrCodeRequired())
			} else {
				codeErr.Set(locales.TwoFactorErrCodeRequired())
			}
			return
		}
		codeErr.Set("")
		codeInput.Set("")
		if p.Phase == ssoPhaseNewDevice {
			a.submitSSONewDeviceOTP(code)
			return
		}
		a.submitSSOTwoFactor(code)
	}

	a.authShell(380, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			authLogo()
			ui.Text(func() string {
				if phase() == ssoPhaseUnlock {
					return locales.SsoUnlockTitle()
				}
				return locales.SsoTitle()
			}).Style(authTitle)
			ui.Show(func() bool {
				p := pending()
				return p != nil && p.Server != ""
			}, func() {
				ui.Text(func() string {
					if p := pending(); p != nil {
						return serverHost(p.Server)
					}
					return ""
				}).Style(authServerPill)
			})
		})

		ui.DynamicOn(phase, func(ph string) {
			switch ph {
			case ssoPhaseDiscovering:
				ui.Text(locales.SsoDiscovering()).Style(authSubtitle, s.Wrap(true))

			case ssoPhaseConfigure:
				ui.Text(func() string {
					if p := pending(); p != nil && !p.RequiresOrgIdentifier {
						return locales.SsoConfigureOptionalSubtitle()
					}
					return locales.SsoConfigureSubtitle()
				}).Style(authSubtitle, s.Wrap(true))

				ui.Show(func() bool {
					p := pending()
					return p != nil && len(p.Organizations) > 0
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text(locales.SsoOrgListLabel()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
						ui.For(func() []bitwarden.SSOOrganization {
							if p := pending(); p != nil {
								return p.Organizations
							}
							return nil
						}, func(o bitwarden.SSOOrganization) string {
							return o.ID + "|" + o.Identifier + "|" + o.Name
						}, func(o bitwarden.SSOOrganization) {
							org := o
							selected := func() bool {
								return strings.EqualFold(strings.TrimSpace(orgInput.Get()), strings.TrimSpace(org.Identifier))
							}
							label := org.Name
							if label == "" {
								label = org.Identifier
							}
							ui.Row().Style(s.Dynamic(func() s.Attr {
								if selected() {
									return ssoOrgCardSelected
								}
								return ssoOrgCard
							})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
								orgErr.Set("")
								orgInput.Set(org.Identifier)
								a.selectSSOOrganization(org)
							}).Children(func() {
								ui.Column().Style(s.Gap(2), s.Grow(1), s.Basis(0)).Children(func() {
									ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
									if org.Identifier != "" && org.Identifier != label {
										ui.Text(org.Identifier).Style(s.FontSize(11.5), s.Font("SF Mono"), s.TextColor(cTextMuted), s.SingleLine(true))
									}
								})
								if org.Provider != "" {
									ui.Text(strings.ToUpper(org.Provider)).Style(ssoProviderPill)
								}
							})
						})
					})
				})

				ui.Column().Style(authForm).Children(func() {
					label := locales.SsoOrgIdentifierLabel()
					if p := a.sso.Peek(); p != nil && !p.RequiresOrgIdentifier {
						label = locales.SsoOrgIdentifierOptionalLabel()
					}
					a.authField(label, orgInput, locales.SsoOrgIdentifierPlaceholder(), orgErr, true, submitBrowser)
				})
				a.authErrorLine()
				ui.PrimaryButton(locales.SsoContinueBrowser()).Style(authSubmit).OnClick(submitBrowser)

			case ssoPhaseWaiting:
				ui.Text(locales.SsoWaitingTitle()).Style(authSubtitle, s.Wrap(true))
				ui.Column().Style(deviceLoginCard).Children(func() {
					ui.Show(func() bool {
						p := pending()
						return p != nil && (p.OrgName != "" || p.OrgIdentifier != "")
					}, func() {
						ui.Row().Style(deviceLoginMetaRow).Children(func() {
							ui.Text(locales.SsoOrgIdentifierLabel()).Style(deviceLoginMetaKey)
							ui.Text(func() string {
								if p := pending(); p != nil {
									if p.OrgName != "" {
										return p.OrgName
									}
									return p.OrgIdentifier
								}
								return ""
							}).Style(deviceLoginMetaVal)
						})
					})
					ui.Text(locales.SsoWaitingHint()).Style(s.FontSize(12), s.TextColor(cTextSecondary), s.Wrap(true), s.LineHeight(1.45))
				})
				a.authErrorLine()
				ui.Show(func() bool {
					p := pending()
					return p != nil && p.BrowserOpened
				}, func() {
					ui.Row().Style(authTouchIDBtn).
						Role(ui.RoleButton).
						Label(locales.SsoOpenBrowserAgain()).
						Focusable().
						OnClick(a.reopenSSOBrowser).
						Children(func() {
							ui.Text(locales.SsoOpenBrowserAgain())
						})
				})
				ui.Row().Style(authTouchIDBtn).
					Role(ui.RoleButton).
					Label(locales.SsoCancelButton()).
					Focusable().
					OnClick(a.cancelSSO).
					Children(func() {
						ui.Text(locales.SsoCancelButton())
					})

			case ssoPhaseExchanging:
				ui.Text(locales.SsoExchanging()).Style(authSubtitle, s.Wrap(true))
				ui.Row().Style(authTouchIDBtn).
					Role(ui.RoleButton).
					Label(locales.SsoCancelButton()).
					Focusable().
					OnClick(a.cancelSSO).
					Children(func() {
						ui.Text(locales.SsoCancelButton())
					})

			case ssoPhaseTwoFactor, ssoPhaseNewDevice:
				ui.Text(func() string {
					if ph == ssoPhaseNewDevice {
						return locales.SsoNewDeviceSubtitle()
					}
					return locales.SsoTwoFactorSubtitle()
				}).Style(authSubtitle, s.Wrap(true))
				ui.Column().Style(authForm).Children(func() {
					placeholder := locales.TwoFactorCodePlaceholder()
					label := locales.TwoFactorCodeLabel()
					if ph == ssoPhaseNewDevice {
						placeholder = locales.NewDeviceCodePlaceholder()
						label = locales.NewDeviceCodeLabel()
					}
					a.authField(label, codeInput, placeholder, codeErr, true, submitCode)
				})
				a.authErrorLine()
				ui.PrimaryButton(locales.SsoVerifyAndContinue()).Style(authSubmit).OnClick(submitCode)
				ui.Row().Style(authTouchIDBtn).
					Role(ui.RoleButton).
					Label(locales.SsoCancelButton()).
					Focusable().
					OnClick(a.cancelSSO).
					Children(func() {
						ui.Text(locales.SsoCancelButton())
					})

			case ssoPhaseUnlock:
				ui.Text(locales.SsoUnlockBadge()).Style(ssoBadge)
				ui.Show(func() bool {
					p := pending()
					return p != nil && p.Email != ""
				}, func() {
					ui.Text(func() string {
						if p := pending(); p != nil {
							return p.Email
						}
						return ""
					}).Style(authSubtitle)
				})
				ui.Text(locales.SsoUnlockSubtitle()).Style(authSubtitle, s.Wrap(true))
				ui.Column().Style(authForm).Children(func() {
					a.passwordField(locales.AuthMasterPasswordLabel(), unlockPw, locales.AuthMasterPasswordLabel(), unlockErr, showPw, true, submitUnlock)
				})
				ui.PrimaryButton(func() string {
					if p := pending(); p != nil && p.Busy {
						return locales.AuthUnlocking()
					}
					return locales.SsoUnlockButton()
				}).Style(authSubmit).OnClick(submitUnlock)
				ui.Row().Style(authTouchIDBtn).
					Role(ui.RoleButton).
					Label(locales.SsoCancelButton()).
					Focusable().
					OnClick(func() {
						unlockPw.Set("")
						unlockErr.Set("")
						a.cancelSSO()
					}).
					Children(func() {
						ui.Text(locales.SsoCancelButton())
					})

			case ssoPhaseUnsupported, ssoPhaseError:
				ui.Text(func() string {
					if p := pending(); p != nil && p.ErrorMsg != "" {
						return p.ErrorMsg
					}
					return locales.SsoErrUnsupported()
				}).Style(authSubtitle, s.TextColor(s.Palette.Danger), s.Wrap(true))
				ui.PrimaryButton(locales.SsoRetryButton()).Style(authSubmit).OnClick(func() {
					if p := a.sso.Peek(); p != nil {
						a.beginSSOWithOrg(p.Email, p.Server, p.OrgIdentifier)
					}
				})
			}
		})

		ui.Row().Style(authAlt).Children(func() {
			ui.Link(locales.SsoBackToPassword(), "").OnClick(func() {
				unlockPw.Set("")
				a.cancelSSO()
			}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}
