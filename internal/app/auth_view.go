package app

import (
	"strings"
	"time"
	"unicode/utf8"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The auth screens' Apple Atelier styling: a pure, borderless, quiet native
// macOS canvas centered on the Vanguard mark and clean white form controls,
// with zero marketing copy or decorative chrome.
var (
	authRoot = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(cDetailBg),
	)
	authBar    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(46), s.NoShrink(true))
	authScroll = s.Of(s.Grow(1), s.Basis(0), s.Width(s.Fill))
	authCenter = s.Of(
		s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(0, 28, 36, 28),
	)
	authWrap = s.Of(
		s.Width(s.Fill), s.MaxWidth(356), s.Gap(22), s.Align(s.Center),
		s.Enter(s.Opacity(0), s.Y(8)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond}, Opacity: true, Pose: true}),
	)

	authMark = s.Of(
		s.Width(48), s.Height(48), s.Radius(14),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(cAccent),
		s.Shadow(
			s.BoxShadow{Y: 2, Blur: 6, Color: cAccent.Alpha(0.24)},
			s.BoxShadow{Y: 10, Blur: 24, Color: cAccent.Alpha(0.16)},
		),
	)
	authTitle      = s.Of(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.TextAlign(s.Center))
	authSubtitle   = s.Of(s.FontSize(13), s.TextColor(cTextSecondary), s.TextAlign(s.Center))
	authServerPill = s.Of(
		s.FontSize(11.5), s.Font("SF Mono"), s.TextColor(cTextMuted),
		s.Padding(3, 10), s.Radius(99),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	authHintPill = s.Of(
		s.FontSize(12), s.TextColor(cTextSecondary),
		s.Padding(6, 12), s.Radius(8), s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder), s.TextAlign(s.Center),
	)

	authForm  = s.Of(s.Width(s.Fill), s.Gap(13))
	authInput = s.Of(
		s.Height(40), s.FontSize(13.5), s.Padding(8, 12), s.Radius(10),
		s.Background(cCardBg),
		s.BorderWidth(1), s.BorderColor(cInputBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.03)}),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.5))),
		s.Focused(s.BorderColor(cInputBorderFocus), s.Background(cCardBg)),
	)
	authInputMono = s.Of(authInput, s.Height(38), s.Font("SF Mono"), s.FontSize(12.5))
	// authEye is the show/hide button inside a password field, flush right.
	authEye = s.Of(
		s.Position(s.Absolute), s.Right(6), s.Top(6), s.Bottom(6),
		s.Width(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
		s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	authSubmit = s.Of(
		s.Width(s.Fill), s.Height(42), s.Radius(10),
		s.FontSize(14), s.FontWeight(s.Semibold),
		s.Background(cAccent), s.TextColor(cAccentText),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: cAccent.Alpha(0.22)}),
		s.Hover(s.Background(cAccentHover)),
		uiColorFast,
	)
	authTouchIDBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
		s.Width(s.Fill), s.Height(40), s.Radius(10),
		s.FontSize(13.5), s.FontWeight(s.Medium),
		s.Background(cCardBg), s.TextColor(cTextPrimary),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.04)}),
		s.Hover(s.Background(cHoverBg), s.BorderColor(cInputBorderFocus.Alpha(0.45))),
		uiColorFast,
	)
	authBioErr = s.Of(
		s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.Danger),
		s.LineHeight(1.4), s.TextAlign(s.Center), s.Wrap(true),
		s.Enter(s.Opacity(0), s.Y(-3)),
		uiFadeFast,
	)
	authAlt   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5))
	authMuted = s.Of(s.FontSize(12.5), s.TextColor(cTextMuted))

	// The two-step verification screen's provider switcher: a quiet
	// segmented control over the auth surface.
	authSegTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.NoShrink(true),
		s.Padding(2), s.Radius(8), s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	authSegOpt = s.Of(
		s.Height(26), s.Padding(0, 11), s.Radius(6), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	authSegOptOn = s.Of(
		authSegOpt,
		s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
	)
	authSegPill = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(6), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.08)}),
	)

	authAvatar = s.Of(
		s.Width(64), s.Height(64), s.Radius(32), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(15, 23, 42, 0.07)}),
	)
	authAvatarText = s.Of(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(cAccent))
)

// authShell is the quiet full-window frame shared by log-in, sign-up, and
// unlock: draggable top strip, pure borderless surface, centered content.
func (a *app) authShell(maxWidth float32, content func()) {
	bar := ui.Current().TitleBar()
	size := ui.Current().Size()
	ui.Column().Style(authRoot).Children(func() {
		ui.Row().DragWindow().Style(authBar).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Width(bar.Get().Left+12), s.NoShrink(true))
			}))
		})
		ui.ScrollView().Style(authScroll).Children(func() {
			ui.Column().Style(authCenter, s.MinHeight(func() float32 {
				return max(size.Get().Height-46, 0)
			})).Children(func() {
				ui.Column().Style(authWrap, s.MaxWidth(maxWidth)).Children(func() {
					content()
				})
			})
		})
	})
}

func authLogo() {
	ui.Box().Style(authMark).Children(func() {
		ui.Icon(shieldSVG).Style(s.Width(24), s.Height(24), s.TextColor(cAccentText))
	})
}

func (a *app) authServerField(server, serverErr *ui.Signal[string]) {
	f := ui.Field(locales.AuthServerLabel(), func() {
		ui.TextInput(server).
			Placeholder(defaultServer).
			OnChange(func() { serverErr.Set("") }).
			Style(authInputMono)
	})
	f.Error(func() string { return serverErr.Get() })
}

// eyeLabel names the show/hide button of a password field by what a click
// does.
func eyeLabel(show *ui.Signal[bool]) string {
	if show.Get() {
		return locales.AuthHidePassword()
	}
	return locales.AuthShowPassword()
}

// pinEyeLabel names the show/hide button of a PIN field.
func pinEyeLabel(show *ui.Signal[bool]) string {
	if show.Get() {
		return locales.AuthHidePIN()
	}
	return locales.AuthShowPIN()
}

// authField is a labelled single-line field of an auth form: the label,
// the input with its placeholder, and its error below. focus gives the
// input the keyboard as the form opens; submit runs on Enter. A nil err
// leaves the field with no error line.
func (a *app) authField(label string, value *ui.Signal[string], placeholder string, err *ui.Signal[string], focus bool, submit func()) ui.Element {
	var el ui.Element
	f := ui.Field(label, func() {
		in := ui.TextInput(value).Placeholder(placeholder)
		if submit != nil {
			in.OnSubmit(submit)
		}
		if err != nil {
			in.OnChange(func() { err.Set("") })
		}
		el = in.Style(authInput)
		if focus {
			el.AutoFocus()
		}
	})
	if err != nil {
		f.Error(func() string { return err.Get() })
	}
	return el
}

// passwordField is a password input with an eye button inside it that
// shows and hides what was typed, and its error below.
func (a *app) passwordField(label string, value *ui.Signal[string], placeholder string, err *ui.Signal[string], show *ui.Signal[bool], focus bool, submit func()) ui.Element {
	return a.secretField(label, value, placeholder, err, show, eyeLabel, focus, submit)
}

func (a *app) secretField(label string, value *ui.Signal[string], placeholder string, err *ui.Signal[string], show *ui.Signal[bool], toggleLabel func(*ui.Signal[bool]) string, focus bool, submit func()) ui.Element {
	var el ui.Element
	ui.Field(label, func() {
		ui.Box().Style(s.Width(s.Fill)).Children(func() {
			in := ui.TextInput(value).
				Placeholder(placeholder).
				Password(func() bool { return !show.Get() })
			if submit != nil {
				in.OnSubmit(submit)
			}
			in.OnChange(func() { err.Set("") })
			el = in.Style(authInput, s.PaddingRight(38))
			if focus {
				el.AutoFocus()
			}
			ui.Box().Style(authEye).
				Role(ui.RoleButton).
				Tooltip(func() string { return toggleLabel(show) }).
				Label(func() string { return toggleLabel(show) }).
				Focusable().
				OnClick(func() { show.Set(!show.Peek()) }).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if show.Get() {
							return eyeOffSVG
						}
						return eyeSVG
					}).Style(s.Width(15), s.Height(15))
				})
		})
	}).Error(func() string { return err.Get() })
	return el
}

// strengthMeter is the sign-up form's password strength: four bars and a
// word, shown while the password has something in it.
func (a *app) strengthMeter(pw *ui.Signal[string]) {
	ui.Show(func() bool { return pw.Get() != "" }, func() {
		score := func() int { return passwordScore(pw.Get()) }
		ui.Column().Style(
			s.Gap(5), s.Padding(0, 1, 0, 0),
			s.Enter(s.Opacity(0), s.Y(-3)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
				for i := range 4 {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						base := s.Of(s.Height(4), s.Grow(1), s.Basis(0), s.Radius(2), uiColorFast)
						if i <= score() {
							return s.Of(base, s.Background(passwordScoreColor(score())))
						}
						return s.Of(base, s.Background(s.Palette.Border))
					}))
				}
			})
			ui.Text(func() string {
				return locales.AuthStrength(passwordScoreLabel(score()))
			}).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(passwordScoreColor(score())), uiColorFast)
			}))
		})
	})
}

// loginView is the log-in screen (and the Add Account screen when adding
// another account while already signed in): server, email, master password,
// remember-me, "continue adding another account" for multi-account onboarding,
// and create-account / back-to-vault links.
func (a *app) loginView() {
	adding := a.addAccountOpen != nil && a.addAccountOpen.Peek()
	initialEmail := a.savedEmail
	if adding {
		initialEmail = ""
	}
	email := ui.NewSignal(initialEmail)
	password := ui.NewSignal("")
	server := ui.NewSignal(a.serverAddr())
	remember := ui.NewSignal(a.rememberEmail)
	keepAdding := ui.NewSignal(a.addAccountContinue != nil && a.addAccountContinue.Peek())
	show := ui.NewSignal(false)
	emailErr := ui.NewSignal("")
	pwErr := ui.NewSignal("")
	serverErr := ui.NewSignal("")

	// When a continuous multi-account login succeeds, clear email & password
	// so the next account can be entered right away.
	ui.Watch(func() int { return len(a.addAccountAdded.Get()) }, func(n, prev int) {
		if n > prev {
			email.Set("")
			password.Set("")
			emailErr.Set("")
			pwErr.Set("")
		}
	})

	submit := func() {
		e := strings.TrimSpace(email.Peek())
		pw := password.Peek()
		srv, srvOK := normalizeServer(server.Peek())
		ok := true
		switch {
		case e == "":
			emailErr.Set(locales.AuthErrEmailRequired())
			ok = false
		case !validEmail(e):
			emailErr.Set(locales.AuthErrEmailInvalid())
			ok = false
		default:
			emailErr.Set("")
		}
		if pw == "" {
			pwErr.Set(locales.AuthErrPasswordRequired())
			ok = false
		} else {
			pwErr.Set("")
		}
		switch {
		case strings.TrimSpace(server.Peek()) == "":
			serverErr.Set(locales.AuthErrServerRequired())
			ok = false
		case !srvOK:
			serverErr.Set(locales.AuthErrServerInvalid())
			ok = false
		default:
			serverErr.Set("")
		}
		if !ok {
			return
		}
		if a.addAccountContinue != nil {
			a.addAccountContinue.Set(keepAdding.Peek())
		}
		if !adding {
			a.rememberEmail = remember.Peek()
			if a.rememberEmail {
				a.savedEmail = e
			} else {
				a.savedEmail = ""
			}
		}
		if !a.online {
			a.signIn(displayName(e), e, pw, "", srv)
			return
		}
		a.authErr.Set("")
		a.remoteSignIn(e, pw, srv)
	}

	a.authShell(356, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(func() string {
				if a.addAccountOpen != nil && a.addAccountOpen.Get() {
					return locales.AccountAddTitle()
				}
				return locales.AuthLoginTitle(locales.AppName())
			}).Style(authTitle)
		})
		ui.Show(func() bool { return len(a.addAccountAdded.Get()) > 0 }, func() {
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(8, 12), s.Radius(10), s.Gap(4),
				s.Background(cSuccessSoft), s.BorderWidth(1), s.BorderColor(cSuccess.Alpha(0.25)),
			).Children(func() {
				ui.Text(func() string {
					return locales.AccountAddedCount(len(a.addAccountAdded.Get()))
				}).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cSuccess))
				ui.Text(func() string {
					return strings.Join(a.addAccountAdded.Get(), " · ")
				}).Style(s.FontSize(11.5), s.TextColor(cTextSecondary), s.Wrap(true))
			})
		})
		ui.Column().Style(authForm).Children(func() {
			var pwEl ui.Element
			a.authServerField(server, serverErr)
			a.authField(locales.AuthEmailLabel(), email, "you@example.com", emailErr, true, func() { pwEl.Focus() })
			pwEl = a.passwordField(locales.AuthMasterPasswordLabel(), password, locales.AuthMasterPasswordLabel(), pwErr, show, false, submit)
			if !adding {
				ui.Checkbox(remember, locales.AuthRememberEmail()).Style(s.FontSize(12.5))
			}
			ui.Checkbox(keepAdding, locales.AccountContinueAdding()).Style(s.FontSize(12.5))
		})
		a.authErrorLine()
		ui.PrimaryButton(func() string {
			if a.loggingIn.Get() {
				return locales.AuthLoggingIn()
			}
			if keepAdding.Get() {
				return locales.AccountSignInAndAddAnother()
			}
			return locales.AuthLoginButton()
		}).Style(authSubmit).OnClick(func() {
			if !a.loggingIn.Peek() {
				submit()
			}
		})
		if a.online {
			ui.Row().Style(authTouchIDBtn).
				Role(ui.RoleButton).
				Label(locales.DeviceLoginButton()).
				Focusable().
				OnClick(func() {
					if a.loggingIn.Peek() {
						return
					}
					e := strings.TrimSpace(email.Peek())
					srv, srvOK := normalizeServer(server.Peek())
					ok := true
					switch {
					case e == "":
						emailErr.Set(locales.AuthErrEmailRequired())
						ok = false
					case !validEmail(e):
						emailErr.Set(locales.AuthErrEmailInvalid())
						ok = false
					default:
						emailErr.Set("")
					}
					switch {
					case strings.TrimSpace(server.Peek()) == "":
						serverErr.Set(locales.AuthErrServerRequired())
						ok = false
					case !srvOK:
						serverErr.Set(locales.AuthErrServerInvalid())
						ok = false
					default:
						serverErr.Set("")
					}
					pwErr.Set("")
					if !ok {
						return
					}
					if a.addAccountContinue != nil {
						a.addAccountContinue.Set(keepAdding.Peek())
					}
					if !adding {
						a.rememberEmail = remember.Peek()
						if a.rememberEmail {
							a.savedEmail = e
						} else {
							a.savedEmail = ""
						}
					}
					a.authErr.Set("")
					a.startDeviceLogin(e, srv)
				}).
				Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(15), s.Height(15), s.TextColor(cAccent), s.NoShrink(true))
					ui.Text(locales.DeviceLoginButton())
				})
			ui.Row().Style(authTouchIDBtn).
				Role(ui.RoleButton).
				Label(locales.SsoLoginButton()).
				Focusable().
				OnClick(func() {
					if a.loggingIn.Peek() {
						return
					}
					e := strings.TrimSpace(email.Peek())
					srv, srvOK := normalizeServer(server.Peek())
					ok := true
					if e != "" && !validEmail(e) {
						emailErr.Set(locales.AuthErrEmailInvalid())
						ok = false
					} else {
						emailErr.Set("")
					}
					switch {
					case strings.TrimSpace(server.Peek()) == "":
						serverErr.Set(locales.AuthErrServerRequired())
						ok = false
					case !srvOK:
						serverErr.Set(locales.AuthErrServerInvalid())
						ok = false
					default:
						serverErr.Set("")
					}
					pwErr.Set("")
					if !ok {
						return
					}
					if a.addAccountContinue != nil {
						a.addAccountContinue.Set(keepAdding.Peek())
					}
					if !adding && e != "" {
						a.rememberEmail = remember.Peek()
						if a.rememberEmail {
							a.savedEmail = e
						} else {
							a.savedEmail = ""
						}
					}
					a.authErr.Set("")
					a.beginSSO(e, srv)
				}).
				Children(func() {
					ui.Icon(orgSVG).Style(s.Width(15), s.Height(15), s.TextColor(cAccent), s.NoShrink(true))
					ui.Text(locales.SsoLoginButton())
				})
		}
		if adding {
			ui.Row().Style(authAlt, s.Gap(12)).Children(func() {
				ui.Link(func() string {
					if len(a.addAccountAdded.Get()) > 0 {
						return locales.AccountDoneAdding()
					}
					return locales.AccountBackToVault()
				}, "").OnClick(func() {
					a.addAccountContinue.Set(false)
					a.closeAddAccountDialog()
					if len(a.slots) > 1 {
						a.selectAllAccounts()
					}
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
			})
		} else {
			ui.Show(func() bool { return len(a.slots) > 0 }, func() {
				ui.Row().Style(authAlt).Children(func() {
					ui.Link(locales.AccountBackToVault(), "").OnClick(func() {
						if len(a.slots) > 1 {
							a.selectAllAccounts()
						} else if len(a.slots) == 1 {
							a.projectSlot(a.slots[0])
						}
						a.screen.Set(screenVault)
						a.syncFileMenuState()
					}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				})
			})
			ui.Row().Style(authAlt).Children(func() {
				ui.Text(locales.AuthNewToApp(locales.AppName())).Style(authMuted)
				ui.Link(locales.AuthCreateAccountLink(), "").OnClick(func() { a.screen.Set(screenRegister) }).
					Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
			})
		}
	})
}

// registerView is the sign-up screen: the name, email, master password
// with its strength meter, a confirmation, an optional hint, and the link
// back to log in.
func (a *app) registerView() {
	name := ui.NewSignal("")
	email := ui.NewSignal("")
	password := ui.NewSignal("")
	confirm := ui.NewSignal("")
	hint := ui.NewSignal("")
	server := ui.NewSignal(a.serverAddr())
	showPw := ui.NewSignal(false)
	showConfirm := ui.NewSignal(false)
	nameErr := ui.NewSignal("")
	emailErr := ui.NewSignal("")
	pwErr := ui.NewSignal("")
	confirmErr := ui.NewSignal("")
	serverErr := ui.NewSignal("")

	submit := func() {
		n := strings.TrimSpace(name.Peek())
		e := strings.TrimSpace(email.Peek())
		pw := password.Peek()
		cf := confirm.Peek()
		srv, srvOK := normalizeServer(server.Peek())
		ok := true
		if n == "" {
			nameErr.Set(locales.AuthErrNameRequired())
			ok = false
		} else {
			nameErr.Set("")
		}
		switch {
		case e == "":
			emailErr.Set(locales.AuthErrEmailRequired())
			ok = false
		case !validEmail(e):
			emailErr.Set(locales.AuthErrEmailInvalid())
			ok = false
		default:
			emailErr.Set("")
		}
		switch {
		case pw == "":
			pwErr.Set(locales.AuthErrPasswordChoose())
			ok = false
		case utf8.RuneCountInString(pw) < 8:
			pwErr.Set(locales.AuthErrPasswordShort())
			ok = false
		default:
			pwErr.Set("")
		}
		switch {
		case cf == "":
			confirmErr.Set(locales.AuthErrConfirmRequired())
			ok = false
		case cf != pw:
			confirmErr.Set(locales.AuthErrPasswordMismatch())
			ok = false
		default:
			confirmErr.Set("")
		}
		switch {
		case strings.TrimSpace(server.Peek()) == "":
			serverErr.Set(locales.AuthErrServerRequired())
			ok = false
		case !srvOK:
			serverErr.Set(locales.AuthErrServerInvalid())
			ok = false
		default:
			serverErr.Set("")
		}
		if !ok {
			return
		}
		a.rememberEmail = false
		a.savedEmail = ""
		if !a.online {
			a.signIn(n, e, pw, strings.TrimSpace(hint.Peek()), srv)
			return
		}
		a.authErr.Set("")
		a.remoteRegister(n, e, pw, strings.TrimSpace(hint.Peek()), srv)
	}

	a.authShell(400, func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			authLogo()
			ui.Text(locales.AuthRegisterTitle()).Style(authTitle)
		})
		ui.Column().Style(authForm).Children(func() {
			a.authServerField(server, serverErr)
			ui.Row().Style(dlgRow).Children(func() {
				ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
					a.authField(locales.AuthNameLabel(), name, locales.AuthNamePlaceholder(), nameErr, true, nil)
				})
				ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
					a.authField(locales.AuthEmailLabel(), email, "you@example.com", emailErr, false, nil)
				})
			})
			ui.Row().Style(dlgRow).Children(func() {
				ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
					a.passwordField(locales.AuthMasterPasswordLabel(), password, locales.AuthMasterPasswordLabel(), pwErr, showPw, false, nil)
				})
				ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
					a.passwordField(locales.AuthConfirmPasswordLabel(), confirm, locales.AuthConfirmPasswordLabel(), confirmErr, showConfirm, false, submit)
				})
			})
			a.strengthMeter(password)
			a.authField(locales.AuthMasterPasswordHintLabel(), hint, locales.AuthMasterPasswordHintPlaceholder(), nil, false, nil)
		})
		a.authErrorLine()
		ui.PrimaryButton(func() string {
			if a.loggingIn.Get() {
				return locales.AuthCreatingAccount()
			}
			return locales.AuthCreateAccountButton()
		}).Style(authSubmit).OnClick(func() {
			if !a.loggingIn.Peek() {
				submit()
			}
		})
		ui.Row().Style(authAlt).Children(func() {
			ui.Text(locales.AuthAlreadyHaveAccount()).Style(authMuted)
			ui.Link(locales.AuthLoginLink(), "").OnClick(func() { a.screen.Set(screenLogin) }).
				Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}

// authErrorLine is the server's error under the form, shown only when
// there is one.
func (a *app) authErrorLine() {
	ui.Show(func() bool { return a.authErr.Get() != "" }, func() {
		ui.Text(func() string { return a.authErr.Get() }).Style(
			s.FontSize(12), s.TextColor(s.Palette.Danger), s.LineHeight(1.4),
			s.Enter(s.Opacity(0), s.Y(-3)),
			uiFadeFast,
		)
	})
}

// lockedView is the unlock screen: who the vault is open for, PIN or master
// password input, optional Touch ID, and the way out to another account.
func (a *app) lockedView() {
	password := ui.NewSignal("")
	pin := ui.NewSignal("")
	showPw := ui.NewSignal(false)
	showPIN := ui.NewSignal(false)
	pwErr := ui.NewSignal("")
	pinErr := ui.NewSignal("")
	preferPassword := ui.NewSignal(false)

	usePIN := func() bool {
		return a.pinCanUnlock.Get() && !preferPassword.Get()
	}
	ssoOnlyUnlock := func() bool {
		if sl := a.activeSlotTracked(); sl != nil && sl.Session != nil {
			return sl.Session.NoMasterPassword
		}
		return a.session != nil && a.session.NoMasterPassword
	}

	submitPassword := func() {
		if a.unlocking.Peek() {
			return
		}
		pw := password.Peek()
		if pw == "" {
			pwErr.Set(locales.AuthErrPasswordRequired())
			return
		}
		if a.session == nil {
			if !a.unlock(pw) {
				pwErr.Set(locales.AuthErrWrongPassword())
				password.Set("")
				return
			}
			pwErr.Set("")
			return
		}
		pwErr.Set("")
		a.remoteUnlock(pw, func(msg string) {
			pwErr.Set(msg)
			password.Set("")
		})
	}

	submitPIN := func() {
		if a.unlocking.Peek() {
			return
		}
		p := pin.Peek()
		if p == "" {
			pinErr.Set(locales.AuthPINErrRequired())
			return
		}
		pinErr.Set("")
		a.remoteUnlockWithPIN(p, func(msg string) {
			pinErr.Set(msg)
			pin.Set("")
		})
	}

	submit := func() {
		if a.pinCanUnlock.Peek() && !preferPassword.Peek() {
			submitPIN()
			return
		}
		submitPassword()
	}

	name := a.account.Name
	if name == "" {
		name = a.user.Name
	}
	email := a.account.Email
	if email == "" {
		email = a.user.Email
	}
	initial := "?"
	if r, _ := utf8.DecodeRuneInString(name); r != utf8.RuneError {
		initial = strings.ToUpper(string(r))
	}

	a.authShell(368, func() {
		// When multiple accounts are signed in, offer a quiet switcher strip
		// right on the lock screen so the user can choose which account to
		// unlock or jump back to an already unlocked account.
		ui.Show(a.hasMultipleAccounts, func() {
			ui.Row().Style(authSegTrack, s.Wrap(true)).Children(func() {
				ui.For(func() []*accountSlot {
					a.accountsRev.Get()
					return a.slots
				}, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
					chosen := func() bool { return a.activeAccountID.Get() == sl.ID }
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if chosen() {
							return authSegOptOn
						}
						return authSegOpt
					})).Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
						OnClick(func() {
							password.Set("")
							pin.Set("")
							pwErr.Set("")
							pinErr.Set("")
							a.switchAccount(sl.ID)
						}).Children(func() {
						ui.Show(chosen, func() {
							ui.Box().Style(authSegPill)
						})
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()))
							ui.Text(sl.displayLabel()).Style(s.SingleLine(true))
						})
					})
				})
			})
		})
		ui.Column().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(authAvatar).Children(func() {
				ui.Text(func() string {
					if sl := a.activeSlotTracked(); sl != nil {
						if r, _ := utf8.DecodeRuneInString(sl.displayLabel()); r != utf8.RuneError {
							return strings.ToUpper(string(r))
						}
					}
					return initial
				}).Style(authAvatarText)
			})
			ui.Text(locales.AuthUnlockTitle()).Style(authTitle)
			ui.Text(func() string {
				if sl := a.activeSlotTracked(); sl != nil {
					return sl.Account.Name + " · " + sl.Account.Email
				}
				return name + " · " + email
			}).Style(authSubtitle)
			ui.Text(func() string {
				if sl := a.activeSlotTracked(); sl != nil {
					return sl.host()
				}
				return serverHost(a.serverAddr())
			}).Style(authServerPill)
			ui.Show(func() bool {
				h := a.account.Hint
				if sl := a.activeSlotTracked(); sl != nil {
					h = sl.Account.Hint
				}
				return h != "" && !usePIN()
			}, func() {
				ui.Text(func() string {
					h := a.account.Hint
					if sl := a.activeSlotTracked(); sl != nil {
						h = sl.Account.Hint
					}
					return locales.AuthMasterPasswordHint(h)
				}).Style(authHintPill)
			})
		})
		ui.DynamicOn(ssoOnlyUnlock, func(noMP bool) {
			if noMP {
				ui.Text(locales.SsoLockedReauthNote()).Style(authSubtitle, s.Wrap(true))
				ui.PrimaryButton(locales.SsoLockedReauthButton()).Style(authSubmit).OnClick(func() {
					a.beginSSOReauthForSlot(a.activeSlot())
				})
				return
			}
			ui.Column().Style(authForm).Children(func() {
				ui.DynamicOn(usePIN, func(pinMode bool) {
					if pinMode {
						a.secretField(locales.AuthPINLabel(), pin, locales.AuthPINPlaceholder(), pinErr, showPIN, pinEyeLabel, true, submitPIN)
						return
					}
					a.passwordField(locales.AuthMasterPasswordLabel(), password, locales.AuthMasterPasswordLabel(), pwErr, showPw, true, submitPassword)
				})
			})
			ui.PrimaryButton(func() string {
				if a.unlocking.Get() {
					return locales.AuthUnlocking()
				}
				return locales.AuthUnlockButton()
			}).Style(authSubmit).OnClick(submit)
		})
		ui.Show(a.bioCanUnlock.Get, func() {
			ui.Row().Style(authTouchIDBtn).
				Role(ui.RoleButton).
				Label(locales.AuthUnlockWithTouchID()).
				Focusable().
				OnClick(func() { a.triggerBiometricUnlock() }).
				Children(func() {
					ui.Icon(touchIDSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent), s.NoShrink(true))
					ui.Text(locales.AuthUnlockWithTouchID())
				})
		})
		ui.Show(func() bool { return a.pinErr.Get() != "" }, func() {
			ui.Text(func() string { return a.pinErr.Get() }).Style(authBioErr)
		})
		ui.Show(func() bool { return a.bioErr.Get() != "" }, func() {
			ui.Text(func() string { return a.bioErr.Get() }).Style(authBioErr)
		})
		ui.Row().Style(authAlt, s.Gap(10)).Children(func() {
			ui.Show(a.pinCanUnlock.Get, func() {
				ui.Link(func() string {
					if preferPassword.Get() {
						return locales.AuthUsePIN()
					}
					return locales.AuthUseMasterPassword()
				}, "").OnClick(func() {
					pwErr.Set("")
					pinErr.Set("")
					a.pinErr.Set("")
					preferPassword.Set(!preferPassword.Peek())
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				ui.Text("·").Style(authMuted)
			})
			ui.Show(func() bool { return len(a.unlockedSlots()) > 0 }, func() {
				ui.Link(locales.AccountBackToUnlocked(), "").OnClick(func() {
					if len(a.slots) > 1 {
						a.selectAllAccounts()
					} else if unlocked := a.unlockedSlotsPeek(); len(unlocked) > 0 {
						a.switchAccount(unlocked[0].ID)
					}
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				ui.Text("·").Style(authMuted)
			})
			ui.Link(locales.AuthLogOutLink(), "").OnClick(func() { a.signOut() }).
				Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})

	if a.canBiometricUnlock() {
		a.after(120*time.Millisecond, a.maybeAutoPromptTouchID)
	}
}
