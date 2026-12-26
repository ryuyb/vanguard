package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

const (
	ssoPhaseDiscovering = "discovering"
	ssoPhaseUnsupported = "unsupported"
	ssoPhaseConfigure   = "configure"
	ssoPhaseWaiting     = "waiting"
	ssoPhaseExchanging  = "exchanging"
	ssoPhaseTwoFactor   = "two_factor"
	ssoPhaseNewDevice   = "new_device"
	ssoPhaseUnlock      = "unlock"
	ssoPhaseError       = "error"
)

// ssoState holds the desktop SSO/OIDC browser sign-in flow. All ephemeral
// protocol secrets (PKCE verifier, state, nonce, ssoToken, authorization code,
// and pre-unlock tokens) live strictly inside bitwarden.SSOAuthFlow and
// bitwarden.SSOPendingUnlock in memory and are wiped immediately on cancel,
// timeout, error, or completion.
type ssoState struct {
	sso            *ui.Signal[*ssoPending]
	ssoGen         atomic.Uint64
	ssoMu          sync.Mutex
	ssoCancel      context.CancelFunc
	ssoFlow        *bitwarden.SSOAuthFlow
	ssoUnlock      *bitwarden.SSOPendingUnlock
	ssoCode        string
	ssoTimeout     time.Duration
	ssoDeviceKeyFn func(server, email string) []byte
}

func (s *ssoState) init() {
	s.sso = ui.NewSignal[*ssoPending](nil)
	s.ssoTimeout = bitwarden.DefaultSSOCallbackTimeout
}

type ssoPending struct {
	Server                string
	Email                 string
	OrgIdentifier         string
	OrgName               string
	Organizations         []bitwarden.SSOOrganization
	RequiresOrgIdentifier bool
	Phase                 string
	ErrorMsg              string
	TwoFactorProviders    []string
	TwoFactorProvider     string
	BrowserOpened         bool
	Busy                  bool
}

// beginSSO enters the SSO/OIDC flow for server (and optional email hint) and
// discovers whether the server allows SSO/OIDC and any verified organizations.
func (a *app) beginSSO(email, server string) {
	a.beginSSOWithOrg(email, server, "")
}

func (a *app) beginSSOWithOrg(email, server, presetOrg string) {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	email = bitwarden.NormalizeEmail(email)
	presetOrg = strings.TrimSpace(presetOrg)
	if server == "" {
		return
	}
	a.stopSSORequest()
	gen := a.ssoGen.Add(1)
	a.authErr.Set("")
	a.loggingIn.Set(false)

	ctx, cancel := context.WithCancel(context.Background())
	a.ssoMu.Lock()
	a.ssoCancel = cancel
	a.ssoMu.Unlock()

	a.sso.Set(&ssoPending{
		Server:        server,
		Email:         email,
		OrgIdentifier: presetOrg,
		Phase:         ssoPhaseDiscovering,
	})

	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(server)

	go func() {
		disc, err := bitwarden.DiscoverSSO(ctx, server, email, deviceID, tr)
		a.post(func() {
			if a.ssoGen.Load() != gen {
				return
			}
			if err != nil {
				a.sso.Set(&ssoPending{
					Server:        server,
					Email:         email,
					OrgIdentifier: presetOrg,
					Phase:         ssoPhaseError,
					ErrorMsg:      ssoErrorMessage(err),
				})
				return
			}
			if !disc.Supported {
				a.sso.Set(&ssoPending{
					Server:        server,
					Email:         email,
					OrgIdentifier: presetOrg,
					Phase:         ssoPhaseUnsupported,
					ErrorMsg:      locales.SsoErrUnsupported(),
				})
				return
			}
			selectedOrg := presetOrg
			selectedName := ""
			if selectedOrg == "" && len(disc.Organizations) > 0 {
				selectedOrg = disc.Organizations[0].Identifier
				selectedName = disc.Organizations[0].Name
			} else if selectedOrg != "" {
				for _, o := range disc.Organizations {
					if strings.EqualFold(o.Identifier, selectedOrg) {
						selectedName = o.Name
						break
					}
				}
			}
			a.sso.Set(&ssoPending{
				Server:                server,
				Email:                 email,
				OrgIdentifier:         selectedOrg,
				OrgName:               selectedName,
				Organizations:         disc.Organizations,
				RequiresOrgIdentifier: disc.RequiresOrgIdentifier,
				Phase:                 ssoPhaseConfigure,
			})
		})
	}()
}

// beginSSOReauthForSlot starts SSO re-authentication for a locked SSO account
// that has no master password (e.g. Key Connector or Trusted Device SSO after
// restart), without disturbing any other signed-in accounts.
func (a *app) beginSSOReauthForSlot(sl *accountSlot) {
	sl = a.slotOrFallback(sl)
	if sl == nil || sl.Session == nil {
		return
	}
	a.beginSSOWithOrg(sl.Session.Email, sl.Session.Server(), sl.Session.SSOOrgIdentifier)
}

// selectSSOOrganization chooses one of the discovered organizations on the
// configuration step.
func (a *app) selectSSOOrganization(org bitwarden.SSOOrganization) {
	p := a.sso.Peek()
	if p == nil || p.Phase != ssoPhaseConfigure {
		return
	}
	cp := *p
	cp.OrgIdentifier = org.Identifier
	cp.OrgName = org.Name
	a.authErr.Set("")
	a.sso.Set(&cp)
}

// startSSOBrowserFlow prevalidates the chosen organization, binds the loopback
// callback listener with PKCE/state/nonce, opens the system browser, and waits
// for the callback.
func (a *app) startSSOBrowserFlow(orgIdentifier string) {
	p := a.sso.Peek()
	if p == nil || p.Busy {
		return
	}
	orgIdentifier = strings.TrimSpace(orgIdentifier)
	if p.RequiresOrgIdentifier && orgIdentifier == "" {
		a.authErr.Set(locales.SsoErrOrgRequired())
		return
	}

	a.stopSSORequest()
	gen := a.ssoGen.Add(1)
	a.authErr.Set("")

	ctx, cancel := context.WithCancel(context.Background())
	a.ssoMu.Lock()
	a.ssoCancel = cancel
	timeout := a.ssoTimeout
	if timeout <= 0 {
		timeout = bitwarden.DefaultSSOCallbackTimeout
	}
	a.ssoMu.Unlock()

	base := *p
	base.OrgIdentifier = orgIdentifier
	base.Phase = ssoPhaseWaiting
	base.ErrorMsg = ""
	base.BrowserOpened = false
	base.Busy = true
	a.sso.Set(&base)

	deviceID := a.ensureDeviceID()
	tr := a.transportForServer(base.Server)
	texts := bitwarden.SSOCallbackPageTexts{
		Title:       locales.SsoPageTitle(),
		SuccessHead: locales.SsoPageSuccessHead(),
		SuccessBody: locales.SsoPageSuccessBody(),
		ErrorHead:   locales.SsoPageErrorHead(),
		ErrorBody:   locales.SsoPageErrorBody(),
		ExpiredHead: locales.SsoPageExpiredHead(),
		ExpiredBody: locales.SsoPageExpiredBody(),
	}

	go func() {
		flow, err := bitwarden.StartSSOFlow(ctx, bitwarden.SSOLoginParams{
			Server:        base.Server,
			Email:         base.Email,
			OrgIdentifier: orgIdentifier,
			DeviceID:      deviceID,
			Transport:     tr,
			Timeout:       timeout,
			PageTexts:     texts,
		})
		if err != nil {
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Busy = false
				if errors.Is(err, bitwarden.ErrSSOUnsupported) {
					cp.Phase = ssoPhaseUnsupported
				} else {
					cp.Phase = ssoPhaseError
				}
				cp.ErrorMsg = ssoErrorMessage(err)
				a.sso.Set(&cp)
			})
			return
		}

		a.ssoMu.Lock()
		if a.ssoGen.Load() != gen {
			a.ssoMu.Unlock()
			flow.Cancel()
			return
		}
		a.ssoFlow = flow
		a.ssoMu.Unlock()

		// Open the system browser from the UI thread so platform hooks and test
		// overrides run deterministically without logging the auth URL.
		browserErrCh := make(chan error, 1)
		a.post(func() {
			if a.ssoGen.Load() != gen {
				browserErrCh <- bitwarden.ErrSSOCancelled
				return
			}
			if openErr := a.openExternalURLWithErr(flow.AuthURL()); openErr != nil {
				browserErrCh <- openErr
				return
			}
			cp := base
			if flow.OrgName != "" {
				cp.OrgName = flow.OrgName
			}
			cp.Phase = ssoPhaseWaiting
			cp.BrowserOpened = true
			cp.Busy = false
			a.sso.Set(&cp)
			browserErrCh <- nil
		})

		if openErr := <-browserErrCh; openErr != nil {
			flow.Cancel()
			if errors.Is(openErr, bitwarden.ErrSSOCancelled) {
				return
			}
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Phase = ssoPhaseError
				cp.Busy = false
				cp.BrowserOpened = false
				cp.ErrorMsg = locales.SsoErrBrowserUnavailable()
				a.sso.Set(&cp)
			})
			return
		}

		code, err := flow.WaitCallback(ctx)
		if err != nil {
			flow.Close()
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Phase = ssoPhaseError
				cp.Busy = false
				cp.ErrorMsg = ssoErrorMessage(err)
				a.sso.Set(&cp)
			})
			return
		}

		a.post(func() {
			if a.ssoGen.Load() != gen {
				flow.Close()
				return
			}
			cp := base
			if flow.OrgName != "" {
				cp.OrgName = flow.OrgName
			}
			cp.Phase = ssoPhaseExchanging
			cp.Busy = true
			a.sso.Set(&cp)
		})

		a.runSSOCodeExchange(ctx, gen, flow, base, code, bitwarden.SSOExchangeOptions{})
	}()
}

// reopenSSOBrowser re-opens the active flow's authorization URL in the system
// browser while still waiting on the loopback callback.
func (a *app) reopenSSOBrowser() {
	a.ssoMu.Lock()
	flow := a.ssoFlow
	a.ssoMu.Unlock()
	if flow == nil {
		return
	}
	if err := a.openExternalURLWithErr(flow.AuthURL()); err != nil {
		a.authErr.Set(locales.SsoErrBrowserUnavailable())
	}
}

func (a *app) runSSOCodeExchange(ctx context.Context, gen uint64, flow *bitwarden.SSOAuthFlow, base ssoPending, code string, opts bitwarden.SSOExchangeOptions) {
	if len(opts.DeviceKey) == 0 && a.ssoDeviceKeyFn != nil {
		opts.DeviceKey = a.ssoDeviceKeyFn(base.Server, base.Email)
	}
	res, err := flow.ExchangeCode(ctx, code, opts)
	if err != nil {
		if ch, is2FA := bitwarden.IsTwoFactorChallenge(err); is2FA {
			a.ssoMu.Lock()
			if a.ssoGen.Load() != gen {
				a.ssoMu.Unlock()
				flow.Close()
				return
			}
			a.ssoCode = code
			a.ssoMu.Unlock()
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Phase = ssoPhaseTwoFactor
				cp.Busy = false
				cp.TwoFactorProviders = append([]string(nil), ch.Providers...)
				if supported := supportedTwoFactorProviders(ch.Providers); len(supported) > 0 {
					cp.TwoFactorProvider = supported[0]
				}
				a.authErr.Set("")
				a.sso.Set(&cp)
			})
			return
		}
		if _, isND := bitwarden.IsNewDeviceChallenge(err); isND {
			a.ssoMu.Lock()
			if a.ssoGen.Load() != gen {
				a.ssoMu.Unlock()
				flow.Close()
				return
			}
			a.ssoCode = code
			a.ssoMu.Unlock()
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Phase = ssoPhaseNewDevice
				cp.Busy = false
				a.authErr.Set("")
				a.sso.Set(&cp)
			})
			return
		}
		flow.Close()
		a.post(func() {
			if a.ssoGen.Load() != gen {
				return
			}
			cp := base
			cp.Phase = ssoPhaseError
			cp.Busy = false
			cp.ErrorMsg = ssoErrorMessage(err)
			a.sso.Set(&cp)
		})
		return
	}

	// Token exchange succeeded: clear temporary code and close loopback server.
	a.ssoMu.Lock()
	a.ssoCode = ""
	a.ssoFlow = nil
	a.ssoMu.Unlock()
	flow.Close()

	if res.Session != nil {
		v, serr := res.Session.Sync(ctx)
		if serr != nil {
			res.Session.ForgetSecrets()
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				cp := base
				cp.Phase = ssoPhaseError
				cp.Busy = false
				cp.ErrorMsg = friendlyAuthError(serr)
				a.sso.Set(&cp)
			})
			return
		}
		a.post(func() { a.finishSSOLogin(gen, res.Session, v) })
		return
	}

	if res.PendingUnlock != nil {
		a.ssoMu.Lock()
		if a.ssoGen.Load() != gen {
			a.ssoMu.Unlock()
			res.PendingUnlock.Cancel()
			return
		}
		a.ssoUnlock = res.PendingUnlock
		a.ssoMu.Unlock()
		a.post(func() {
			if a.ssoGen.Load() != gen {
				res.PendingUnlock.Cancel()
				return
			}
			cp := base
			cp.Email = res.PendingUnlock.Email
			cp.Phase = ssoPhaseUnlock
			cp.Busy = false
			cp.ErrorMsg = ""
			a.authErr.Set("")
			a.sso.Set(&cp)
		})
		return
	}

	a.post(func() {
		if a.ssoGen.Load() != gen {
			return
		}
		cp := base
		cp.Phase = ssoPhaseError
		cp.Busy = false
		cp.ErrorMsg = locales.SsoErrInvalidKeyMaterial()
		a.sso.Set(&cp)
	})
}

// submitSSOTwoFactor retries the pending SSO code exchange with a 2FA code.
func (a *app) submitSSOTwoFactor(code string) {
	p := a.sso.Peek()
	if p == nil || p.Phase != ssoPhaseTwoFactor || p.Busy {
		return
	}
	code = strings.TrimSpace(code)
	if code == "" {
		a.authErr.Set(locales.TwoFactorErrCodeRequired())
		return
	}
	a.ssoMu.Lock()
	flow := a.ssoFlow
	authCode := a.ssoCode
	a.ssoMu.Unlock()
	if flow == nil || authCode == "" {
		a.authErr.Set(locales.SsoErrDuplicateCallback())
		return
	}
	provider := p.TwoFactorProvider
	if provider == "" {
		provider = bitwarden.TwoFactorAuthenticator
	}
	gen := a.ssoGen.Load()
	cp := *p
	cp.Phase = ssoPhaseExchanging
	cp.Busy = true
	a.authErr.Set("")
	a.sso.Set(&cp)
	go a.runSSOCodeExchange(context.Background(), gen, flow, cp, authCode, bitwarden.SSOExchangeOptions{
		TwoFactor: &bitwarden.TwoFactorCredentials{Provider: provider, Code: code},
	})
}

// submitSSONewDeviceOTP retries the pending SSO code exchange with an emailed
// new-device OTP.
func (a *app) submitSSONewDeviceOTP(otp string) {
	p := a.sso.Peek()
	if p == nil || p.Phase != ssoPhaseNewDevice || p.Busy {
		return
	}
	otp = strings.TrimSpace(otp)
	if otp == "" {
		a.authErr.Set(locales.NewDeviceErrCodeRequired())
		return
	}
	a.ssoMu.Lock()
	flow := a.ssoFlow
	authCode := a.ssoCode
	a.ssoMu.Unlock()
	if flow == nil || authCode == "" {
		a.authErr.Set(locales.SsoErrDuplicateCallback())
		return
	}
	gen := a.ssoGen.Load()
	cp := *p
	cp.Phase = ssoPhaseExchanging
	cp.Busy = true
	a.authErr.Set("")
	a.sso.Set(&cp)
	go a.runSSOCodeExchange(context.Background(), gen, flow, cp, authCode, bitwarden.SSOExchangeOptions{
		NewDeviceOTP: otp,
	})
}

// submitSSOUnlock decrypts the server's wrapped user key using password after
// SSO authentication succeeded, syncs the vault, and opens the account slot.
func (a *app) submitSSOUnlock(password string, onErr func(string)) {
	p := a.sso.Peek()
	if p == nil || p.Phase != ssoPhaseUnlock || p.Busy {
		return
	}
	if password == "" {
		if onErr != nil {
			onErr(locales.AuthErrPasswordRequired())
		}
		return
	}
	a.ssoMu.Lock()
	pending := a.ssoUnlock
	a.ssoMu.Unlock()
	if pending == nil {
		if onErr != nil {
			onErr(locales.SsoErrCancelled())
		}
		return
	}

	gen := a.ssoGen.Load()
	cp := *p
	cp.Busy = true
	a.sso.Set(&cp)

	go func() {
		ctx := context.Background()
		sess, err := pending.UnlockWithMasterPassword(ctx, password)
		if err != nil {
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				restored := *p
				restored.Busy = false
				a.sso.Set(&restored)
				if onErr != nil {
					switch {
					case errors.Is(err, bitwarden.ErrUnsupportedV2Encryption):
						onErr(locales.AuthErrUnsupportedV2())
					case errors.Is(err, bitwarden.ErrSSOInvalidKeyMaterial):
						onErr(locales.SsoErrInvalidKeyMaterial())
					default:
						onErr(locales.AuthErrWrongPassword())
					}
				}
			})
			return
		}
		v, serr := sess.Sync(ctx)
		if serr != nil {
			sess.ForgetSecrets()
			a.post(func() {
				if a.ssoGen.Load() != gen {
					return
				}
				errState := *p
				errState.Phase = ssoPhaseError
				errState.Busy = false
				errState.ErrorMsg = friendlyAuthError(serr)
				a.sso.Set(&errState)
			})
			return
		}
		a.post(func() { a.finishSSOLogin(gen, sess, v) })
	}()
}

func (a *app) finishSSOLogin(gen uint64, sess *bitwarden.Session, v vault.Vault) {
	if a.ssoGen.Load() != gen {
		sess.ForgetSecrets()
		return
	}
	a.stopSSORequest()
	a.sso.Set(nil)
	a.authErr.Set("")
	a.loggingIn.Set(false)
	a.rememberEmailAndServer(sess.Email, sess.Server())
	a.openRemoteSession(sess, v)
	a.saveAccountDeviceTrust(a.slotForSession(sess), sess, "sso")
	a.adoptDeviceTokenAfterLogin(sess, false, false)
}

func (a *app) stopSSORequest() {
	a.ssoMu.Lock()
	cancel := a.ssoCancel
	a.ssoCancel = nil
	flow := a.ssoFlow
	a.ssoFlow = nil
	unlock := a.ssoUnlock
	a.ssoUnlock = nil
	a.ssoCode = ""
	a.ssoMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if flow != nil {
		flow.Cancel()
	}
	if unlock != nil {
		unlock.Cancel()
	}
}

// cancelSSO aborts any active SSO discovery, loopback wait, or post-SSO unlock,
// wipes all ephemeral tokens/PKCE material from memory, writes nothing to disk,
// and leaves all existing accounts completely unchanged.
func (a *app) cancelSSO() {
	a.ssoGen.Add(1)
	a.stopSSORequest()
	a.sso.Set(nil)
	a.authErr.Set("")
	a.loggingIn.Set(false)
}

func (a *app) resetSSOState() {
	a.cancelSSO()
}

func ssoErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, bitwarden.ErrSSOUnsupported):
		return locales.SsoErrUnsupported()
	case errors.Is(err, bitwarden.ErrSSOOrgMisconfigured):
		return locales.SsoErrOrgMisconfigured()
	case errors.Is(err, bitwarden.ErrSSOCancelled):
		return locales.SsoErrCancelled()
	case errors.Is(err, bitwarden.ErrSSOTimeout):
		return locales.SsoErrTimeout()
	case errors.Is(err, bitwarden.ErrSSOInvalidState),
		errors.Is(err, bitwarden.ErrSSOInvalidNonce),
		errors.Is(err, bitwarden.ErrSSOInvalidCallback),
		errors.Is(err, bitwarden.ErrSSOUntrustedURL),
		errors.Is(err, bitwarden.ErrSSOCallbackFailed):
		return locales.SsoErrInvalidCallback()
	case errors.Is(err, bitwarden.ErrSSODuplicateCallback):
		return locales.SsoErrDuplicateCallback()
	case errors.Is(err, bitwarden.ErrSSODeviceApprovalRequired):
		return locales.SsoErrDeviceApprovalRequired()
	case errors.Is(err, bitwarden.ErrSSOInvalidKeyMaterial):
		return locales.SsoErrInvalidKeyMaterial()
	case errors.Is(err, bitwarden.ErrUnsupportedV2Encryption):
		return locales.AuthErrUnsupportedV2()
	case bitwarden.IsNetworkError(err):
		return locales.TwoFactorErrNetwork()
	default:
		return friendlyAuthError(err)
	}
}
