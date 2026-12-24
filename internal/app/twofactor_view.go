package app

import (
	"slices"
	"strings"
	"vanguard/internal/bitwarden"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// twoFactorView is the screen after the log-in form: a dynamic choice of
// the enabled providers, the code field for authenticator/email/recovery/
// YubiKey, the browser entry buttons for Duo and WebAuthn, a "remember this
// device" check box, and a link back to the password form.
func (a *app) twoFactorView() {
	code := ui.NewSignal("")
	initialProvider := ""
	if p := a.twoFactor.Peek(); p != nil {
		initialProvider = p.Provider
		if initialProvider == "" {
			if list := supportedTwoFactorProviders(p.Providers); len(list) > 0 {
				initialProvider = list[0]
			}
		}
	}
	provider := ui.NewSignal(initialProvider)
	codeErr := ui.NewSignal("")
	duoManualOpen := ui.NewSignal(false)
	duoCallback := ui.NewSignal("")
	webAuthnManualOpen := ui.NewSignal(false)
	webAuthnCallback := ui.NewSignal("")

	// When the pending challenge changes (a new one opened, refreshed, or
	// the chosen provider switched), keep the local provider signal in step.
	ui.Watch(a.twoFactor.Get, func(p *twoFactorPending, _ *twoFactorPending) {
		if p == nil {
			return
		}
		list := supportedTwoFactorProviders(p.Providers)
		cur := provider.Peek()
		if p.Provider != "" && slices.Contains(list, p.Provider) && cur == "" {
			provider.Set(p.Provider)
			return
		}
		if cur == "" || !slices.Contains(list, cur) {
			if len(list) > 0 {
				provider.Set(list[0])
			}
		}
	})

	switchProvider := func(next string) {
		if a.loggingIn.Peek() || provider.Peek() == next {
			return
		}
		provider.Set(next)
		code.Set("")
		codeErr.Set("")
		duoManualOpen.Set(false)
		duoCallback.Set("")
		webAuthnManualOpen.Set(false)
		webAuthnCallback.Set("")
		a.authErr.Set("")
		a.cancelTwoFactorWaits()
		if cur := a.twoFactor.Peek(); cur != nil {
			cp := *cur
			cp.Provider = next
			cp.DuoOpened = false
			cp.DuoWaiter = 0
			cp.WebAuthnOpened = false
			cp.WebAuthnWaiter = 0
			a.twoFactor.Set(&cp)
		}
	}

	submit := func() {
		codeErr.Set("")
		cur := provider.Peek()
		if !twoFactorIsCodeProvider(cur) {
			return
		}
		if strings.TrimSpace(code.Peek()) == "" {
			codeErr.Set(locales.TwoFactorErrCodeRequired())
			return
		}
		a.submitTwoFactor(cur, code.Peek(), a.twoFactorRemember.Peek())
	}

	pending := a.twoFactor.Get
	providers := func() []string {
		p := pending()
		if p == nil {
			return nil
		}
		return supportedTwoFactorProviders(p.Providers)
	}
	hasProviders := func() bool { return len(providers()) > 0 }
	selectedIssue := func() string {
		p := pending()
		return twoFactorProviderIssue(p, provider.Get())
	}

	a.authShell(356, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(locales.TwoFactorTitle()).Style(authTitle)
		})
		ui.Text(func() string {
			p := pending()
			if p == nil {
				return ""
			}
			switch provider.Get() {
			case bitwarden.TwoFactorEmail:
				if p.Sent {
					if p.EmailHint != "" {
						return locales.TwoFactorEmailSentHint(p.EmailHint)
					}
					return locales.TwoFactorEmailSent()
				}
				return locales.TwoFactorEmailSubtitle()
			case bitwarden.TwoFactorRecoveryCode:
				return locales.TwoFactorRecoverySubtitle()
			case bitwarden.TwoFactorYubiKey:
				return locales.TwoFactorYubiKeySubtitle()
			case bitwarden.TwoFactorDuo:
				if issue := selectedIssue(); issue != "" {
					return issue
				}
				if p.DuoOpened {
					return locales.TwoFactorDuoWaiting()
				}
				if p.DuoAuthURL == "" {
					return locales.TwoFactorDuoLegacySubtitle()
				}
				return locales.TwoFactorDuoSubtitle()
			case bitwarden.TwoFactorWebAuthn:
				if issue := selectedIssue(); issue != "" {
					return issue
				}
				if p.WebAuthnOpened {
					return locales.TwoFactorWebAuthnWaiting()
				}
				return locales.TwoFactorWebAuthnSubtitle()
			default:
				if len(providers()) == 0 {
					return locales.TwoFactorErrNoSupported()
				}
				return locales.TwoFactorAuthenticatorSubtitle()
			}
		}).Style(authSubtitle)

		// Provider switcher, only when the account has more than one
		// method this app can complete.
		ui.Show(func() bool { return len(providers()) > 1 }, func() {
			ui.Row().Style(authSegTrack, s.Wrap(true)).Children(func() {
				for _, p := range providers() {
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if provider.Get() == p {
							return authSegOptOn
						}
						return authSegOpt
					})).Role(ui.RoleButton).Label(twoFactorProviderLabel(p)).Focusable().
						OnClick(func() { switchProvider(p) }).Children(func() {
						ui.Show(func() bool { return provider.Get() == p }, func() {
							ui.Box().Style(authSegPill)
						})
						ui.Text(twoFactorProviderLabel(p))
					})
				}
			})
		})

		ui.Show(hasProviders, func() {
			ui.Column().Style(authForm).Children(func() {
				ui.Show(func() bool { return twoFactorIsCodeProvider(provider.Get()) }, func() {
					ui.Field(locales.TwoFactorCodeLabel(), func() {
						ui.TextInput(code).
							Placeholder(func() string { return twoFactorCodePlaceholder(provider.Get()) }).
							OnSubmit(submit).
							OnChange(func() {
								codeErr.Set("")
								a.authErr.Set("")
							}).
							Style(authInputMono).
							AutoFocus()
					}).Error(func() string { return codeErr.Get() })

					// The email provider sends the code on request (the token
					// endpoint only challenges; it does not mail the code).
					ui.Show(func() bool { return provider.Get() == bitwarden.TwoFactorEmail }, func() {
						ui.Row().Style(authAlt).Children(func() {
							ui.Row().Style(s.Dynamic(func() s.Attr {
								if a.twoFactorSending.Get() {
									return s.Of(authMuted, s.Opacity(0.6))
								}
								return authMuted
							})).Role(ui.RoleButton).Label(func() string {
								if a.twoFactorSending.Get() {
									return locales.TwoFactorSending()
								}
								return locales.TwoFactorSendCode()
							}).Focusable().OnClick(func() {
								if !a.twoFactorSending.Peek() {
									a.sendTwoFactorEmail()
								}
							}).Children(func() {
								ui.Text(func() string {
									if a.twoFactorSending.Get() {
										return locales.TwoFactorSending()
									}
									return locales.TwoFactorSendCode()
								}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
							})
						})
					})
				})

				// Duo: the prompt lives in the system browser. If the deep
				// link does not return to the app, a pasted callback URL
				// completes the same exchange.
				ui.Show(func() bool { return provider.Get() == bitwarden.TwoFactorDuo }, func() {
					ui.Show(func() bool { return !duoManualOpen.Get() }, func() {
						ui.Row().Style(authAlt).Children(func() {
							ui.Link(locales.TwoFactorDuoUseCallback(), "").OnClick(func() {
								duoManualOpen.Set(true)
								a.authErr.Set("")
							}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
						})
					})
					ui.Show(func() bool { return duoManualOpen.Get() }, func() {
						ui.Field(locales.TwoFactorDuoCallbackLabel(), func() {
							ui.TextInput(duoCallback).
								Placeholder(locales.TwoFactorDuoCallbackPlaceholder()).
								OnSubmit(func() { a.submitDuoCallbackInput(duoCallback.Peek()) }).
								OnChange(func() { a.authErr.Set("") }).
								Style(authInputMono)
						})
						ui.Row().Style(authAlt).Children(func() {
							ui.Link(locales.TwoFactorDuoCallbackSubmit(), "").OnClick(func() {
								a.submitDuoCallbackInput(duoCallback.Peek())
							}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
						})
					})
				})

				// WebAuthn: the server-hosted connector returns through the
				// same deep-link mechanism; a pasted callback URL or
				// assertion is the fallback when the scheme is taken.
				ui.Show(func() bool { return provider.Get() == bitwarden.TwoFactorWebAuthn }, func() {
					ui.Show(func() bool { return !webAuthnManualOpen.Get() }, func() {
						ui.Row().Style(authAlt).Children(func() {
							ui.Link(locales.TwoFactorWebAuthnUseCallback(), "").OnClick(func() {
								webAuthnManualOpen.Set(true)
								a.authErr.Set("")
							}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
						})
					})
					ui.Show(func() bool { return webAuthnManualOpen.Get() }, func() {
						ui.Field(locales.TwoFactorWebAuthnCallbackLabel(), func() {
							ui.TextInput(webAuthnCallback).
								Placeholder(locales.TwoFactorWebAuthnCallbackPlaceholder()).
								OnSubmit(func() { a.submitWebAuthnCallbackInput(webAuthnCallback.Peek()) }).
								OnChange(func() { a.authErr.Set("") }).
								Style(authInputMono)
						})
						ui.Row().Style(authAlt).Children(func() {
							ui.Link(locales.TwoFactorWebAuthnCallbackSubmit(), "").OnClick(func() {
								a.submitWebAuthnCallbackInput(webAuthnCallback.Peek())
							}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
						})
					})
				})

				ui.Checkbox(a.twoFactorRemember, locales.TwoFactorRemember()).Style(s.FontSize(12.5))
			})
		})

		a.authErrorLine()

		ui.Show(hasProviders, func() {
			ui.PrimaryButton(func() string {
				if a.loggingIn.Get() {
					return locales.TwoFactorVerifying()
				}
				switch provider.Get() {
				case bitwarden.TwoFactorDuo:
					if p := pending(); p != nil && p.DuoOpened {
						return locales.TwoFactorDuoOpenAgain()
					}
					return locales.TwoFactorDuoOpen()
				case bitwarden.TwoFactorWebAuthn:
					if p := pending(); p != nil && p.WebAuthnOpened {
						return locales.TwoFactorWebAuthnOpenAgain()
					}
					return locales.TwoFactorWebAuthnOpen()
				}
				return locales.TwoFactorVerify()
			}).Style(authSubmit).OnClick(func() {
				if a.loggingIn.Peek() {
					return
				}
				switch provider.Peek() {
				case bitwarden.TwoFactorDuo:
					a.openDuoNow()
				case bitwarden.TwoFactorWebAuthn:
					a.openWebAuthnNow()
				default:
					submit()
				}
			})
		})

		ui.Show(func() bool {
			return provider.Get() == bitwarden.TwoFactorDuo || provider.Get() == bitwarden.TwoFactorWebAuthn
		}, func() {
			ui.Row().Style(authAlt).Children(func() {
				ui.Link(locales.TwoFactorRetry(), "").OnClick(func() {
					if !a.loggingIn.Peek() {
						a.retryTwoFactor()
					}
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
			})
		})

		ui.Row().Style(authAlt).Children(func() {
			ui.Link(locales.TwoFactorBack(), "").OnClick(func() {
				a.clearTwoFactor()
			}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}
