package app

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
)

const (
	persistVersion = 2
	touchIDVersion = 1
	pinVersion     = 1
)

// pinEnrollment is stored in PathUserData/pin.json (0600).
// In "session" mode it stores only the userKey-encrypted PIN so an app restart
// requires the master password (or Touch ID) before re-hydrating the in-memory
// PIN envelope. In "persistent" mode it stores the Argon2id + AES-256-GCM PIN
// envelope and failed attempt counter so cold starts can unlock directly.
type pinEnrollment struct {
	Version              int                 `json:"version"`
	Mode                 string              `json:"mode"` // "session" or "persistent"
	UserID               string              `json:"userId"`
	Server               string              `json:"server"`
	EncryptedUserKeyHash string              `json:"encryptedUserKeyHash"`
	UserKeyEncryptedPIN  string              `json:"userKeyEncryptedPin,omitempty"`
	Envelope             *crypto.PINEnvelope `json:"envelope,omitempty"`
	FailedAttempts       int                 `json:"failedAttempts,omitempty"`
}

// touchIDEnrollment is stored in PathUserData/touchid.json (0600). It holds
// only the Secure Enclave key handle (opaque hardware-bound blob) and the
// AES-256-GCM encrypted user key; never plaintext key material.
type touchIDEnrollment struct {
	Version              int    `json:"version"`
	UserID               string `json:"userId"`
	Server               string `json:"server"`
	EncryptedUserKeyHash string `json:"encryptedUserKeyHash"`
	SEBlob               []byte `json:"seBlob"`
	EphemeralPublicKey   []byte `json:"ephemeralPublicKey"`
	Salt                 []byte `json:"salt"`
	Nonce                []byte `json:"nonce"`
	Ciphertext           []byte `json:"ciphertext"`
	Tag                  []byte `json:"tag"`
}

// persistedState is stored in PathUserData/state.json. It never holds the
// master password, master key, user key, or plaintext OAuth tokens: the user
// key is wrapped by the stretched master key (EncryptedUserKey), and the
// OAuth tokens are encrypted under the user key (EncryptedTokens).
type persistedState struct {
	Version         int                `json:"version"`
	DeviceID        string             `json:"deviceId,omitempty"`
	Server          string             `json:"server,omitempty"`
	SavedEmail      string             `json:"savedEmail,omitempty"`
	RememberEmail   bool               `json:"rememberEmail,omitempty"`
	Account         *persistedAccount  `json:"account,omitempty"`
	Accounts        []persistedAccount `json:"accounts,omitempty"`
	ActiveAccountID string             `json:"activeAccountId,omitempty"`
	MergedAccounts  bool               `json:"mergedAccounts,omitempty"`
	Preferences     *Preferences       `json:"preferences,omitempty"`
	// Transport holds the server's connection options: extra headers a
	// reverse proxy in front of it asks for, and a private CA certificate.
	// They belong to the server address, not the account, so they survive
	// sign-out and are kept while the same server address is used.
	Transport        *bitwarden.TransportOptions           `json:"transport,omitempty"`
	ServerTransports map[string]bitwarden.TransportOptions `json:"serverTransports,omitempty"`
	// TrustedDevices keeps the sealed "Remember this device" tokens by
	// server and email, so a device the server trusts stays trusted across
	// a sign-out. Each token is sealed with that account's user key; the
	// wrapped user key needed to unseal it with the master password is stored
	// beside it, just as in the account entries.
	TrustedDevices []persistedTrustedDevice `json:"trustedDevices,omitempty"`
}

type persistedTrustedDevice struct {
	Server           string `json:"server"`
	Email            string `json:"email"`
	EncryptedToken   string `json:"encryptedToken"`
	EncryptedUserKey string `json:"encryptedUserKey"`
}

type persistedAccount struct {
	ID                      string              `json:"id,omitempty"`
	LegacyRoot              bool                `json:"legacyRoot,omitempty"`
	Label                   string              `json:"label,omitempty"`
	ColorIndex              int                 `json:"colorIndex,omitempty"`
	Server                  string              `json:"server"`
	Endpoints               bitwarden.Endpoints `json:"endpoints"`
	Email                   string              `json:"email"`
	UserID                  string              `json:"userId"`
	Name                    string              `json:"name,omitempty"`
	Hint                    string              `json:"hint,omitempty"`
	KDF                     crypto.KDFParams    `json:"kdf"`
	EncryptedUserKey        string              `json:"encryptedUserKey"`
	KeyBindingHash          string              `json:"keyBindingHash,omitempty"`
	EncryptedPrivateKey     string              `json:"encryptedPrivateKey,omitempty"`
	EncryptedTokens         string              `json:"encryptedTokens,omitempty"`
	EncryptedTwoFactorToken string              `json:"encryptedTwoFactorToken,omitempty"`
	SyncedAt                time.Time           `json:"syncedAt,omitzero"`
}

// persistStore serializes atomic reads and writes to the app's user-data
// directory (state.json and the encrypted vault-cache.json).
type persistStore struct {
	dir string
	mu  sync.Mutex
}

func newPersistStore(dir string) *persistStore {
	if dir == "" {
		return nil
	}
	return &persistStore{dir: dir}
}

func newUserDataStore() *persistStore {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Printf("user data path: %v", err)
		return nil
	}
	return newPersistStore(dir)
}

func (p *persistStore) statePath() string      { return filepath.Join(p.dir, "state.json") }
func (p *persistStore) vaultCachePath() string { return filepath.Join(p.dir, "vault-cache.json") }
func (p *persistStore) recentPath() string     { return filepath.Join(p.dir, "recent-apps.json") }
func (p *persistStore) touchIDPath() string    { return filepath.Join(p.dir, "touchid.json") }
func (p *persistStore) pinPath() string        { return filepath.Join(p.dir, "pin.json") }

func (p *persistStore) generatorHistoryPath() string {
	return filepath.Join(p.dir, "generator-history.json")
}

func (p *persistStore) accountDir(accountID string) string {
	return filepath.Join(p.dir, "accounts", accountID)
}

func (p *persistStore) vaultCachePathFor(accountID string, legacyRoot bool) string {
	if accountID == "" || legacyRoot {
		return p.vaultCachePath()
	}
	return filepath.Join(p.accountDir(accountID), "vault-cache.json")
}

func (p *persistStore) touchIDPathFor(accountID string, legacyRoot bool) string {
	if accountID == "" || legacyRoot {
		return p.touchIDPath()
	}
	return filepath.Join(p.accountDir(accountID), "touchid.json")
}

func (p *persistStore) pinPathFor(accountID string, legacyRoot bool) string {
	if accountID == "" || legacyRoot {
		return p.pinPath()
	}
	return filepath.Join(p.accountDir(accountID), "pin.json")
}

// generatorHistoryPathFor is the per-account encrypted generator history
// file: accounts/<accountId>/generator-history.json, or the legacy root file
// for the first/root account.
func (p *persistStore) generatorHistoryPathFor(accountID string, legacyRoot bool) string {
	if accountID == "" || legacyRoot {
		return p.generatorHistoryPath()
	}
	return filepath.Join(p.accountDir(accountID), "generator-history.json")
}

// readGeneratorHistoryFor reads a raw generator-history envelope, rejecting
// files over the expected maximum size before parsing.
func (p *persistStore) readGeneratorHistoryFor(accountID string, legacyRoot bool) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.generatorHistoryPathFor(accountID, legacyRoot))
	if err != nil {
		return nil, err
	}
	if len(data) > crypto.GeneratorHistoryMaxSize {
		clear(data)
		return nil, errors.New("generator history file too large")
	}
	return data, nil
}

// writeGeneratorHistoryFor atomically replaces the account's encrypted
// generator-history file with 0600 permissions.
func (p *persistStore) writeGeneratorHistoryFor(accountID string, legacyRoot bool, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return writeFileAtomic(p.generatorHistoryPathFor(accountID, legacyRoot), data, 0o600)
}

func (p *persistStore) removeGeneratorHistoryFor(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.generatorHistoryPathFor(accountID, legacyRoot)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) removeGeneratorHistory() error {
	return p.removeGeneratorHistoryFor("", true)
}

func (p *persistStore) loadState() (persistedState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadStateLocked()
}

func (p *persistStore) loadStateLocked() (persistedState, error) {
	data, err := os.ReadFile(p.statePath())
	if err != nil {
		return persistedState{}, err
	}
	var st persistedState
	if err := json.Unmarshal(data, &st); err != nil {
		return persistedState{}, err
	}
	return st, nil
}

func (p *persistStore) saveStateLocked(st persistedState) error {
	if st.Version == 0 {
		st.Version = persistVersion
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.statePath(), data, 0o600)
}

func (p *persistStore) updateState(fn func(st *persistedState)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, err := p.loadStateLocked()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// Corrupt or unreadable state file: start clean rather than failing
		// future saves forever.
		st = persistedState{Version: persistVersion}
	}
	fn(&st)
	return p.saveStateLocked(st)
}

func (p *persistStore) loadVaultCache() (bitwarden.VaultSnapshot, error) {
	return p.loadVaultCacheFor("", true)
}

func (p *persistStore) loadVaultCacheFor(accountID string, legacyRoot bool) (bitwarden.VaultSnapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.vaultCachePathFor(accountID, legacyRoot))
	if err != nil {
		return bitwarden.VaultSnapshot{}, err
	}
	var snap bitwarden.VaultSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return bitwarden.VaultSnapshot{}, err
	}
	return snap, nil
}

func (p *persistStore) saveVaultCache(snap bitwarden.VaultSnapshot) error {
	return p.saveVaultCacheFor("", true, snap)
}

func (p *persistStore) saveVaultCacheFor(accountID string, legacyRoot bool, snap bitwarden.VaultSnapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if snap.Version == 0 {
		snap.Version = 1
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return writeFileAtomic(p.vaultCachePathFor(accountID, legacyRoot), data, 0o600)
}

func (p *persistStore) removeVaultCache() error {
	return p.removeVaultCacheFor("", true)
}

func (p *persistStore) removeVaultCacheFor(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.vaultCachePathFor(accountID, legacyRoot)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) removeAccountFiles(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if accountID == "" || legacyRoot {
		for _, path := range []string{p.vaultCachePath(), p.touchIDPath(), p.pinPath(), p.generatorHistoryPath()} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	if err := os.RemoveAll(p.accountDir(accountID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) removeRecent() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.recentPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) loadTouchIDFor(accountID string, legacyRoot bool) (touchIDEnrollment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.touchIDPathFor(accountID, legacyRoot))
	if err != nil {
		return touchIDEnrollment{}, err
	}
	var e touchIDEnrollment
	if err := json.Unmarshal(data, &e); err != nil {
		return touchIDEnrollment{}, err
	}
	return e, nil
}

func (p *persistStore) saveTouchIDFor(accountID string, legacyRoot bool, e touchIDEnrollment) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Version == 0 {
		e.Version = touchIDVersion
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.touchIDPathFor(accountID, legacyRoot), data, 0o600)
}

func (p *persistStore) removeTouchID() error {
	return p.removeTouchIDFor("", true)
}

func (p *persistStore) removeTouchIDFor(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.touchIDPathFor(accountID, legacyRoot)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) loadPIN() (pinEnrollment, error) {
	return p.loadPINFor("", true)
}

func (p *persistStore) loadPINFor(accountID string, legacyRoot bool) (pinEnrollment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.pinPathFor(accountID, legacyRoot))
	if err != nil {
		return pinEnrollment{}, err
	}
	var e pinEnrollment
	if err := json.Unmarshal(data, &e); err != nil {
		return pinEnrollment{}, err
	}
	return e, nil
}

func (p *persistStore) savePIN(e pinEnrollment) error {
	return p.savePINFor("", true, e)
}

func (p *persistStore) savePINFor(accountID string, legacyRoot bool, e pinEnrollment) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Version == 0 {
		e.Version = pinVersion
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.pinPathFor(accountID, legacyRoot), data, 0o600)
}

func (p *persistStore) removePIN() error {
	return p.removePINFor("", true)
}

func (p *persistStore) removePINFor(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.pinPathFor(accountID, legacyRoot)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// writeFileAtomic writes data to a temp file in the same directory with perm
// and renames it into place so crashes never leave a half-written JSON file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vanguard-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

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
	var userID, encUserKey, encPrivateKey, bindingHash string
	server := sl.Account.Server
	email := sl.Account.Email
	syncedAt := sl.LastSyncedAt
	if sess != nil {
		server = sess.Server()
		endpoints = sess.Endpoints()
		email = sess.Email
		userID = sess.UserID
		kdf = sess.KDF
		encUserKey = sess.EncryptedUserKey
		encPrivateKey = sess.EncryptedPrivateKey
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
	twoFactorToken := sl.EncryptedTwoFactorToken
	if twoFactorToken == "" && sess != nil && !sess.Locked() {
		if enc, err := sess.SealTwoFactorToken(); err == nil && enc != "" {
			twoFactorToken = enc
			sl.EncryptedTwoFactorToken = enc
		}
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
		KDF:                     kdf,
		EncryptedUserKey:        encUserKey,
		KeyBindingHash:          bindingHash,
		EncryptedPrivateKey:     encPrivateKey,
		EncryptedTokens:         sealed,
		EncryptedTwoFactorToken: twoFactorToken,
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

// sealedTwoFactorTokenForSession seals a session's memory-only token for
// the legacy single-account persistence path.
func (a *app) sealedTwoFactorTokenForSession(sess *bitwarden.Session) string {
	if sess == nil || sess.Locked() {
		return ""
	}
	enc, err := sess.SealTwoFactorToken()
	if err != nil {
		return ""
	}
	return enc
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
		ID:                      id,
		LegacyRoot:              true,
		Server:                  sess.Server(),
		Endpoints:               sess.Endpoints(),
		Email:                   sess.Email,
		UserID:                  sess.UserID,
		Name:                    a.account.Name,
		Hint:                    a.account.Hint,
		KDF:                     sess.KDF,
		EncryptedUserKey:        sess.EncryptedUserKey,
		KeyBindingHash:          sess.KeyBindingHash,
		EncryptedPrivateKey:     sess.EncryptedPrivateKey,
		EncryptedTokens:         sealed,
		EncryptedTwoFactorToken: a.sealedTwoFactorTokenForSession(sess),
		SyncedAt:                syncedAt,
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
	if err := a.store.removeGeneratorHistory(); err != nil {
		log.Printf("removing generator history: %v", err)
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
		if acc.Server == "" || acc.Email == "" || acc.EncryptedUserKey == "" || acc.KDF.Iterations <= 0 {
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
			KDF:                 acc.KDF,
			EncryptedUserKey:    acc.EncryptedUserKey,
			KeyBindingHash:      acc.KeyBindingHash,
			EncryptedPrivateKey: acc.EncryptedPrivateKey,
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
	}
	a.projectSlot(active)
	return true
}
