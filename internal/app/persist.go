package app

import (
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// ensureDeviceID returns the stable device ID for this installation, creating
// and persisting one on first use.
func (a *app) ensureDeviceID() string {
	if a.deviceID == "" {
		a.deviceID = crypto.RandomID()
	}
	return a.deviceID
}

func updatePersistedAccountFromSession(acc *persistedAccount, sess *bitwarden.Session, syncedAt time.Time) {
	if acc == nil || sess == nil {
		return
	}
	acc.SyncedAt = syncedAt
	if sess.UserID != "" {
		acc.UserID = sess.UserID
	}
	if sess.Name != "" {
		acc.Name = sess.Name
	}
	if sess.Email != "" {
		acc.Email = sess.Email
	}
	if sess.EncryptedPrivateKey != "" {
		acc.EncryptedPrivateKey = sess.EncryptedPrivateKey
	}
	if sess.AccountKeys != nil {
		acc.AccountKeys = sess.AccountKeys.Clone()
	}
	if sess.UserKeyID != "" {
		acc.UserKeyID = sess.UserKeyID
	}
	if sess.EncryptedUserKey != "" {
		acc.EncryptedUserKey = sess.EncryptedUserKey
	}
	if sess.KDF.Iterations > 0 {
		acc.KDF = sess.KDF
	}
	if sess.KeyBindingHash != "" {
		acc.KeyBindingHash = sess.KeyBindingHash
	}
}

func (a *app) slotForSession(sess *bitwarden.Session) *accountSlot {
	if sess == nil {
		return nil
	}
	for _, sl := range a.slots {
		if sl.Session == sess {
			return sl
		}
	}
	return nil
}

// wireSlotSessionPersistence connects sl's session hooks to its isolated cache
// file and its entry in state.json.
func (a *app) wireSlotSessionPersistence(sl *accountSlot) {
	if sl == nil || sl.Session == nil || a.store == nil {
		return
	}
	store := a.store
	sess := sl.Session
	accID := sl.ID
	legacyRoot := sl.LegacyRoot

	sess.OnTokens = func(enc string) {
		if err := store.updateState(func(st *persistedState) {
			for i := range st.Accounts {
				if st.Accounts[i].ID == accID {
					st.Accounts[i].EncryptedTokens = enc
				}
			}
			if st.Account != nil && (st.Account.ID == accID || st.ActiveAccountID == accID) {
				st.Account.EncryptedTokens = enc
			}
		}); err != nil {
			log.Printf("saving refreshed tokens: %v", err)
		}
	}
	sess.OnSnapshot = func(snap bitwarden.VaultSnapshot) {
		if err := store.saveVaultCacheFor(accID, legacyRoot, snap); err != nil {
			log.Printf("saving vault cache: %v", err)
			return
		}
		if err := store.updateState(func(st *persistedState) {
			for i := range st.Accounts {
				if st.Accounts[i].ID == accID {
					updatePersistedAccountFromSession(&st.Accounts[i], sess, snap.SyncedAt)
				}
			}
			if st.Account != nil && (st.Account.ID == accID || st.ActiveAccountID == accID) {
				updatePersistedAccountFromSession(st.Account, sess, snap.SyncedAt)
			}
		}); err != nil {
			log.Printf("updating sync state: %v", err)
		}
	}
}

func persistedAccountFromSlot(sl *accountSlot) persistedAccount {
	sess := sl.Session
	sealed := ""
	var endpoints bitwarden.Endpoints
	var kdf crypto.KDFParams
	var userID, encUserKey, encPrivateKey, userKeyID, bindingHash, authMethod, ssoOrg string
	var accountKeys *bitwarden.AccountKeys
	var noMasterPassword bool
	server := sl.Account.Server
	email := sl.Account.Email
	syncedAt := sl.LastSyncedAt
	if sess != nil {
		server = sess.Server()
		endpoints = sess.Endpoints()
		email = sess.Email
		userID = sess.UserID
		authMethod = sess.AuthMethod
		ssoOrg = sess.SSOOrgIdentifier
		noMasterPassword = sess.NoMasterPassword
		kdf = sess.KDF
		encUserKey = sess.EncryptedUserKey
		encPrivateKey = sess.EncryptedPrivateKey
		accountKeys = sess.AccountKeys.Clone()
		userKeyID = sess.UserKeyID
		if sess.KeyBindingHash == "" && encUserKey != "" {
			sess.KeyBindingHash = encUserKeyHash(encUserKey)
		}
		bindingHash = sess.KeyBindingHash
		sealed = sess.SealedTokens()
		if sealed == "" && !sess.Locked() {
			if enc, err := sess.SealTokens(); err == nil {
				sealed = enc
				sess.EncryptedTokens = enc
			}
		}
		if snap := sess.Snapshot(); !snap.SyncedAt.IsZero() {
			syncedAt = snap.SyncedAt
		}
	}
	if syncedAt.IsZero() {
		syncedAt = time.Now().UTC()
	}
	return persistedAccount{
		ID:                      sl.ID,
		LegacyRoot:              sl.LegacyRoot,
		Label:                   sl.Account.Label,
		ColorIndex:              sl.ColorIndex,
		Server:                  server,
		Endpoints:               endpoints,
		Email:                   email,
		UserID:                  userID,
		Name:                    sl.Account.Name,
		Hint:                    sl.Account.Hint,
		AuthMethod:              authMethod,
		SSOOrgIdentifier:        ssoOrg,
		NoMasterPassword:        noMasterPassword,
		KDF:                     kdf,
		EncryptedUserKey:        encUserKey,
		KeyBindingHash:          bindingHash,
		EncryptedPrivateKey:     encPrivateKey,
		AccountKeys:             accountKeys,
		UserKeyID:               userKeyID,
		EncryptedTokens:         sealed,
		EncryptedTwoFactorToken: sl.EncryptedTwoFactorToken,
		TimeoutAction:           sl.TimeoutAction,
		SyncedAt:                syncedAt,
	}
}

// deviceTrustForSignIn returns the sealed trusted-device token saved for
// this server and email, if any, so a sign-in can present it before the
// server asks for a second step.
func (a *app) deviceTrustForSignIn(server, email string) (bitwarden.DeviceTrust, bool) {
	sl := a.findMatchingSlot(server, "", email)
	if sl != nil && sl.EncryptedTwoFactorToken != "" && sl.Session != nil && sl.Session.EncryptedUserKey != "" {
		return bitwarden.DeviceTrust{
			EncryptedToken:   sl.EncryptedTwoFactorToken,
			EncryptedUserKey: sl.Session.EncryptedUserKey,
		}, true
	}
	return a.loadTrustedDevice(server, email)
}

// deviceTrustKey normalizes the server and email that key a trusted-device
// token.
func deviceTrustKey(server, email string) (string, string) {
	return normalizeServerKey(server), strings.ToLower(strings.TrimSpace(email))
}

func (a *app) saveTrustedDevice(server, email, sealed, encryptedUserKey string) {
	if a.store == nil || sealed == "" || encryptedUserKey == "" {
		return
	}
	serverKey, emailKey := deviceTrustKey(server, email)
	if err := a.store.updateState(func(st *persistedState) {
		for i := range st.TrustedDevices {
			if normalized, normalizedEmail := deviceTrustKey(st.TrustedDevices[i].Server, st.TrustedDevices[i].Email); normalized == serverKey && normalizedEmail == emailKey {
				st.TrustedDevices[i] = persistedTrustedDevice{
					Server:           serverKey,
					Email:            emailKey,
					EncryptedToken:   sealed,
					EncryptedUserKey: encryptedUserKey,
				}
				return
			}
		}
		st.TrustedDevices = append(st.TrustedDevices, persistedTrustedDevice{
			Server:           serverKey,
			Email:            emailKey,
			EncryptedToken:   sealed,
			EncryptedUserKey: encryptedUserKey,
		})
	}); err != nil {
		log.Printf("saving trusted device: %v", err)
	}
}

func (a *app) removeTrustedDevice(server, email string) {
	if a.store == nil {
		return
	}
	serverKey, emailKey := deviceTrustKey(server, email)
	if err := a.store.updateState(func(st *persistedState) {
		kept := st.TrustedDevices[:0]
		for _, d := range st.TrustedDevices {
			if normalized, normalizedEmail := deviceTrustKey(d.Server, d.Email); normalized == serverKey && normalizedEmail == emailKey {
				continue
			}
			kept = append(kept, d)
		}
		st.TrustedDevices = kept
	}); err != nil {
		log.Printf("removing trusted device: %v", err)
	}
}

func (a *app) loadTrustedDevice(server, email string) (bitwarden.DeviceTrust, bool) {
	if a.store == nil {
		return bitwarden.DeviceTrust{}, false
	}
	st, err := a.store.loadState()
	if err != nil {
		return bitwarden.DeviceTrust{}, false
	}
	serverKey, emailKey := deviceTrustKey(server, email)
	for _, d := range st.TrustedDevices {
		if normalized, normalizedEmail := deviceTrustKey(d.Server, d.Email); normalized == serverKey && normalizedEmail == emailKey {
			if d.EncryptedToken == "" || d.EncryptedUserKey == "" {
				return bitwarden.DeviceTrust{}, false
			}
			return bitwarden.DeviceTrust{EncryptedToken: d.EncryptedToken, EncryptedUserKey: d.EncryptedUserKey}, true
		}
	}
	return bitwarden.DeviceTrust{}, false
}

// adoptDeviceTokenAfterLogin stores or clears the trusted-device token
// after a successful sign-in. remember is the user's "Remember this
// device" choice; usedTrust says the sign-in presented an existing token.
// Only a token the server actually returned is persisted, sealed with the
// user key; when the server did not issue one nothing extra is stored.
func (a *app) adoptDeviceTokenAfterLogin(sess *bitwarden.Session, remember, usedTrust bool) {
	if sess == nil {
		return
	}
	sl := a.slotForSession(sess)
	sealed, err := sess.SealTwoFactorToken()
	if err != nil {
		sealed = ""
	}
	sess.ClearTwoFactorToken()
	switch {
	case sealed != "" && (remember || usedTrust):
		if sl != nil {
			sl.EncryptedTwoFactorToken = sealed
		}
		a.saveTrustedDevice(sess.Server(), sess.Email, sealed, sess.EncryptedUserKey)
	case usedTrust:
		// The server accepted the existing trusted device without
		// issuing a fresh token (current Vaultwarden), or refreshed it
		// without returning one; the saved token remains valid.
		if sl != nil && sl.EncryptedTwoFactorToken == "" {
			if trust, ok := a.loadTrustedDevice(sess.Server(), sess.Email); ok {
				sl.EncryptedTwoFactorToken = trust.EncryptedToken
			}
		}
		if sl != nil && sl.EncryptedTwoFactorToken != "" {
			a.saveTrustedDevice(sess.Server(), sess.Email, sl.EncryptedTwoFactorToken, sess.EncryptedUserKey)
		}
	default:
		// Remember was not chosen, or the server did not issue a token:
		// nothing extra is persisted.
		if sl != nil {
			sl.EncryptedTwoFactorToken = ""
		}
		a.removeTrustedDevice(sess.Server(), sess.Email)
	}
	if sl != nil && a.store != nil {
		a.persistSlotSession(sl)
	}
}

// clearDeviceTrust forgets the saved trusted-device token for an account
// after the server rejected it and answered a fresh challenge.
func (a *app) clearDeviceTrust(server, email string) {
	a.removeTrustedDevice(server, email)
	sl := a.findMatchingSlot(server, "", email)
	if sl == nil || sl.EncryptedTwoFactorToken == "" {
		return
	}
	sl.EncryptedTwoFactorToken = ""
	if a.store != nil {
		a.persistSlotSession(sl)
	}
}

// persistAllAccounts writes all signed-in remote accounts, active selection,
// and form state to state.json.
func (a *app) persistAllAccounts() {
	if err := a.persistAllAccountsErr(); err != nil {
		log.Printf("saving session state: %v", err)
	}
}

// persistAllAccountsErr is persistAllAccounts with the write error returned,
// for operations that must react to a failed local save (such as a changed
// master password or KDF that cannot be kept locally).
func (a *app) persistAllAccountsErr() error {
	if a.store == nil {
		return nil
	}
	var list []persistedAccount
	var activeAcc *persistedAccount
	activeID := ""
	if sl := a.activeSlot(); sl != nil {
		activeID = sl.ID
	}
	for _, sl := range a.slots {
		if sl.Session == nil {
			continue
		}
		if sl.Session.DeviceID() != "" {
			a.deviceID = sl.Session.DeviceID()
		}
		pa := persistedAccountFromSlot(sl)
		list = append(list, pa)
		if sl.ID == activeID {
			cp := pa
			activeAcc = &cp
		}
	}
	if activeAcc == nil && len(list) > 0 {
		cp := list[0]
		activeAcc = &cp
		activeID = cp.ID
	}
	merged := a.isMergedViewPeek() && len(list) > 1
	return a.store.updateState(func(st *persistedState) {
		st.Version = persistVersion
		st.DeviceID = a.deviceID
		st.Server = a.server
		st.SavedEmail = a.savedEmail
		st.RememberEmail = a.rememberEmail
		st.Accounts = list
		st.Account = activeAcc
		st.ActiveAccountID = activeID
		st.MergedAccounts = merged
	})
}

// persistAccountSelection updates the active account and merged-view flag in
// state.json without rewriting vault caches.
func (a *app) persistAccountSelection() {
	if a.store == nil || len(a.slots) == 0 {
		return
	}
	a.persistAllAccounts()
}

// persistSlotSession writes sl's metadata, sealed tokens, and vault cache to
// disk while preserving all other signed-in accounts.
func (a *app) persistSlotSession(sl *accountSlot) {
	if a.store == nil || sl == nil || sl.Session == nil {
		return
	}
	sess := sl.Session
	if sess.DeviceID() != "" {
		a.deviceID = sess.DeviceID()
	}
	snap := sess.Snapshot()
	if !snap.SyncedAt.IsZero() {
		sl.LastSyncedAt = snap.SyncedAt
	} else if sl.LastSyncedAt.IsZero() {
		sl.LastSyncedAt = time.Now().UTC()
	}
	if a.activeSlot() == sl {
		a.lastSyncedAt = sl.LastSyncedAt
	}
	a.persistAllAccounts()
	if snap.Version != 0 {
		if err := a.store.saveVaultCacheFor(sl.ID, sl.LegacyRoot, snap); err != nil {
			log.Printf("saving vault cache: %v", err)
		}
	}
}

// persistSlotKeyChange saves metadata after a master-password or KDF change
// and returns a write error instead of only logging it, because a failure
// must sign the affected account out locally rather than keep a stale wrapped
// key on disk.
func (a *app) persistSlotKeyChange(sl *accountSlot) error {
	if a.store == nil || sl == nil || sl.Session == nil {
		return nil
	}
	return a.persistAllAccountsErr()
}

// persistActiveSession writes the active account metadata, sealed tokens,
// form preferences, and current encrypted vault snapshot to disk.
func (a *app) persistActiveSession(sess *bitwarden.Session) {
	if a.store == nil || sess == nil {
		return
	}
	if sl := a.slotForSession(sess); sl != nil {
		a.persistSlotSession(sl)
		return
	}
	// Legacy test callers call persistActiveSession directly before registering
	// a slot: persist at root so single-account tests observe identical files.
	a.deviceID = sess.DeviceID()
	sealed := sess.SealedTokens()
	if sealed == "" && !sess.Locked() {
		if enc, err := sess.SealTokens(); err == nil {
			sealed = enc
			sess.EncryptedTokens = enc
		}
	}
	snap := sess.Snapshot()
	syncedAt := snap.SyncedAt
	if syncedAt.IsZero() {
		syncedAt = time.Now().UTC()
	}
	a.lastSyncedAt = syncedAt
	id := makeAccountID(sess.Server(), sess.UserID, sess.Email)
	acc := &persistedAccount{
		ID:                  id,
		LegacyRoot:          true,
		Server:              sess.Server(),
		Endpoints:           sess.Endpoints(),
		Email:               sess.Email,
		UserID:              sess.UserID,
		Name:                a.account.Name,
		Hint:                a.account.Hint,
		KDF:                 sess.KDF,
		EncryptedUserKey:    sess.EncryptedUserKey,
		KeyBindingHash:      sess.KeyBindingHash,
		EncryptedPrivateKey: sess.EncryptedPrivateKey,
		AccountKeys:         sess.AccountKeys.Clone(),
		UserKeyID:           sess.UserKeyID,
		EncryptedTokens:     sealed,
		SyncedAt:            syncedAt,
	}
	if err := a.store.updateState(func(st *persistedState) {
		st.Version = persistVersion
		st.DeviceID = a.deviceID
		st.Server = a.server
		st.SavedEmail = a.savedEmail
		st.RememberEmail = a.rememberEmail
		st.Account = acc
		st.Accounts = []persistedAccount{*acc}
		st.ActiveAccountID = id
	}); err != nil {
		log.Printf("saving session state: %v", err)
	}
	if snap.Version != 0 {
		if err := a.store.saveVaultCache(snap); err != nil {
			log.Printf("saving vault cache: %v", err)
		}
	}
}

// clearPersistedSlot removes a single account's local cache, Touch ID, and PIN
// files and updates state.json. When no accounts remain, recents are wiped too.
func (a *app) clearPersistedSlot(sl *accountSlot) {
	if a.store == nil {
		return
	}
	if sl != nil {
		if err := a.store.removeAccountFiles(sl.ID, sl.LegacyRoot); err != nil {
			log.Printf("removing account files: %v", err)
		}
	}
	if len(a.slots) == 0 {
		if err := a.store.removeRecent(); err != nil {
			log.Printf("removing recent items: %v", err)
		}
		if err := a.store.removeIconCache(); err != nil {
			log.Printf("removing icon cache: %v", err)
		}
	}
	a.persistAllAccounts()
}

// clearPersistedSession removes the persisted account, encrypted vault cache,
// and Quick Access recents on sign-out while preserving server & remembered email.
func (a *app) clearPersistedSession() {
	if a.store == nil {
		return
	}
	if err := a.store.removeVaultCache(); err != nil {
		log.Printf("removing vault cache: %v", err)
	}
	if err := a.store.removeRecent(); err != nil {
		log.Printf("removing recent items: %v", err)
	}
	if err := a.store.removeTouchID(); err != nil {
		log.Printf("removing touch id enrollment: %v", err)
	}
	if err := a.store.removePIN(); err != nil {
		log.Printf("removing pin enrollment: %v", err)
	}
	if err := a.store.removeDeviceTrust(); err != nil {
		log.Printf("removing device trust: %v", err)
	}
	if err := a.store.removeGeneratorHistory(); err != nil {
		log.Printf("removing generator history: %v", err)
	}
	if err := a.store.removeIconCache(); err != nil {
		log.Printf("removing icon cache: %v", err)
	}
	if err := a.store.updateState(func(st *persistedState) {
		st.DeviceID = a.deviceID
		st.Server = a.server
		st.SavedEmail = a.savedEmail
		st.RememberEmail = a.rememberEmail
		st.Account = nil
		st.Accounts = nil
		st.ActiveAccountID = ""
		st.MergedAccounts = false
	}); err != nil {
		log.Printf("clearing session state: %v", err)
	}
}

// savePreferences writes the user's preferences to state.json without
// disturbing the persisted accounts or form settings.
func (a *app) savePreferences() {
	if a.store == nil {
		return
	}
	p := a.prefs
	if err := a.store.updateState(func(st *persistedState) {
		cp := p
		st.Preferences = &cp
	}); err != nil {
		log.Printf("saving preferences: %v", err)
	}
}

// clearVaultCache deletes the local offline vault cache file for the active
// account (or all accounts when in merged view); the next sync rebuilds it.
func (a *app) clearVaultCache() error {
	a.clearWebsiteIconsAll()
	if a.store == nil {
		return nil
	}
	if sl := a.activeSlot(); sl != nil {
		return a.store.removeVaultCacheFor(sl.ID, sl.LegacyRoot)
	}
	return a.store.removeVaultCache()
}

// restorePersisted loads saved preferences and, when one or more active
// accounts exist on disk (supporting both v1 single-account and v2
// multi-account state.json), rebuilds locked sessions ready for offline or
// online unlock.
func (a *app) restorePersisted() bool {
	if a.store == nil {
		return false
	}
	st, err := a.store.loadState()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("loading session state: %v", err)
		}
		return false
	}
	if st.Preferences != nil {
		a.prefs = normalizePreferences(*st.Preferences)
		a.syncPrefsSignals()
	}
	a.deviceID = st.DeviceID
	if st.Server != "" {
		a.server = st.Server
	}
	if len(st.ServerTransports) > 0 {
		for k, v := range st.ServerTransports {
			a.serverTransports[normalizeServerKey(k)] = v
		}
	}
	if st.Transport != nil {
		a.transport = *st.Transport
		if st.Server != "" {
			if _, exists := a.serverTransports[normalizeServerKey(st.Server)]; !exists {
				a.serverTransports[normalizeServerKey(st.Server)] = *st.Transport
			}
		}
		if err := a.applyTransport(); err != nil {
			log.Printf("restoring server connection options: %v", err)
		}
	}
	a.rememberEmail = st.RememberEmail
	if st.RememberEmail {
		a.savedEmail = st.SavedEmail
	}

	// Build account list from v2 Accounts or migrate legacy v1 Account.
	persisted := st.Accounts
	migratedV1 := false
	if len(persisted) == 0 && st.Account != nil {
		acc := *st.Account
		if acc.ID == "" {
			acc.ID = makeAccountID(acc.Server, acc.UserID, acc.Email)
		}
		acc.LegacyRoot = true
		persisted = []persistedAccount{acc}
		migratedV1 = true
	}

	a.slots = nil
	for idx, acc := range persisted {
		if acc.Server == "" || acc.Email == "" {
			continue
		}
		if !acc.NoMasterPassword && (acc.EncryptedUserKey == "" || acc.KDF.Iterations <= 0) {
			continue
		}
		id := acc.ID
		if id == "" {
			id = makeAccountID(acc.Server, acc.UserID, acc.Email)
		}
		tr := a.transportForServer(acc.Server)
		sess := bitwarden.RestoreSession(bitwarden.RestoreParams{
			Server:              acc.Server,
			DeviceID:            a.ensureDeviceID(),
			Endpoints:           acc.Endpoints,
			Email:               acc.Email,
			UserID:              acc.UserID,
			Name:                acc.Name,
			Hint:                acc.Hint,
			AuthMethod:          acc.AuthMethod,
			SSOOrgIdentifier:    acc.SSOOrgIdentifier,
			NoMasterPassword:    acc.NoMasterPassword,
			KDF:                 acc.KDF,
			EncryptedUserKey:    acc.EncryptedUserKey,
			KeyBindingHash:      acc.KeyBindingHash,
			EncryptedPrivateKey: acc.EncryptedPrivateKey,
			AccountKeys:         acc.AccountKeys.Clone(),
			UserKeyID:           acc.UserKeyID,
			EncryptedTokens:     acc.EncryptedTokens,
			Transport:           tr,
		})
		if sess.KeyBindingHash == "" && acc.EncryptedUserKey != "" {
			sess.KeyBindingHash = encUserKeyHash(acc.EncryptedUserKey)
		}
		name := acc.Name
		if name == "" {
			name = displayName(acc.Email)
		}
		colorIdx := acc.ColorIndex
		if colorIdx == 0 && idx > 0 {
			colorIdx = idx
		}
		sl := newAccountSlot(id, account{
			Name:   name,
			Email:  acc.Email,
			Hint:   acc.Hint,
			Server: acc.Server,
			Label:  acc.Label,
		}, sess, vault.Vault{}, true, acc.LegacyRoot || (migratedV1 && idx == 0), colorIdx)
		sl.EncryptedTwoFactorToken = acc.EncryptedTwoFactorToken
		if acc.TimeoutAction != "" {
			sl.TimeoutAction = normalizeTimeoutAction(acc.TimeoutAction)
		}
		sl.LastSyncedAt = acc.SyncedAt
		a.wireSlotSessionPersistence(sl)
		a.slots = append(a.slots, sl)
	}
	if len(a.slots) == 0 {
		return false
	}
	for _, sl := range a.slots {
		if sl.EncryptedTwoFactorToken == "" {
			if trust, ok := a.loadTrustedDevice(sl.Account.Server, sl.Account.Email); ok {
				sl.EncryptedTwoFactorToken = trust.EncryptedToken
			}
		}
	}

	active := a.slotByID(st.ActiveAccountID)
	if active == nil {
		active = a.slots[0]
	}
	a.mergedAccounts.Set(st.MergedAccounts && len(a.slots) > 1)
	// Cold start into the lock screen is the only transition that auto-prompts
	// Touch ID; manual and automatic locks keep the unlock screen quiet.
	a.bioAutoPromptArmed = true
	a.projectSlot(active)
	a.locked.Set(true)
	a.screen.Set(screenVault)
	for _, sl := range a.slots {
		a.refreshSlotBiometricState(sl)
		a.refreshSlotPINState(sl)
		a.refreshSlotDeviceTrustState(sl)
	}
	a.projectSlot(active)
	return true
}
