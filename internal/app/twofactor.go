package app

import (
	"context"
	"strings"
	"vanguard/internal/bitwarden"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// twoFactorPending is a sign-in waiting on its second step: the account
// and credentials the password grant used (so the retry needs nothing
// typed again), and the providers the server listed. It is held in app's
// twoFactor signal while the verification-code screen shows, and cleared
// when the sign-in finishes or the user goes back.
type twoFactorPending struct {
	Server   string
	Email    string
	Password string
	// Providers are the provider ids the server listed: "0" authenticator
	// app, "1" email, "8" recovery code, plus any this app cannot finish
	// (Duo, YubiKey, WebAuthn), which only leave the app saying so.
	Providers []string
	// EmailHint is the masked address an email code goes to, when known.
	EmailHint string
	// Provider is the provider chosen on the code screen; empty picks the
	// first one this app supports.
	Provider string
	// CodeSent remembers that an email code was requested for this
	// challenge, so the button reads "Send again".
	CodeSent bool
	// SentOnce is set once the code for this challenge was emailed, so the
	// send button is not pressed twice by accident.
	Sent bool
}

// supportedTwoFactorProviders returns the supported providers present in
// the server's list, in a stable order: authenticator, email, recovery.
func supportedTwoFactorProviders(providers []string) []string {
	var out []string
	for _, want := range []string{bitwarden.TwoFactorAuthenticator, bitwarden.TwoFactorEmail, bitwarden.TwoFactorRecoveryCode} {
		for _, p := range providers {
			if p == want {
				out = append(out, want)
				break
			}
		}
	}
	return out
}

// twoFactorProviderLabel names a provider id in the language the app
// shows.
func twoFactorProviderLabel(provider string) string {
	switch provider {
	case bitwarden.TwoFactorAuthenticator:
		return locales.TwoFactorAuthenticator()
	case bitwarden.TwoFactorEmail:
		return locales.TwoFactorEmail()
	case bitwarden.TwoFactorRecoveryCode:
		return locales.TwoFactorRecovery()
	}
	return provider
}

// twoFactorCodePlaceholder is the placeholder of the code field for the
// chosen provider.
func twoFactorCodePlaceholder(provider string) string {
	if provider == bitwarden.TwoFactorRecoveryCode {
		return locales.TwoFactorRecoveryPlaceholder()
	}
	return locales.TwoFactorCodePlaceholder()
}

// beginTwoFactor shows the verification-code screen for the challenge the
// server answered the password grant with. The credentials typed on the
// log-in form are kept on the pending value so the retry needs nothing
// typed again.
func (a *app) beginTwoFactor(email, password, server string, ch *bitwarden.TwoFactorChallenge) {
	p := &twoFactorPending{
		Server:    server,
		Email:     email,
		Password:  password,
		Providers: append([]string(nil), ch.Providers...),
		EmailHint: ch.EmailHint,
	}
	if supported := supportedTwoFactorProviders(p.Providers); len(supported) > 0 {
		p.Provider = supported[0]
	}
	a.authErr.Set("")
	a.twoFactor.Set(p)
}

// clearTwoFactor leaves the verification-code screen and returns to the
// log-in form.
func (a *app) clearTwoFactor() {
	a.twoFactor.Set(nil)
	a.authErr.Set("")
}

// submitTwoFactor retries the sign-in with the chosen provider's code.
// On success the vault opens; a wrong code leaves the screen up with the
// server's message under the field.
func (a *app) submitTwoFactor(provider, code string, remember bool) {
	p := a.twoFactor.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	if strings.TrimSpace(code) == "" {
		a.authErr.Set(locales.TwoFactorErrCodeRequired())
		return
	}
	a.loggingIn.Set(true)
	a.authErr.Set("")
	deviceID := a.ensureDeviceID()
	tr := a.transportOptions()
	server, email, password := p.Server, p.Email, p.Password
	ctx := context.Background()
	go func() {
		sess, err := bitwarden.OpenSessionWithTwoFactor(ctx, server, email, password, deviceID, tr, bitwarden.TwoFactorCredentials{
			Provider: provider,
			Code:     strings.TrimSpace(code),
			Remember: remember,
		})
		if err != nil {
			a.post(func() {
				a.loggingIn.Set(false)
				if _, again := bitwarden.IsTwoFactorChallenge(err); again {
					a.authErr.Set(locales.TwoFactorErrWrongCode())
					return
				}
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			a.post(func() {
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer(email, server)
			a.twoFactor.Set(nil)
			a.openRemoteSession(sess, v)
		})
	}()
}

// sendTwoFactorEmail asks the server to email the login code for the
// pending sign-in, so the "email code" provider has a code to enter.
func (a *app) sendTwoFactorEmail() {
	p := a.twoFactor.Peek()
	if p == nil || a.twoFactorSending.Peek() {
		return
	}
	pending := *p
	a.twoFactorSending.Set(true)
	a.authErr.Set("")
	deviceID := a.ensureDeviceID()
	tr := a.transportOptions()
	ctx := context.Background()
	go func() {
		err := bitwarden.SendEmailTwoFactorCode(ctx, pending.Server, pending.Email, pending.Password, deviceID, tr)
		a.post(func() {
			a.twoFactorSending.Set(false)
			if err != nil {
				a.authErr.Set(friendlyAuthError(err))
				return
			}
			if cur := a.twoFactor.Peek(); cur != nil {
				cp := *cur
				cp.Sent = true
				a.twoFactor.Set(&cp)
			}
		})
	}()
}

// twoFactorView is the screen after the log-in form: a code field for the
// chosen provider (authenticator app, emailed code, or recovery code), a
// provider switcher when the account has more than one supported method, a
// "send code" button for the email provider, and a link back to the
// password form.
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
	remember := ui.NewSignal(false)
	codeErr := ui.NewSignal("")

	// When the pending challenge changes (a new one opened, or the chosen
	// provider switched), keep the local provider signal in step.
	ui.Watch(a.twoFactor.Get, func(p *twoFactorPending, _ *twoFactorPending) {
		if p == nil {
			return
		}
		if cur := provider.Peek(); cur == "" || !containsString(supportedTwoFactorProviders(p.Providers), cur) {
			if list := supportedTwoFactorProviders(p.Providers); len(list) > 0 {
				provider.Set(list[0])
			}
		}
	})

	submit := func() {
		codeErr.Set("")
		if strings.TrimSpace(code.Peek()) == "" {
			codeErr.Set(locales.TwoFactorErrCodeRequired())
			return
		}
		a.submitTwoFactor(provider.Peek(), code.Peek(), remember.Peek())
	}

	pending := a.twoFactor.Get
	providers := func() []string {
		p := pending()
		if p == nil {
			return nil
		}
		return supportedTwoFactorProviders(p.Providers)
	}

	a.authShell(356, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(locales.TwoFactorTitle()).Style(authTitle)
		})
		ui.Text(func() string {
			if p := pending(); p != nil {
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
				}
			}
			return locales.TwoFactorAuthenticatorSubtitle()
		}).Style(authSubtitle)

		// Provider switcher, only when the account has more than one
		// method this app can complete.
		ui.Show(func() bool { return len(providers()) > 1 }, func() {
			ui.Row().Style(authSegTrack).Children(func() {
				for _, p := range providers() {
					p := p
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if provider.Get() == p {
							return authSegOptOn
						}
						return authSegOpt
					})).Role(ui.RoleButton).Label(twoFactorProviderLabel(p)).Focusable().
						OnClick(func() {
							provider.Set(p)
							code.Set("")
							codeErr.Set("")
							a.authErr.Set("")
						}).Children(func() {
						ui.Show(func() bool { return provider.Get() == p }, func() {
							ui.Box().Style(authSegPill)
						})
						ui.Text(twoFactorProviderLabel(p))
					})
				}
			})
		})

		ui.Column().Style(authForm).Children(func() {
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

			ui.Checkbox(remember, locales.TwoFactorRemember()).Style(s.FontSize(12.5))
		})

		a.authErrorLine()

		ui.PrimaryButton(func() string {
			if a.loggingIn.Get() {
				return locales.TwoFactorVerifying()
			}
			return locales.TwoFactorVerify()
		}).Style(authSubmit).OnClick(func() {
			if !a.loggingIn.Peek() {
				submit()
			}
		})

		ui.Row().Style(authAlt).Children(func() {
			ui.Link(locales.TwoFactorBack(), "").OnClick(func() {
				a.clearTwoFactor()
			}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
