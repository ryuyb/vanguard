package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/locales"
)

// deviceTrustRecord is the sealed local trusted-device metadata stored per
// account in device-trust.json (0600, encrypted under an HKDF key derived from
// the account's user key). It never holds plaintext passwords, keys, or tokens.
type deviceTrustRecord struct {
	Source     string    `json:"source"`
	VerifiedAt time.Time `json:"verifiedAt"`
}

// saveAccountDeviceTrust seals and persists per-account local trusted-device
// material after a verified sign-in (new-device email OTP, device approval, or
// verified password sign-in). Only called once the session is unlocked and
// verified; cancelled/failed/expired challenges never call this.
func (a *app) saveAccountDeviceTrust(sl *accountSlot, sess *bitwarden.Session, source string) {
	sl = a.slotOrFallback(sl)
	if sl == nil || sess == nil || sess.Locked() {
		return
	}
	if a.store == nil {
		if sl.DeviceTrusted != nil {
			sl.DeviceTrusted.Set(true)
		}
		return
	}
	uk, err := sess.ExportUserKey()
	if err != nil {
		return
	}
	defer clear(uk)

	payload, err := json.Marshal(deviceTrustRecord{
		Source:     source,
		VerifiedAt: time.Now().UTC(),
	})
	if err != nil {
		return
	}
	devID := sess.DeviceID()
	if devID == "" {
		devID = a.ensureDeviceID()
	}
	env, err := crypto.SealDeviceTrust(uk, sl.ID, sess.Server(), sess.Email, devID, payload)
	if err != nil {
		log.Printf("sealing device trust: %v", err)
		return
	}
	if err := a.store.saveDeviceTrustFor(sl.ID, sl.LegacyRoot, *env); err != nil {
		log.Printf("saving device trust: %v", err)
		return
	}
	if sl.DeviceTrusted != nil {
		sl.DeviceTrusted.Set(true)
	}
	a.bumpAccountsRev()
}

// refreshSlotDeviceTrustState updates sl.DeviceTrusted from its persisted
// per-account device-trust.json envelope. When the session is unlocked, the
// envelope's AAD binding and GCM tag are verified against the session's user key.
func (a *app) refreshSlotDeviceTrustState(sl *accountSlot) {
	if sl == nil || sl.DeviceTrusted == nil {
		return
	}
	if a.store == nil {
		return
	}
	env, err := a.store.loadDeviceTrustFor(sl.ID, sl.LegacyRoot)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("loading device trust: %v", err)
		}
		sl.DeviceTrusted.Set(false)
		return
	}
	sess := sl.Session
	if sess == nil || sess.Locked() {
		// While locked we cannot unwrap GCM with the user key; report presence
		// only if the envelope header matches this account/server/device.
		devID := a.deviceID
		if sess != nil && sess.DeviceID() != "" {
			devID = sess.DeviceID()
		}
		matches := env.AccountID == sl.ID &&
			normalizeServerKey(env.Server) == normalizeServerKey(sl.Account.Server) &&
			deviceTrustMatchesDevice(env.DeviceID, devID)
		sl.DeviceTrusted.Set(matches)
		return
	}
	uk, err := sess.ExportUserKey()
	if err != nil {
		sl.DeviceTrusted.Set(false)
		return
	}
	defer clear(uk)
	devID := sess.DeviceID()
	if devID == "" {
		devID = a.deviceID
	}
	if _, err := crypto.OpenDeviceTrust(uk, &env, sl.ID, sess.Server(), sess.Email, devID); err != nil {
		sl.DeviceTrusted.Set(false)
		return
	}
	sl.DeviceTrusted.Set(true)
}

func deviceTrustMatchesDevice(stored, current string) bool {
	if current == "" {
		return stored != ""
	}
	return stored == current
}

// clearSlotDeviceTrustOnSignOut revokes local trusted-device material and
// clears server-side device token binding for sl alone on sign-out, without
// disturbing any other signed-in accounts.
func (a *app) clearSlotDeviceTrustOnSignOut(sl *accountSlot, sess *bitwarden.Session) {
	if sl != nil {
		a.clearSlotAuthApprovalState(sl)
		if sl.DeviceTrusted != nil {
			sl.DeviceTrusted.Set(false)
		}
		if a.store != nil {
			if err := a.store.removeDeviceTrustFor(sl.ID, sl.LegacyRoot); err != nil {
				log.Printf("removing device trust: %v", err)
			}
		}
	} else if a.store != nil {
		if err := a.store.removeDeviceTrust(); err != nil {
			log.Printf("removing device trust: %v", err)
		}
	}
	// Best-effort server-side device token clear before secrets are wiped.
	// Uses a detached client snapshot (deviceID + endpoints + transport) so
	// sign-out completes immediately even when offline.
	if sess != nil && sess.API != nil && sess.DeviceID() != "" {
		api := bitwarden.NewClientWith(sess.Server(), sess.DeviceID(), sess.Endpoints())
		_ = api.SetTransport(sess.API.Transport())
		if tok := sess.Token(); tok != "" {
			api.SetTokens(tok, "")
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = api.ClearDeviceToken(ctx)
		}()
	}
}

// revokeSlotDeviceTrust explicitly revokes local trusted-device material AND
// the remembered-device 2FA token for sl alone (triggered from Account detail).
// Other signed-in accounts are untouched.
func (a *app) revokeSlotDeviceTrust(sl *accountSlot) {
	if sl == nil {
		return
	}
	a.clearSlotAuthApprovalState(sl)
	if sl.DeviceTrusted != nil {
		sl.DeviceTrusted.Set(false)
	}
	if a.store != nil {
		if err := a.store.removeDeviceTrustFor(sl.ID, sl.LegacyRoot); err != nil {
			log.Printf("removing device trust: %v", err)
		}
	}
	server := sl.Account.Server
	email := sl.Account.Email
	if sl.Session != nil {
		if sl.Session.Server() != "" {
			server = sl.Session.Server()
		}
		if sl.Session.Email != "" {
			email = sl.Session.Email
		}
	}
	sl.EncryptedTwoFactorToken = ""
	a.removeTrustedDevice(server, email)
	if a.store != nil && sl.Session != nil {
		a.persistSlotSession(sl)
	}
	if sl.Session != nil && sl.Session.API != nil && !sl.Locked.Peek() && !sl.Session.Locked() {
		sess := sl.Session
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = sess.ClearDeviceToken(ctx)
		}()
	}
	if a.accountNotice != nil {
		a.accountNotice.Set(locales.AccountNoticeDeviceTrustRevoked())
	}
	a.bumpAccountsRev()
}
