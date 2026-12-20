package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"vanguard/internal/crypto"
)

// TwoFactorChallenge is what the token endpoint answers when a sign-in
// needs a second step: 400 invalid_grant with the providers the account
// has enabled. It is an error because the sign-in did not finish; the
// caller asks for the code and tries again with TwoFactor.
type TwoFactorChallenge struct {
	// Providers are the enabled providers as the server numbers them:
	// "0" authenticator app (TOTP), "1" email, "8" recovery code. Others
	// (Duo, YubiKey, WebAuthn) are listed but this app cannot complete
	// them.
	Providers []string
	// EmailHint is the masked address a provider "1" code goes to, when
	// the server sends one in TwoFactorProviders2.
	EmailHint string
}

func (e *TwoFactorChallenge) Error() string { return "two-step verification is required" }

// The providers this app can complete.
const (
	TwoFactorAuthenticator = "0"
	TwoFactorEmail         = "1"
	TwoFactorRecoveryCode  = "8"
)

// SupportsTwoFactorProvider reports whether this app can submit a code for
// the provider id.
func SupportsTwoFactorProvider(provider string) bool {
	switch provider {
	case TwoFactorAuthenticator, TwoFactorEmail, TwoFactorRecoveryCode:
		return true
	}
	return false
}

// IsTwoFactorChallenge reports whether err is the server asking for a
// two-step verification code.
func IsTwoFactorChallenge(err error) (*TwoFactorChallenge, bool) {
	if c, ok := errors.AsType[*TwoFactorChallenge](err); ok {
		return c, true
	}
	return nil, false
}

// parseTwoFactorChallenge reads the token endpoint's 2FA answer out of an
// APIError, or returns nil when it is something else.
func parseTwoFactorChallenge(ae *APIError) *TwoFactorChallenge {
	if ae == nil || ae.Code != "invalid_grant" || len(ae.TwoFactor) == 0 {
		return nil
	}
	c := &TwoFactorChallenge{Providers: append([]string(nil), ae.TwoFactor...)}
	if ae.TwoFactorProviders2 != nil {
		// Provider "1" carries {"Email": "a***@example.com"}.
		if raw, ok := ae.TwoFactorProviders2["1"]; ok && len(raw) > 0 {
			var info struct {
				Email string `json:"Email"`
			}
			if json.Unmarshal(raw, &info) == nil {
				c.EmailHint = info.Email
			}
		}
	}
	return c
}

// TwoFactorCredentials is the second step a sign-in added after a
// TwoFactorChallenge: the provider id and the code the user typed, plus
// whether the server should remember this device.
type TwoFactorCredentials struct {
	Provider string
	Code     string
	Remember bool
}

// OpenSessionWithTwoFactor is OpenSessionWithTransport completing a
// two-step sign-in: the password grant carries twoFactorProvider and
// twoFactorToken. provider is a provider id from the challenge: "0"
// authenticator app, "1" email, "8" recovery code. Remember asks the
// server to remember this device for next time.
func OpenSessionWithTwoFactor(ctx context.Context, server, email, password, deviceID string, tr TransportOptions, tf TwoFactorCredentials) (*Session, error) {
	if err := validateTwoFactor(tf); err != nil {
		return nil, err
	}
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return nil, err
	}
	api.initEndpoints(ctx)

	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		return nil, err
	}
	hash := crypto.MasterPasswordHash(mk, password)
	tok, err := api.loginWithTwoFactor(ctx, email, hash, tf)
	if err != nil {
		return nil, err
	}
	return sessionFromToken(api, email, kdf, mk, tok)
}

// loginWithTwoFactor is login with the two-step fields the official clients
// send: the provider id, the code, and whether to remember the device.
func (c *Client) loginWithTwoFactor(ctx context.Context, email, hash string, tf TwoFactorCredentials) (*tokenResponse, error) {
	if err := validateTwoFactor(tf); err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("username", email)
	form.Set("password", hash)
	form.Set("scope", "api offline_access")
	form.Set("client_id", "desktop")
	form.Set("deviceType", fmt.Sprint(deviceType()))
	form.Set("deviceIdentifier", c.deviceID)
	form.Set("deviceName", "vanguard")
	form.Set("twoFactorProvider", tf.Provider)
	form.Set("twoFactorToken", strings.TrimSpace(tf.Code))
	if tf.Remember {
		form.Set("twoFactorRemember", "1")
	} else {
		form.Set("twoFactorRemember", "0")
	}
	return c.tokenExchange(ctx, form)
}

// SendEmailTwoFactorCode asks the server to email the two-step login code
// for the account: POST /api/two-factor/send-email-login, which takes the
// email and the master password hash (the same value the password grant
// sends) and needs no access token. Call it after a TwoFactorChallenge
// lists provider "1" and before submitting the emailed code. tr carries the
// session's transport (private CA, proxy headers).
func SendEmailTwoFactorCode(ctx context.Context, server, email, password, deviceID string, tr TransportOptions) error {
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return err
	}
	api.initEndpoints(ctx)
	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return err
	}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		return err
	}
	hash := crypto.MasterPasswordHash(mk, password)
	body := map[string]string{
		"email":              email,
		"masterPasswordHash": hash,
	}
	if err := api.do(ctx, http.MethodPost, api.ep.API+"/two-factor/send-email-login", body, nil, nil); err != nil {
		return err
	}
	return nil
}

func validateTwoFactor(tf TwoFactorCredentials) error {
	if tf.Provider == "" {
		return errors.New("a two-step verification provider is required")
	}
	if !SupportsTwoFactorProvider(tf.Provider) {
		return errors.New("two-step verification provider is not supported by this app")
	}
	if strings.TrimSpace(tf.Code) == "" {
		return errors.New("enter the verification code")
	}
	return nil
}
