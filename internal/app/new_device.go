package app

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"vanguard/internal/bitwarden"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// newDeviceState holds the pending new-device email verification state while
// signing in from an unrecognized device. Master password stays strictly in
// memory and is cleared on cancel, close, expiry, lock, sign-out, or success.
type newDeviceState struct {
	newDevice        *ui.Signal[*newDevicePending]
	newDeviceSending *ui.Signal[bool]
	newDeviceGen     atomic.Uint64
}

func (s *newDeviceState) init() {
	s.newDevice = ui.NewSignal[*newDevicePending](nil)
	s.newDeviceSending = ui.NewSignal(false)
}

type newDevicePending struct {
	Server   string
	Email    string
	Password string
	Message  string
	Resent   bool
	Expired  bool
}

// beginNewDeviceVerification opens the new-device email verification screen
// without entering the vault or persisting any trusted-device state.
func (a *app) beginNewDeviceVerification(email, masterPassword, server string, ch *bitwarden.NewDeviceChallenge) {
	a.newDeviceGen.Add(1)
	msg := ""
	if ch != nil {
		msg = ch.Message
	}
	a.authErr.Set("")
	a.newDeviceSending.Set(false)
	a.newDevice.Set(&newDevicePending{
		Server:   server,
		Email:    email,
		Password: masterPassword,
		Message:  msg,
	})
}

// clearNewDevice cancels new-device verification, scrubs the in-memory
// password, leaves zero trusted-device markers behind, and returns to login.
func (a *app) clearNewDevice() {
	a.newDeviceGen.Add(1)
	if p := a.newDevice.Peek(); p != nil {
		p.Password = ""
	}
	a.loggingIn.Set(false)
	a.newDeviceSending.Set(false)
	a.newDevice.Set(nil)
	a.authErr.Set("")
}

func (a *app) resetNewDeviceState() {
	a.clearNewDevice()
}

// resendNewDeviceCode asks the server to send a fresh new-device email
// verification code. Never bypasses verification and never creates a session.
func (a *app) resendNewDeviceCode() {
	p := a.newDevice.Peek()
	if p == nil || a.newDeviceSending.Peek() || a.loggingIn.Peek() {
		return
	}
	gen := a.newDeviceGen.Load()
	a.newDeviceSending.Set(true)
	a.authErr.Set("")
	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(p.Server)
	server, email, masterPassword := p.Server, p.Email, p.Password
	go func() {
		err := bitwarden.ResendNewDeviceOTP(context.Background(), server, email, masterPassword, deviceID, tr)
		a.post(func() {
			if a.newDeviceGen.Load() != gen || a.newDevice.Peek() != p {
				return
			}
			a.newDeviceSending.Set(false)
			if err != nil {
				a.authErr.Set(newDeviceErrorMessage(err))
				return
			}
			cp := *p
			cp.Resent = true
			cp.Expired = false
			a.newDevice.Set(&cp)
		})
	}()
}

// submitNewDeviceCode submits the emailed new-device verification code. On
// rejection or expiry, the user stays out of the vault and no trusted-device
// state is persisted. On success, the vault opens and local trusted-device
// material is stored per server rules.
func (a *app) submitNewDeviceCode(code string) {
	p := a.newDevice.Peek()
	if p == nil || a.loggingIn.Peek() {
		return
	}
	code = strings.TrimSpace(code)
	if code == "" {
		a.authErr.Set(locales.NewDeviceErrCodeRequired())
		return
	}
	gen := a.newDeviceGen.Load()
	a.loggingIn.Set(true)
	a.authErr.Set("")
	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(p.Server)
	server, email, masterPassword := p.Server, p.Email, p.Password
	ctx := context.Background()
	go func() {
		sess, err := bitwarden.OpenSessionWithNewDeviceOTP(ctx, server, email, masterPassword, deviceID, tr, code)
		if err != nil {
			if sess != nil {
				sess.ForgetSecrets()
			}
			if ch, isTwoFactor := bitwarden.IsTwoFactorChallenge(err); isTwoFactor {
				a.post(func() {
					if a.newDeviceGen.Load() != gen || a.newDevice.Peek() != p {
						return
					}
					a.loggingIn.Set(false)
					p.Password = ""
					a.newDeviceGen.Add(1)
					a.newDevice.Set(nil)
					a.beginTwoFactor(email, masterPassword, server, ch)
				})
				return
			}
			a.post(func() {
				if a.newDeviceGen.Load() != gen || a.newDevice.Peek() != p {
					return
				}
				a.loggingIn.Set(false)
				if errors.Is(err, bitwarden.ErrNewDeviceCodeExpired) {
					cp := *p
					cp.Expired = true
					a.newDevice.Set(&cp)
				}
				a.authErr.Set(newDeviceErrorMessage(err))
			})
			return
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			sess.ForgetSecrets()
			a.post(func() {
				if a.newDeviceGen.Load() != gen || a.newDevice.Peek() != p {
					return
				}
				a.loggingIn.Set(false)
				a.authErr.Set(friendlyAuthError(err))
			})
			return
		}
		a.post(func() {
			if a.newDeviceGen.Load() != gen || a.newDevice.Peek() != p {
				sess.ForgetSecrets()
				return
			}
			p.Password = ""
			a.loggingIn.Set(false)
			a.authErr.Set("")
			a.rememberEmailAndServer(email, server)
			a.newDeviceGen.Add(1)
			a.newDevice.Set(nil)
			a.openRemoteSession(sess, v)
			a.saveAccountDeviceTrust(a.slotForSession(sess), sess, "email_otp")
			a.adoptDeviceTokenAfterLogin(sess, false, false)
		})
	}()
}

func newDeviceErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, bitwarden.ErrNewDeviceCodeRequired):
		return locales.NewDeviceErrCodeRequired()
	case errors.Is(err, bitwarden.ErrNewDeviceCodeExpired):
		return locales.NewDeviceErrCodeExpired()
	case errors.Is(err, bitwarden.ErrNewDeviceCodeInvalid):
		return locales.NewDeviceErrCodeInvalid()
	case errors.Is(err, bitwarden.ErrNewDeviceResendUnsupported):
		return locales.NewDeviceErrResendUnsupported()
	case errors.Is(err, bitwarden.ErrUnsupportedV2Encryption):
		return locales.AuthErrUnsupportedV2()
	case bitwarden.IsNetworkError(err):
		return locales.TwoFactorErrNetwork()
	default:
		return bitwarden.ErrorMessage(err)
	}
}
