package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

const (
	deviceLoginStarting   = "starting"
	deviceLoginWaiting    = "waiting"
	deviceLoginCompleting = "completing"
	deviceLoginDenied     = "denied"
	deviceLoginExpired    = "expired"
	deviceLoginError      = "error"

	defaultDeviceLoginPollInterval = 2 * time.Second
	defaultDeviceLoginTimeout      = 5 * time.Minute
)

// deviceLoginState holds the requesting client's in-flight passwordless
// Login-with-Device state. Ephemeral RSA private keys and access codes live
// strictly inside deviceLoginReq in memory and are wiped immediately on
// cancel, denial, timeout, error, or completion.
type deviceLoginState struct {
	deviceLogin             *ui.Signal[*deviceLoginPending]
	deviceLoginGen          atomic.Uint64
	deviceLoginMu           sync.Mutex
	deviceLoginCancel       context.CancelFunc
	deviceLoginReq          *bitwarden.PendingLoginRequest
	deviceLoginPollInterval time.Duration
	deviceLoginTimeout      time.Duration
}

func (s *deviceLoginState) init() {
	s.deviceLogin = ui.NewSignal[*deviceLoginPending](nil)
	s.deviceLoginPollInterval = defaultDeviceLoginPollInterval
	s.deviceLoginTimeout = defaultDeviceLoginTimeout
}

type deviceLoginPending struct {
	Server            string
	Email             string
	RequestID         string
	DeviceType        string
	Origin            string
	FingerprintPhrase string
	CreatedAt         time.Time
	ExpiresAt         time.Time
	Status            string
	ErrorMsg          string
}

// startDeviceLogin initiates a passwordless Login-with-Device request on
// server for email and transitions to the waiting screen showing the same
// account, server, source device, and 5-word matching code that the approving
// device will display.
func (a *app) startDeviceLogin(email, server string) {
	email = bitwarden.NormalizeEmail(email)
	if email == "" || strings.TrimSpace(server) == "" {
		return
	}
	a.stopDeviceLoginRequest()
	gen := a.deviceLoginGen.Add(1)
	a.authErr.Set("")
	a.loggingIn.Set(false)

	ctx, cancel := context.WithCancel(context.Background())
	a.deviceLoginMu.Lock()
	a.deviceLoginCancel = cancel
	pollInterval := a.deviceLoginPollInterval
	if pollInterval <= 0 {
		pollInterval = defaultDeviceLoginPollInterval
	}
	waitTimeout := a.deviceLoginTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultDeviceLoginTimeout
	}
	a.deviceLoginMu.Unlock()

	a.deviceLogin.Set(&deviceLoginPending{
		Server: server,
		Email:  email,
		Status: deviceLoginStarting,
	})

	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(server)

	go func() {
		req, err := bitwarden.StartDeviceLogin(ctx, server, email, deviceID, tr)
		if err != nil {
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					return
				}
				a.deviceLogin.Set(&deviceLoginPending{
					Server:   server,
					Email:    email,
					Status:   deviceLoginError,
					ErrorMsg: deviceLoginErrorMessage(err),
				})
			})
			return
		}

		a.deviceLoginMu.Lock()
		if a.deviceLoginGen.Load() != gen {
			a.deviceLoginMu.Unlock()
			req.Cancel()
			return
		}
		a.deviceLoginReq = req
		a.deviceLoginMu.Unlock()

		deadline := time.Now().UTC().Add(waitTimeout)
		if !req.ExpiresAt.IsZero() && req.ExpiresAt.Before(deadline) {
			deadline = req.ExpiresAt
		}
		baseSnap := deviceLoginPending{
			Server:            req.Server,
			Email:             req.Email,
			RequestID:         req.ID,
			DeviceType:        req.DeviceType,
			Origin:            req.Origin,
			FingerprintPhrase: req.FingerprintPhrase,
			CreatedAt:         req.CreationDate,
			ExpiresAt:         deadline,
			Status:            deviceLoginWaiting,
		}
		a.post(func() {
			if a.deviceLoginGen.Load() != gen {
				return
			}
			cp := baseSnap
			a.deviceLogin.Set(&cp)
		})

		a.pollDeviceLoginLoop(ctx, gen, req, baseSnap, pollInterval, deadline)
	}()
}

func (a *app) pollDeviceLoginLoop(ctx context.Context, gen uint64, req *bitwarden.PendingLoginRequest, baseSnap deviceLoginPending, pollInterval time.Duration, deadline time.Time) {
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()

	for {
		if time.Now().UTC().After(deadline) {
			req.Cancel()
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					return
				}
				cp := baseSnap
				cp.Status = deviceLoginExpired
				cp.ErrorMsg = locales.DeviceLoginExpired()
				a.deviceLogin.Set(&cp)
			})
			return
		}

		select {
		case <-ctx.Done():
			req.Cancel()
			return
		case <-timer.C:
		}

		status, resp, err := req.Poll(ctx)
		if ctx.Err() != nil {
			req.Cancel()
			return
		}
		switch status {
		case bitwarden.AuthRequestDenied:
			req.Cancel()
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					return
				}
				cp := baseSnap
				cp.Status = deviceLoginDenied
				cp.ErrorMsg = locales.DeviceLoginDenied()
				a.deviceLogin.Set(&cp)
			})
			return
		case bitwarden.AuthRequestExpired:
			req.Cancel()
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					return
				}
				cp := baseSnap
				cp.Status = deviceLoginExpired
				cp.ErrorMsg = locales.DeviceLoginExpired()
				a.deviceLogin.Set(&cp)
			})
			return
		case bitwarden.AuthRequestApproved:
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					return
				}
				cp := baseSnap
				cp.Status = deviceLoginCompleting
				a.deviceLogin.Set(&cp)
			})
			sess, cerr := req.Complete(ctx, resp)
			if cerr != nil {
				if sess != nil {
					sess.ForgetSecrets()
				}
				a.post(func() {
					if a.deviceLoginGen.Load() != gen {
						return
					}
					cp := baseSnap
					cp.Status = deviceLoginError
					cp.ErrorMsg = deviceLoginErrorMessage(cerr)
					a.deviceLogin.Set(&cp)
				})
				return
			}
			v, serr := sess.Sync(ctx)
			if serr != nil {
				sess.ForgetSecrets()
				a.post(func() {
					if a.deviceLoginGen.Load() != gen {
						return
					}
					cp := baseSnap
					cp.Status = deviceLoginError
					cp.ErrorMsg = friendlyAuthError(serr)
					a.deviceLogin.Set(&cp)
				})
				return
			}
			a.post(func() {
				if a.deviceLoginGen.Load() != gen {
					sess.ForgetSecrets()
					return
				}
				a.stopDeviceLoginRequest()
				a.deviceLogin.Set(nil)
				a.authErr.Set("")
				a.rememberEmailAndServer(baseSnap.Email, baseSnap.Server)
				a.openRemoteSession(sess, v)
				a.saveAccountDeviceTrust(a.slotForSession(sess), sess, "device_approval")
				a.adoptDeviceTokenAfterLogin(sess, false, false)
			})
			return
		default:
			// Still pending (or transient network error): keep polling until deadline.
			_ = err
			timer.Reset(pollInterval)
		}
	}
}

func (a *app) stopDeviceLoginRequest() {
	a.deviceLoginMu.Lock()
	cancel := a.deviceLoginCancel
	a.deviceLoginCancel = nil
	req := a.deviceLoginReq
	a.deviceLoginReq = nil
	a.deviceLoginMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if req != nil {
		req.Cancel()
	}
}

// cancelDeviceLogin aborts the active passwordless login wait, wipes the
// ephemeral RSA private key and access code, and returns to the login form.
func (a *app) cancelDeviceLogin() {
	a.deviceLoginGen.Add(1)
	a.stopDeviceLoginRequest()
	a.deviceLogin.Set(nil)
	a.authErr.Set("")
}

func (a *app) resetDeviceLoginState() {
	a.cancelDeviceLogin()
}

func deviceLoginErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, bitwarden.ErrAuthRequestUnsupported):
		return locales.DeviceLoginErrUnsupported()
	case errors.Is(err, bitwarden.ErrAuthRequestDeviceUnknown):
		return locales.DeviceLoginErrUnknownDevice()
	case errors.Is(err, bitwarden.ErrAuthRequestDenied):
		return locales.DeviceLoginDenied()
	case errors.Is(err, bitwarden.ErrAuthRequestExpired):
		return locales.DeviceLoginExpired()
	case errors.Is(err, bitwarden.ErrAuthRequestInvalidKey):
		return locales.DeviceLoginErrInvalidKey()
	case errors.Is(err, bitwarden.ErrUnsupportedV2Encryption):
		return locales.AuthErrUnsupportedV2()
	case bitwarden.IsNetworkError(err):
		return locales.TwoFactorErrNetwork()
	default:
		if ch, ok := bitwarden.IsNewDeviceChallenge(err); ok {
			return ch.Error()
		}
		if _, ok := bitwarden.IsTwoFactorChallenge(err); ok {
			return locales.TwoFactorTitle()
		}
		return bitwarden.ErrorMessage(err)
	}
}
