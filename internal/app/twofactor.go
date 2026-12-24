package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"vanguard/internal/bitwarden"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// twoFactorPending is a sign-in waiting on its second step: the account
// and credentials the password grant used (so the retry needs nothing
// typed again), and the providers the server listed. It is held in app's
// twoFactor signal while the two-step verification screen shows, and cleared
// when the sign-in finishes or the user goes back.
type twoFactorPending struct {
	Server   string
	Email    string
	Password string
	// Providers are the provider ids the server listed: "0" authenticator
	// app, "1" email, "2" Duo, "3" YubiKey OTP, "7" WebAuthn, "8"
	// recovery code, plus any this app cannot finish (U2F, organization
	// Duo, …), which only leave the app saying so.
	Providers []string
	// EmailHint is the masked address an email code goes to, when known.
	EmailHint string
	// Provider is the provider chosen on the verification screen; empty
	// picks the first one this app supports.
	Provider string
	// CodeSent remembers that an email code was requested for this
	// challenge, so the button reads "Send again".
	CodeSent bool
	// Sent is set once the code for this challenge was emailed, so the
	// send button is not pressed twice by accident.
	Sent bool

	// Duo challenge data, copied from the server's TwoFactorProviders2:
	// current servers send DuoAuthURL (Duo OIDC), older ones send
	// DuoHost and DuoSignature (legacy Duo Web). DuoOpened records that the
	// browser was opened for this challenge and DuoWaiter is the wait
	// generation that opened it, so a callback that was not requested (or
	// arrived after a timeout/cancel) is ignored.
	DuoAuthURL   string
	DuoHost      string
	DuoSignature string
	DuoOpened    bool
	DuoWaiter    uint64

	// YubiKeyNFC is the Nfc hint the server sent; it does not change the
	// OTP entry flow.
	YubiKeyNFC bool

	// WebAuthnOptions is the raw PublicKeyCredentialRequestOptions JSON and
	// WebAuthnTimeout how long it stays valid. WebVaultURL is the base the
	// server-hosted connector page is under. WebAuthnOpened and
	// WebAuthnWaiter mirror DuoOpened/DuoWaiter for the WebAuthn callback.
	WebAuthnOptions json.RawMessage
	WebAuthnTimeout time.Duration
	WebVaultURL     string
	WebAuthnOpened  bool
	WebAuthnWaiter  uint64
}

// supportedTwoFactorProviders returns the supported providers present in
// the server's list, in a stable order: the original three first so
// existing accounts keep their default, then Duo, YubiKey and WebAuthn.
func supportedTwoFactorProviders(providers []string) []string {
	var out []string
	for _, want := range []string{
		bitwarden.TwoFactorAuthenticator,
		bitwarden.TwoFactorEmail,
		bitwarden.TwoFactorRecoveryCode,
		bitwarden.TwoFactorDuo,
		bitwarden.TwoFactorYubiKey,
		bitwarden.TwoFactorWebAuthn,
	} {
		if slices.Contains(providers, want) {
			out = append(out, want)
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
	case bitwarden.TwoFactorDuo:
		return locales.TwoFactorDuo()
	case bitwarden.TwoFactorYubiKey:
		return locales.TwoFactorYubiKey()
	case bitwarden.TwoFactorWebAuthn:
		return locales.TwoFactorWebAuthn()
	}
	return provider
}

// twoFactorIsCodeProvider reports whether the provider accepts a typed
// code in the code field.
func twoFactorIsCodeProvider(provider string) bool {
	switch provider {
	case bitwarden.TwoFactorAuthenticator, bitwarden.TwoFactorEmail, bitwarden.TwoFactorRecoveryCode, bitwarden.TwoFactorYubiKey:
		return true
	}
	return false
}

// twoFactorCodePlaceholder is the placeholder of the code field for the
// chosen provider.
func twoFactorCodePlaceholder(provider string) string {
	switch provider {
	case bitwarden.TwoFactorRecoveryCode:
		return locales.TwoFactorRecoveryPlaceholder()
	case bitwarden.TwoFactorYubiKey:
		return locales.TwoFactorYubiKeyPlaceholder()
	}
	return locales.TwoFactorCodePlaceholder()
}

// twoFactorProviderIssue reports why a provider cannot be started from the
// pending challenge's data, or "" when it can. It distinguishes a server
// that sent no challenge data from one that sent an untrusted address.
func twoFactorProviderIssue(p *twoFactorPending, provider string) string {
	if p == nil {
		return locales.TwoFactorErrServerUnsupported()
	}
	if !slices.Contains(p.Providers, provider) {
		return locales.TwoFactorErrServerUnsupported()
	}
	switch provider {
	case bitwarden.TwoFactorDuo:
		duo := bitwarden.DuoChallenge{AuthURL: p.DuoAuthURL, Host: p.DuoHost, Signature: p.DuoSignature}
		if !duo.Available() {
			return locales.TwoFactorDuoErrUnavailable()
		}
		if duo.AuthURL != "" {
			if _, err := bitwarden.ValidateDuoAuthURL(duo.AuthURL); err != nil {
				return locales.TwoFactorDuoErrUntrusted()
			}
			return ""
		}
		if _, _, _, err := bitwarden.ValidateDuoLegacyChallenge(duo.Host, duo.Signature); err != nil {
			return locales.TwoFactorDuoErrUntrusted()
		}
		return ""
	case bitwarden.TwoFactorWebAuthn:
		if len(p.WebAuthnOptions) == 0 || bitwarden.ValidateWebAuthnOptions(p.WebAuthnOptions) != nil {
			return locales.TwoFactorWebAuthnErrUnavailable()
		}
		return ""
	}
	return ""
}

// beginTwoFactor shows the verification screen for the challenge the
// server answered the password grant with. The credentials typed on the
// log-in form are kept on the pending value so the retry needs nothing
// typed again.
func (a *app) beginTwoFactor(email, masterPassword, server string, ch *bitwarden.TwoFactorChallenge) {
	a.cancelTwoFactorWaits()
	gen := a.twoFactorGen.Add(1)
	a.installTwoFactorChallenge(gen, email, masterPassword, server, ch, false, "", "")
}

// installTwoFactorChallenge replaces the pending challenge state. remember
// keeps the checkbox choice across a refresh; keepProvider keeps the
// method the user was using; errMsg keeps an error shown across a refresh.
func (a *app) installTwoFactorChallenge(gen uint64, email, masterPassword, server string, ch *bitwarden.TwoFactorChallenge, remember bool, keepProvider, errMsg string) {
	if gen != 0 && a.twoFactorGen.Load() != gen {
		return
	}
	p := &twoFactorPending{
		Server:       server,
		Email:        email,
		Password:     masterPassword,
		Providers:    append([]string(nil), ch.Providers...),
		EmailHint:    ch.EmailHint,
		DuoAuthURL:   ch.Duo.AuthURL,
		DuoHost:      ch.Duo.Host,
		DuoSignature: ch.Duo.Signature,
		YubiKeyNFC:   ch.YubiKey.NFC,
		WebVaultURL:  ch.WebVaultURL,
	}
	if ch.WebAuthn != nil {
		p.WebAuthnTimeout = ch.WebAuthn.Timeout
		p.WebAuthnOptions = append(json.RawMessage(nil), ch.WebAuthn.Options...)
	}
	supported := supportedTwoFactorProviders(p.Providers)
	if keepProvider != "" && slices.Contains(supported, keepProvider) {
		p.Provider = keepProvider
	} else if len(supported) > 0 {
		p.Provider = supported[0]
	}
	a.twoFactorRemember.Set(remember)
	a.authErr.Set(errMsg)
	a.twoFactor.Set(p)
}

// clearTwoFactor leaves the verification screen and returns to the log-in
// form, cancelling any browser wait or timer it started.
func (a *app) clearTwoFactor() {
	a.twoFactorGen.Add(1)
	a.cancelTwoFactorWaits()
	a.loggingIn.Set(false)
	a.twoFactorRemember.Set(false)
	a.twoFactor.Set(nil)
	a.authErr.Set("")
}

// resetTwoFactorState clears the pending two-step state and any background
// wait on sign-out, account removal, or a fresh login.
func (a *app) resetTwoFactorState() {
	a.twoFactorGen.Add(1)
	a.cancelTwoFactorWaits()
	a.twoFactorRemember.Set(false)
	a.twoFactor.Set(nil)
	a.twoFactorSending.Set(false)
	a.authErr.Set("")
}

// cancelTwoFactorWaits stops the active browser wait, legacy Duo listener,
// or timeout timer and invalidates its callback.
func (a *app) cancelTwoFactorWaits() {
	a.twoFactorWaiter.Add(1)
	a.twoFactorMu.Lock()
	cancel := a.twoFactorCancel
	a.twoFactorCancel = nil
	timer := a.twoFactorTimer
	a.twoFactorTimer = nil
	a.twoFactorMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if timer != nil {
		timer.Stop()
	}
}

// newTwoFactorWait starts a fresh wait generation and returns its id.
func (a *app) newTwoFactorWait() uint64 {
	a.cancelTwoFactorWaits()
	return a.twoFactorWaiter.Load()
}

func (a *app) setTwoFactorCancel(cancel context.CancelFunc) {
	a.twoFactorMu.Lock()
	a.twoFactorCancel = cancel
	a.twoFactorMu.Unlock()
}

func (a *app) armTwoFactorTimer(id uint64, d time.Duration, msg string) {
	if d <= 0 {
		d = 60 * time.Second
	}
	timer := time.AfterFunc(d, func() {
		a.post(func() {
			if a.twoFactorWaiter.Load() != id {
				return
			}
			if a.twoFactor.Peek() == nil {
				return
			}
			// Invalidate this wait so a late deep link cannot be accepted
			// after the prompt timed out.
			a.cancelTwoFactorWaits()
			a.authErr.Set(msg)
		})
	})
	a.twoFactorMu.Lock()
	a.twoFactorTimer = timer
	a.twoFactorMu.Unlock()
}

// submitTwoFactor retries the sign-in with the chosen provider's token.
// On success the vault opens; a refused token leaves the screen up with an
// error under the field. Duo and WebAuthn rejections consume the server's
// challenge, so those refresh the challenge once before showing the error.
func (a *app) submitTwoFactor(provider, code string, remember bool) {
	p := a.twoFactor.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	if !bitwarden.SupportsTwoFactorProvider(provider) || !slices.Contains(p.Providers, provider) {
		a.authErr.Set(locales.TwoFactorErrServerUnsupported())
		return
	}
	code = strings.TrimSpace(code)
	if provider == bitwarden.TwoFactorYubiKey {
		otp, ok := bitwarden.NormalizeYubiKeyOTP(code)
		if !ok {
			a.authErr.Set(locales.TwoFactorYubiKeyErrInvalid())
			return
		}
		code = otp
	} else if code == "" {
		a.authErr.Set(locales.TwoFactorErrCodeRequired())
		return
	}
	if provider == bitwarden.TwoFactorDuo || provider == bitwarden.TwoFactorWebAuthn {
		if issue := twoFactorProviderIssue(p, provider); issue != "" {
			a.authErr.Set(issue)
			return
		}
	}
	gen := a.twoFactorGen.Load()
	a.cancelTwoFactorWaits()
	a.loggingIn.Set(true)
	a.authErr.Set("")
	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(p.Server)
	server, email, masterPassword := p.Server, p.Email, p.Password
	ctx := context.Background()
	go func() {
		sess, err := bitwarden.OpenSessionWithTwoFactor(ctx, server, email, masterPassword, deviceID, tr, bitwarden.TwoFactorCredentials{
			Provider: provider,
			Code:     code,
			Remember: remember,
		})
		if err != nil {
			if sess != nil {
				sess.ForgetSecrets()
			}
			a.post(func() {
				if a.twoFactorGen.Load() != gen || a.twoFactor.Peek() != p {
					return
				}
				a.loggingIn.Set(false)
				msg, refresh := twoFactorErrorMessage(provider, err)
				if refresh {
					a.refreshTwoFactorChallenge(gen, email, masterPassword, server, provider, remember, msg)
					return
				}
				a.authErr.Set(msg)
			})
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			sess.ForgetSecrets()
			a.post(func() {
				if a.twoFactorGen.Load() != gen || a.twoFactor.Peek() != p {
					return
				}
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			if a.twoFactorGen.Load() != gen || a.twoFactor.Peek() != p {
				sess.ForgetSecrets()
				return
			}
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer(email, server)
			a.twoFactorGen.Add(1)
			a.twoFactor.Set(nil)
			a.twoFactorRemember.Set(false)
			a.openRemoteSession(sess, v)
			a.adoptDeviceTokenAfterLogin(sess, remember, false)
		})
	}()
}

// refreshTwoFactorChallenge asks the server for a fresh challenge after a
// Duo or WebAuthn attempt consumed the previous one (or after a timeout),
// keeping the chosen method, the remember choice and the error shown.
func (a *app) refreshTwoFactorChallenge(oldGen uint64, email, masterPassword, server, keepProvider string, keepRemember bool, errMsg string) {
	if a.twoFactorGen.Load() != oldGen {
		return
	}
	a.cancelTwoFactorWaits()
	gen := a.twoFactorGen.Add(1)
	a.loggingIn.Set(true)
	a.authErr.Set(errMsg)
	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(server)
	ctx := context.Background()
	go func() {
		sess, err := bitwarden.OpenSessionWithTransport(ctx, server, email, masterPassword, deviceID, tr)
		if err != nil {
			if ch, isTwoFactor := bitwarden.IsTwoFactorChallenge(err); isTwoFactor {
				a.post(func() {
					if a.twoFactorGen.Load() != gen {
						return
					}
					a.loggingIn.Set(false)
					a.installTwoFactorChallenge(gen, email, masterPassword, server, ch, keepRemember, keepProvider, errMsg)
				})
				return
			}
			a.post(func() {
				if a.twoFactorGen.Load() != gen {
					return
				}
				a.loggingIn.Set(false)
				msg := errMsg
				if msg == "" {
					msg, _ = twoFactorErrorMessage(keepProvider, err)
				} else if bitwarden.IsNetworkError(err) {
					msg = locales.TwoFactorErrNetwork()
				}
				a.authErr.Set(msg)
			})
			return
		}
		// The account no longer needs a second step: finish the sign-in.
		v, err := sess.Sync(ctx)
		if err != nil {
			sess.ForgetSecrets()
			a.post(func() {
				if a.twoFactorGen.Load() != gen {
					return
				}
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			if a.twoFactorGen.Load() != gen {
				sess.ForgetSecrets()
				return
			}
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer(email, server)
			a.twoFactorGen.Add(1)
			a.twoFactor.Set(nil)
			a.twoFactorRemember.Set(false)
			a.openRemoteSession(sess, v)
			a.adoptDeviceTokenAfterLogin(sess, false, false)
		})
	}()
}

// retryTwoFactor requests a fresh challenge for the same pending sign-in.
func (a *app) retryTwoFactor() {
	p := a.twoFactor.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	a.refreshTwoFactorChallenge(a.twoFactorGen.Load(), p.Email, p.Password, p.Server, p.Provider, a.twoFactorRemember.Peek(), "")
}

// openDuoNow starts the Duo prompt in the system browser. Newer servers
// send an AuthUrl that the browser opens directly; older servers send the
// legacy Duo Web host and signature, for which a small loopback page frames
// the Duo prompt in the system browser and hands the response back. No page
// is embedded in the app and nothing enters the page besides the signed
// Duo request.
func (a *app) openDuoNow() {
	p := a.twoFactor.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	if issue := twoFactorProviderIssue(p, bitwarden.TwoFactorDuo); issue != "" {
		a.authErr.Set(issue)
		return
	}
	if p.DuoAuthURL != "" {
		raw, err := bitwarden.ValidateDuoAuthURL(p.DuoAuthURL)
		if err != nil {
			a.authErr.Set(locales.TwoFactorDuoErrUntrusted())
			return
		}
		id := a.newTwoFactorWait()
		a.authErr.Set("")
		cp := *p
		cp.Provider = bitwarden.TwoFactorDuo
		cp.DuoOpened = true
		cp.DuoWaiter = id
		a.twoFactor.Set(&cp)
		a.openExternalURL(raw)
		a.armTwoFactorTimer(id, duoChallengeTimeout, locales.TwoFactorDuoErrTimeout())
		return
	}
	host, duoSig, appSig, err := bitwarden.ValidateDuoLegacyChallenge(p.DuoHost, p.DuoSignature)
	if err != nil {
		a.authErr.Set(locales.TwoFactorDuoErrUntrusted())
		return
	}
	id := a.newTwoFactorWait()
	gen := a.twoFactorGen.Load()
	a.authErr.Set("")
	session, err := startDuoLegacySession(host, duoSig, appSig, duoChallengeTimeout, duoPageTexts{
		Title:   locales.TwoFactorDuoPageTitle(),
		Prompt:  locales.TwoFactorDuoPagePrompt(),
		Success: locales.TwoFactorDuoPageSuccess(),
		Failure: locales.TwoFactorDuoPageError(),
	})
	if err != nil {
		a.authErr.Set(locales.TwoFactorDuoErrOpen())
		return
	}
	a.setTwoFactorCancel(session.Cancel)
	cp := *p
	cp.Provider = bitwarden.TwoFactorDuo
	cp.DuoOpened = true
	cp.DuoWaiter = id
	a.twoFactor.Set(&cp)
	a.openExternalURL(session.URL)
	go func() {
		res := session.Wait()
		a.post(func() {
			if a.twoFactorWaiter.Load() != id || a.twoFactorGen.Load() != gen {
				return
			}
			if a.twoFactor.Peek() == nil {
				return
			}
			if res.Err != "" {
				switch res.Err {
				case "timeout":
					a.authErr.Set(locales.TwoFactorDuoErrTimeout())
				case "cancelled":
					a.authErr.Set(locales.TwoFactorDuoErrCancelled())
				case "unavailable":
					a.authErr.Set(locales.TwoFactorDuoErrUnavailable())
				default:
					a.authErr.Set(locales.TwoFactorDuoErrFailed())
				}
				return
			}
			a.submitTwoFactor(bitwarden.TwoFactorDuo, res.Token, a.twoFactorRemember.Peek())
		})
	}()
}

// openWebAuthnNow opens the server-hosted WebAuthn connector in the system
// browser. The page runs on the server's origin so the platform authenticator
// accepts the RP ID; it hands the assertion back through the app's deep
// link instead of being embedded here.
func (a *app) openWebAuthnNow() {
	p := a.twoFactor.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	if issue := twoFactorProviderIssue(p, bitwarden.TwoFactorWebAuthn); issue != "" {
		a.authErr.Set(issue)
		return
	}
	base := strings.TrimSpace(p.WebVaultURL)
	if base == "" {
		base = p.Server
	}
	connectorURL, err := bitwarden.BuildWebAuthnConnectorURL(base, p.WebAuthnOptions, bitwarden.WebAuthnConnectorText{
		Header: locales.TwoFactorWebAuthnConnectorHeader(),
		Button: locales.TwoFactorWebAuthnConnectorButton(),
		Return: locales.TwoFactorWebAuthnConnectorReturn(),
	})
	if err != nil {
		a.authErr.Set(locales.TwoFactorWebAuthnErrUnavailable())
		return
	}
	id := a.newTwoFactorWait()
	a.authErr.Set("")
	cp := *p
	cp.Provider = bitwarden.TwoFactorWebAuthn
	cp.WebAuthnOpened = true
	cp.WebAuthnWaiter = id
	a.twoFactor.Set(&cp)
	a.openExternalURL(connectorURL)
	timeout := p.WebAuthnTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	a.armTwoFactorTimer(id, timeout, locales.TwoFactorWebAuthnErrTimeout())
}

// deliverOpenURL hands a browser callback URL to the UI. A URL that started
// the app arrives before the first frame installed the view's context; it
// waits for that context and then posts, so a callback-driven sign-in's
// updates reach the window instead of a headless queue.
func (a *app) deliverOpenURL(raw string) {
	if a.windowCtx() != nil {
		a.post(func() { a.handleDeepLink(raw) })
		return
	}
	if a.ctxReady == nil {
		a.handleDeepLink(raw)
		return
	}
	go func() {
		select {
		case <-a.ctxReady:
		case <-time.After(5 * time.Second):
		}
		a.post(func() { a.handleDeepLink(raw) })
	}()
}

// handleDeepLink receives a callback URL from the system browser through
// the bitwarden:// (or vanguard://) scheme. Only a callback for the pending
// Duo or WebAuthn challenge is accepted; a stale or malformed one changes
// nothing and never reaches the server.
func (a *app) handleDeepLink(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	u, err := parseCallbackURL(raw)
	if err != nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(u.Host))
	if kind == "" {
		kind = strings.ToLower(strings.Trim(u.Path, "/"))
	}
	switch kind {
	case "duo-callback":
		p := a.twoFactor.Peek()
		if p == nil || !slices.Contains(p.Providers, bitwarden.TwoFactorDuo) {
			return
		}
		if p.Provider != "" && p.Provider != bitwarden.TwoFactorDuo {
			return
		}
		if !p.DuoOpened || p.DuoWaiter == 0 || a.twoFactorWaiter.Load() != p.DuoWaiter {
			return
		}
		code, state, err := bitwarden.ParseDuoCallbackURL(u)
		if err != nil {
			a.authErr.Set(locales.TwoFactorDuoCallbackInvalid())
			return
		}
		a.submitTwoFactor(bitwarden.TwoFactorDuo, code+"|"+state, a.twoFactorRemember.Peek())
	case "webauthn-callback":
		p := a.twoFactor.Peek()
		if p == nil || !slices.Contains(p.Providers, bitwarden.TwoFactorWebAuthn) {
			return
		}
		if p.Provider != "" && p.Provider != bitwarden.TwoFactorWebAuthn {
			return
		}
		if !p.WebAuthnOpened || p.WebAuthnWaiter == 0 || a.twoFactorWaiter.Load() != p.WebAuthnWaiter {
			return
		}
		data, browserErr, err := bitwarden.ParseWebAuthnCallbackInput(raw)
		if err != nil {
			a.authErr.Set(locales.TwoFactorWebAuthnErrInvalid())
			return
		}
		if browserErr != "" {
			a.authErr.Set(twoFactorWebAuthnBrowserError(browserErr))
			return
		}
		a.submitTwoFactor(bitwarden.TwoFactorWebAuthn, data, a.twoFactorRemember.Peek())
	}
}

// submitWebAuthnCallbackInput accepts a pasted WebAuthn callback URL or
// assertion, for when the system did not hand the deep link back to the app.
func (a *app) submitWebAuthnCallbackInput(text string) bool {
	p := a.twoFactor.Peek()
	if p == nil || !slices.Contains(p.Providers, bitwarden.TwoFactorWebAuthn) {
		return false
	}
	data, browserErr, err := bitwarden.ParseWebAuthnCallbackInput(text)
	if err != nil {
		a.authErr.Set(locales.TwoFactorWebAuthnCallbackInvalid())
		return false
	}
	if browserErr != "" {
		a.authErr.Set(twoFactorWebAuthnBrowserError(browserErr))
		return false
	}
	a.submitTwoFactor(bitwarden.TwoFactorWebAuthn, data, a.twoFactorRemember.Peek())
	return true
}

// submitDuoCallbackInput accepts a pasted Duo callback URL or code|state
// pair, for when the system did not hand the deep link back to the app.
func (a *app) submitDuoCallbackInput(text string) bool {
	token, err := bitwarden.ParseDuoCallbackInput(text)
	if err != nil {
		a.authErr.Set(locales.TwoFactorDuoCallbackInvalid())
		return false
	}
	a.submitTwoFactor(bitwarden.TwoFactorDuo, token, a.twoFactorRemember.Peek())
	return true
}

// twoFactorLoginError maps an initial sign-in error. Ordinary credential
// errors keep friendlyAuthError; errors that come from a configured second
// factor say whether the server, the account, or the network is at fault.
func twoFactorLoginError(err error) string {
	lower := strings.ToLower(bitwarden.ErrorMessage(err))
	switch {
	case strings.Contains(lower, "webauthn"),
		strings.Contains(lower, "yubikey"),
		strings.Contains(lower, "yubico"),
		strings.Contains(lower, "duo"),
		strings.Contains(lower, "two factor"),
		strings.Contains(lower, "two-factor"),
		strings.Contains(lower, "no enabled and usable"):
		msg, _ := twoFactorErrorMessage("", err)
		if msg != "" {
			return msg
		}
	}
	return friendlyAuthError(err)
}

func twoFactorWebAuthnBrowserError(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "notallowed") || strings.Contains(lower, "cancel") || strings.Contains(lower, "abort") || strings.Contains(lower, "denied"):
		return locales.TwoFactorWebAuthnErrCancelled()
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out"):
		return locales.TwoFactorWebAuthnErrTimeout()
	case strings.Contains(lower, "not supported") || strings.Contains(lower, "not available"):
		return locales.TwoFactorWebAuthnErrUnsupported()
	default:
		return locales.TwoFactorWebAuthnErrFailed()
	}
}

// twoFactorErrorMessage turns a second-step failure into an actionable
// message and says whether the server challenge must be requested again
// before the user retries (Duo and WebAuthn consume their challenge).
func twoFactorErrorMessage(provider string, err error) (string, bool) {
	switch {
	case errors.Is(err, bitwarden.ErrInvalidYubiKeyOTP):
		return locales.TwoFactorYubiKeyErrInvalid(), false
	case errors.Is(err, bitwarden.ErrTwoFactorProviderUnsupported):
		return locales.TwoFactorErrServerUnsupported(), false
	}
	if _, again := bitwarden.IsTwoFactorChallenge(err); again {
		switch provider {
		case bitwarden.TwoFactorYubiKey:
			return locales.TwoFactorYubiKeyErrRejected(), false
		case bitwarden.TwoFactorDuo:
			return locales.TwoFactorDuoErrFailed(), true
		case bitwarden.TwoFactorWebAuthn:
			return locales.TwoFactorWebAuthnErrFailed(), true
		default:
			return locales.TwoFactorErrWrongCode(), false
		}
	}
	msg := bitwarden.ErrorMessage(err)
	lower := strings.ToLower(msg)
	if bitwarden.IsNetworkError(err) || strings.Contains(lower, "could not reach") {
		return locales.TwoFactorErrNetwork(), false
	}
	switch {
	case strings.Contains(lower, "no enabled and usable two factor providers"),
		strings.Contains(lower, "no yubikey devices registered"),
		strings.Contains(lower, "no webauthn devices registered"),
		strings.Contains(lower, "no webauthn registrations"),
		strings.Contains(lower, "no twofactor email registered"),
		strings.Contains(lower, "can't fetch duo keys"),
		strings.Contains(lower, "webauthn") && strings.Contains(lower, "not configured"),
		strings.Contains(lower, "yubikey") && strings.Contains(lower, "not registered"):
		return locales.TwoFactorErrNotConfigured(), false
	case (strings.Contains(lower, "webauthn") || strings.Contains(lower, "yubikey") || strings.Contains(lower, "yubico") || strings.Contains(lower, "duo")) &&
		(strings.Contains(lower, "not supported") || strings.Contains(lower, "not compatible") || strings.Contains(lower, "disabled") || strings.Contains(lower, "not enabled")):
		return locales.TwoFactorErrServerUnsupported(), false
	case strings.Contains(lower, "yubikey") || strings.Contains(lower, "yubico"):
		if strings.Contains(lower, "length") {
			return locales.TwoFactorYubiKeyErrInvalid(), false
		}
		return locales.TwoFactorYubiKeyErrRejected(), false
	case strings.Contains(lower, "duo"):
		if strings.Contains(lower, "health check") || strings.Contains(lower, "error requesting") {
			return locales.TwoFactorDuoErrService(), false
		}
		return locales.TwoFactorDuoErrFailed(), true
	case strings.Contains(lower, "credential not present") || strings.Contains(lower, "recover login challenge") || strings.Contains(lower, "webauthn"):
		return locales.TwoFactorWebAuthnErrFailed(), true
	}
	switch provider {
	case bitwarden.TwoFactorDuo:
		return locales.TwoFactorDuoErrFailed(), true
	case bitwarden.TwoFactorWebAuthn:
		return locales.TwoFactorWebAuthnErrFailed(), true
	case bitwarden.TwoFactorYubiKey:
		return locales.TwoFactorYubiKeyErrRejected(), false
	}
	if msg == "" {
		return locales.AuthErrUnreachable(), false
	}
	return friendlyAuthError(err), false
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
	tr := a.transportForServer(pending.Server)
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
