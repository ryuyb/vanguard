package main

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// authScreen is which screen the window shows: the log-in form, the
// sign-up form, or the vault itself. A vault that is locked shows the
// unlock form in place of its columns.
type authScreen int

const (
	screenLogin authScreen = iota
	screenRegister
	screenVault
)

// defaultServer is the server address a fresh log-in or sign-up form
// starts with: the Bitwarden cloud, as a Bitwarden-compatible client's
// does. The field beside it takes any Vaultwarden or Bitwarden server
// address instead.
const defaultServer = "https://vault.bitwarden.com"

// account is the person the mock vault is open for, as the log-in or
// sign-up form filled it in. MasterPassword is what the unlock form asks
// for: the mock keeps it for the session only. Server is the address of
// the vault's server, as the form entered it.
type account struct {
	Name           string
	Email          string
	MasterPassword string
	Hint           string
	Server         string
}

// The keys the view's DynamicOn switches the four screens by: the log-in
// form, the sign-up form, the open vault, and the locked vault's unlock
// form.
const (
	keyLogin = iota
	keyRegister
	keyVault
	keyLocked
)

// authKey is the screen the window shows. It reads its signals, so the
// view's DynamicOn follows them.
func (a *app) authKey() int {
	switch a.screen.Get() {
	case screenLogin:
		return keyLogin
	case screenRegister:
		return keyRegister
	}
	if a.locked.Get() {
		return keyLocked
	}
	return keyVault
}

// signIn opens the vault for the account on the local seeded vault: the
// window shows the vault's columns, unlocked, at All items with nothing
// chosen. server is the address the form entered; empty keeps the default.
// The server-backed log-in is remoteSignIn.
func (a *app) signIn(name, email, password, hint, server string) {
	server = a.rememberServer(server)
	a.account = account{Name: name, Email: email, MasterPassword: password, Hint: hint, Server: server}
	a.user = user{Name: name, Email: email}
	a.locked.Set(false)
	a.screen.Set(screenVault)
	a.resetVaultView()
}

// resetVaultView puts the vault's filters and dialogs back where a fresh
// visit to the vault starts.
func (a *app) resetVaultView() {
	a.scope.Set(vault.ScopeAll)
	a.folder.Set("")
	a.kind.Set(vault.CipherType(0))
	a.query.Set("")
	a.selected.Set("")
	a.globalQuery.Set("")
	a.globalOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.newOpen.Set(false)
	a.editing.Set(nil)
	a.folderDialog.Set(nil)
	a.confirmOpen.Set(false)
	a.revealed = map[string]*ui.Signal[bool]{}
}

// lock closes the vault behind the unlock form: the master password opens
// it again, and the secrets that were revealed are hidden. A server
// session forgets its keys too, so nothing can be decrypted until the
// master password derives them again.
func (a *app) lock() {
	if a.screen.Peek() != screenVault {
		return
	}
	a.globalOpen.Set(false)
	a.userMenuOpen.Set(false)
	a.newOpen.Set(false)
	a.editing.Set(nil)
	a.folderDialog.Set(nil)
	a.confirmOpen.Set(false)
	a.revealed = map[string]*ui.Signal[bool]{}
	if a.session != nil {
		a.session.dropKeys()
	}
	a.locked.Set(true)
}

// unlock opens the vault again when password is the account's master
// password. A server session re-derives the master key and unwraps the
// user key with it; the local mock compares the password it kept.
func (a *app) unlock(password string) bool {
	if a.session != nil {
		if err := a.session.unlockWith(password); err != nil {
			return false
		}
		a.locked.Set(false)
		a.beginSync()
		return true
	}
	if password != a.account.MasterPassword {
		return false
	}
	a.locked.Set(false)
	return true
}

// signOut closes the vault and returns to the log-in form. What was
// revealed is forgotten, so opening the vault again starts with secrets
// hidden; a server session's push socket is closed and its keys dropped.
func (a *app) signOut() {
	a.stopPush()
	if a.session != nil {
		a.session.dropKeys()
		a.session = nil
	}
	a.locked.Set(false)
	a.screen.Set(screenLogin)
	a.resetVaultView()
}

// serverAddr is the server address the forms start with: the one the
// account last used, or the default before any did.
func (a *app) serverAddr() string {
	if a.server != "" {
		return a.server
	}
	return defaultServer
}

// rememberServer keeps server as the address the next form starts with
// and returns the normalized address: an empty or invalid one falls back
// to what the forms already use.
func (a *app) rememberServer(server string) string {
	if s, ok := normalizeServer(server); ok {
		a.server = s
		return s
	}
	return a.serverAddr()
}

// normalizeServer trims a server address and reports whether it is one:
// an http or https URL with a host and no spaces. Its trailing slashes
// are trimmed.
func normalizeServer(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return strings.TrimRight(s, "/"), true
}

// serverHost is a server address as a line under a name shows it: its
// host, without the scheme or a trailing slash.
func serverHost(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// displayName makes a name from an email address's local part, as a mock
// server that knows nothing else would: "ryuyb@example.com" is "Ryuyb",
// and "ada.lovelace@example.com" is "Ada Lovelace".
func displayName(email string) string {
	local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
	parts := strings.FieldsFunc(local, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '+'
	})
	for i, p := range parts {
		r, n := utf8.DecodeRuneInString(p)
		parts[i] = string(unicode.ToUpper(r)) + p[n:]
	}
	if len(parts) == 0 {
		return "You"
	}
	return strings.Join(parts, " ")
}

// validEmail reports whether s looks like an email address: one @, a
// local part and a domain with a dot in it, and no spaces.
func validEmail(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false
	}
	dot := strings.Index(domain, ".")
	return dot > 0 && dot < len(domain)-1 && !strings.HasSuffix(domain, ".")
}

// passwordScore rates a master password from 0 (weak) to 4 (fantastic)
// for the sign-up form's meter: its length and the kinds of characters it
// mixes. An empty password is -1, and shows no meter.
func passwordScore(pw string) int {
	n := utf8.RuneCountInString(pw)
	if n == 0 {
		return -1
	}
	var lower, upper, digit, symbol bool
	for _, r := range pw {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsSpace(r):
			symbol = true
		}
	}
	kinds := 0
	for _, has := range []bool{lower, upper, digit, symbol} {
		if has {
			kinds++
		}
	}
	score := 0
	switch {
	case n >= 16:
		score += 3
	case n >= 12:
		score += 2
	case n >= 8:
		score++
	}
	if kinds >= 4 {
		score += 2
	} else if kinds >= 2 {
		score++
	}
	if score > 4 {
		score = 4
	}
	return score
}

// passwordScoreLabel is the word beside the sign-up form's meter.
func passwordScoreLabel(score int) string {
	switch score {
	case 0:
		return "Weak"
	case 1:
		return "Fair"
	case 2:
		return "Good"
	case 3:
		return "Strong"
	case 4:
		return "Fantastic"
	}
	return ""
}

// passwordScoreColor is the color of the meter's bars and word.
func passwordScoreColor(score int) s.Color {
	switch {
	case score <= 0:
		return s.Palette.Danger
	case score <= 2:
		return s.Palette.Warning
	}
	return s.Palette.Success
}

// The auth screens' look: a soft backdrop, a centered card, and fields a
// little roomier than the dialogs'.
var (
	authRoot = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.LightDark(s.Hex("#eef3fb"), s.Hex("#101216"))),
	)
	// authBar is the drag strip over the backdrop, keeping the room the
	// traffic lights take on the left.
	authBar    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(44), s.NoShrink(true))
	authScroll = s.Of(s.Grow(1), s.Basis(0), s.Width(s.Fill))
	authCenter = s.Of(
		s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(12, 24, 24, 24),
	)
	authWrap = s.Of(s.Width(s.Fill), s.MaxWidth(400), s.Gap(14), s.Align(s.Center))

	authCard = s.Of(
		s.Width(s.Fill),
		s.Padding(24, 28, 22, 28), s.Gap(14),
		s.Radius(16),
		s.Background(s.Palette.Background),
		s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Shadow(
			s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.06)},
			s.BoxShadow{Y: 12, Blur: 36, Color: s.RGBA(0, 0, 0, 0.12)},
		),
	)

	authBrandRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9))
	authMark     = s.Of(
		s.Width(30), s.Height(30), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Accent),
	)
	authWord     = s.Of(s.FontSize(14.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.1))
	authTitle    = s.Of(s.FontSize(21), s.FontWeight(s.Semibold))
	authCentered = s.Of(s.TextAlign(s.Center))
	authSubtitle = s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4))
	authHintLine = s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4))

	authInput = s.Of(
		s.Height(36), s.FontSize(13.5), s.Padding(7, 10), s.Radius(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(s.Palette.BorderStrong)),
		s.Focused(s.BorderColor(s.Palette.Accent), s.Background(s.Palette.Background)),
	)
	// authEye is the show/hide button inside a password field, flush right.
	authEye = s.Of(
		s.Position(s.Absolute), s.Right(5), s.Top(0), s.Bottom(0),
		s.Width(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
	)
	authSubmit = s.Of(
		s.Width(s.Fill), s.Height(38), s.Radius(8),
		s.FontSize(13.5), s.FontWeight(s.Medium),
	)
	authForm   = s.Of(s.Gap(10))
	authAlt    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(4))
	authMuted  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	authTerms  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.45), s.TextAlign(s.Center))
	authFooter = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
	authAvatar = s.Of(
		s.Width(60), s.Height(60), s.Radius(30), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Accent.Alpha(0.12)),
	)
	authAvatarText = s.Of(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
)

// authShell is the frame the log-in, sign-up and unlock screens share:
// the drag strip over the backdrop, and the card centered in the room
// left, scrolling when the window is too short for it.
func (a *app) authShell(maxWidth float32, card func()) {
	bar := ui.Current().TitleBar()
	size := ui.Current().Size()
	ui.Column().Style(authRoot).Children(func() {
		ui.Row().DragWindow().Style(authBar).Children(func() {
			// The traffic lights sit over the left of the bar: keep their
			// room, as the vault's top bar does.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Width(bar.Get().Left+8), s.NoShrink(true))
			}))
		})
		ui.ScrollView().Style(authScroll).Children(func() {
			ui.Column().Style(authCenter, s.MinHeight(func() float32 {
				return max(size.Get().Height-44, 0)
			})).Children(func() {
				ui.Column().Style(authWrap, s.MaxWidth(maxWidth)).Children(func() {
					card()
					ui.Text("End-to-end encrypted · vanguard 0.1.0").Style(authFooter)
				})
			})
		})
	})
}

// authBrand is the app's mark and name at the top of a card.
func authBrand() {
	ui.Row().Style(authBrandRow).Children(func() {
		ui.Box().Style(authMark).Children(func() {
			ui.Icon(lockSVG).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.AccentText))
		})
		ui.Text("vanguard").Style(authWord)
	})
}

// eyeLabel names the show/hide button of a password field by what a click
// does.
func eyeLabel(show *ui.Signal[bool]) string {
	if show.Get() {
		return "Hide password"
	}
	return "Show password"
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
		ui.Column().Style(s.Gap(5), s.Padding(0, 1, 0, 0)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
				for i := 0; i < 4; i++ {
					i := i
					ui.Box().Style(s.Dynamic(func() s.Attr {
						base := s.Of(s.Height(4), s.Grow(1), s.Basis(0), s.Radius(2))
						if i <= score() {
							return s.Of(base, s.Background(passwordScoreColor(score())))
						}
						return s.Of(base, s.Background(s.Palette.Border))
					}))
				}
			})
			ui.Text(func() string {
				return "Strength: " + passwordScoreLabel(score())
			}).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(passwordScoreColor(score())))
			}))
		})
	})
}

// loginView is the log-in screen: the email and master password, a
// remember-me check box, and the link to create an account.
func (a *app) loginView() {
	email := ui.NewSignal(a.savedEmail)
	password := ui.NewSignal("")
	server := ui.NewSignal(a.serverAddr())
	remember := ui.NewSignal(a.rememberEmail)
	show := ui.NewSignal(false)
	emailErr := ui.NewSignal("")
	pwErr := ui.NewSignal("")
	serverErr := ui.NewSignal("")

	submit := func() {
		e := strings.TrimSpace(email.Peek())
		pw := password.Peek()
		srv, srvOK := normalizeServer(server.Peek())
		ok := true
		switch {
		case e == "":
			emailErr.Set("Enter your email address.")
			ok = false
		case !validEmail(e):
			emailErr.Set("Enter a valid email address.")
			ok = false
		default:
			emailErr.Set("")
		}
		if pw == "" {
			pwErr.Set("Enter your master password.")
			ok = false
		} else {
			pwErr.Set("")
		}
		switch {
		case strings.TrimSpace(server.Peek()) == "":
			serverErr.Set("Enter your server address.")
			ok = false
		case !srvOK:
			serverErr.Set("Enter a server address like https://vault.example.com.")
			ok = false
		default:
			serverErr.Set("")
		}
		if !ok {
			return
		}
		a.rememberEmail = remember.Peek()
		if a.rememberEmail {
			a.savedEmail = e
		} else {
			a.savedEmail = ""
		}
		if !a.online {
			a.signIn(displayName(e), e, pw, "", srv)
			return
		}
		a.authErr.Set("")
		a.remoteSignIn(e, pw, srv)
	}

	a.authShell(400, func() {
		ui.Column().Style(authCard).Children(func() {
			authBrand()
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Text("Log in to vanguard").Style(authTitle)
				ui.Text("Enter your email and master password to open your vault.").Style(authSubtitle)
			})
			ui.Column().Style(authForm).Children(func() {
				var pwEl ui.Element
				a.authField("Server address", server, defaultServer, serverErr, false, nil)
				ui.Text("A Vaultwarden or Bitwarden server, like https://vault.example.com.").Style(authHintLine)
				a.authField("Email address", email, "you@example.com", emailErr, true, func() { pwEl.Focus() })
				pwEl = a.passwordField("Master password", password, "Master password", pwErr, show, false, submit)
				ui.Checkbox(remember, "Remember my email").Style(s.FontSize(12))
			})
			a.authErrorLine()
			ui.PrimaryButton(func() string {
				if a.loggingIn.Get() {
					return "Logging in…"
				}
				return "Log in"
			}).Style(authSubmit).OnClick(func() {
				if !a.loggingIn.Peek() {
					submit()
				}
			})
			ui.Row().Style(authAlt).Children(func() {
				ui.Text("New to vanguard?").Style(authMuted)
				ui.Link("Create an account", "").OnClick(func() { a.screen.Set(screenRegister) }).
					Style(s.FontSize(12), s.FontWeight(s.Medium))
			})
		})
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
			nameErr.Set("Enter your name.")
			ok = false
		} else {
			nameErr.Set("")
		}
		switch {
		case e == "":
			emailErr.Set("Enter your email address.")
			ok = false
		case !validEmail(e):
			emailErr.Set("Enter a valid email address.")
			ok = false
		default:
			emailErr.Set("")
		}
		switch {
		case pw == "":
			pwErr.Set("Choose a master password.")
			ok = false
		case utf8.RuneCountInString(pw) < 8:
			pwErr.Set("Use at least 8 characters.")
			ok = false
		default:
			pwErr.Set("")
		}
		switch {
		case cf == "":
			confirmErr.Set("Confirm your master password.")
			ok = false
		case cf != pw:
			confirmErr.Set("Passwords do not match.")
			ok = false
		default:
			confirmErr.Set("")
		}
		switch {
		case strings.TrimSpace(server.Peek()) == "":
			serverErr.Set("Enter your server address.")
			ok = false
		case !srvOK:
			serverErr.Set("Enter a server address like https://vault.example.com.")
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
		ui.Column().Style(authCard).Children(func() {
			authBrand()
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Text("Create your account").Style(authTitle)
				ui.Text("One master password protects everything in your vault.").Style(authSubtitle)
			})
			ui.Column().Style(authForm).Children(func() {
				a.authField("Server address", server, defaultServer, serverErr, false, nil)
				ui.Text("A Vaultwarden or Bitwarden server, like https://vault.example.com.").Style(authHintLine)
				a.authField("Name", name, "Your name", nameErr, true, nil)
				a.authField("Email address", email, "you@example.com", emailErr, false, nil)
				ui.Row().Style(dlgRow).Children(func() {
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						a.passwordField("Master password", password, "Master password", pwErr, showPw, false, nil)
					})
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						a.passwordField("Confirm password", confirm, "Confirm password", confirmErr, showConfirm, false, submit)
					})
				})
				a.strengthMeter(password)
				a.authField("Master password hint (optional)", hint, "A hint that helps you remember", nil, false, nil)
			})
			a.authErrorLine()
			ui.PrimaryButton(func() string {
				if a.loggingIn.Get() {
					return "Creating account…"
				}
				return "Create account"
			}).Style(authSubmit).OnClick(func() {
				if !a.loggingIn.Peek() {
					submit()
				}
			})
			ui.Text("By creating an account, you agree to the Terms of Service and Privacy Policy.").Style(authTerms)
			ui.Row().Style(authAlt).Children(func() {
				ui.Text("Already have an account?").Style(authMuted)
				ui.Link("Log in", "").OnClick(func() { a.screen.Set(screenLogin) }).
					Style(s.FontSize(12), s.FontWeight(s.Medium))
			})
		})
	})
}

// authErrorLine is the server's error under the form, shown only when
// there is one.
func (a *app) authErrorLine() {
	ui.Show(func() bool { return a.authErr.Get() != "" }, func() {
		ui.Text(func() string { return a.authErr.Get() }).Style(
			s.FontSize(12), s.TextColor(s.Palette.Danger), s.LineHeight(1.4),
		)
	})
}

// lockedView is the unlock screen: who the vault is open for, the master
// password, and the way out to another account.
func (a *app) lockedView() {
	password := ui.NewSignal("")
	show := ui.NewSignal(false)
	pwErr := ui.NewSignal("")

	submit := func() {
		pw := password.Peek()
		if pw == "" {
			pwErr.Set("Enter your master password.")
			return
		}
		if !a.unlock(pw) {
			pwErr.Set("Incorrect master password. Try again.")
			password.Set("")
			return
		}
		pwErr.Set("")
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

	a.authShell(360, func() {
		ui.Column().Style(authCard).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(authAvatar).Children(func() {
					ui.Text(initial).Style(authAvatarText)
				})
			})
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("Unlock your vault").Style(authTitle, authCentered)
				ui.Text(name+" · "+email).Style(authSubtitle, authCentered)
				ui.Text(serverHost(a.serverAddr())).Style(authHintLine, authCentered)
				if a.account.Hint != "" {
					ui.Text("Master password hint: "+a.account.Hint).Style(authHintLine, authCentered)
				}
			})
			ui.Column().Style(authForm).Children(func() {
				a.passwordField("Master password", password, "Master password", pwErr, show, true, submit)
			})
			ui.PrimaryButton("Unlock").Style(authSubmit).OnClick(submit)
			ui.Row().Style(authAlt).Children(func() {
				ui.Link("Log out", "").OnClick(func() { a.signOut() }).
					Style(s.FontSize(12), s.FontWeight(s.Medium))
			})
		})
	})
}
