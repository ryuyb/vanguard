package app

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
)

const (
	persistVersion = 1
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
	Version       int               `json:"version"`
	DeviceID      string            `json:"deviceId,omitempty"`
	Server        string            `json:"server,omitempty"`
	SavedEmail    string            `json:"savedEmail,omitempty"`
	RememberEmail bool              `json:"rememberEmail,omitempty"`
	Account       *persistedAccount `json:"account,omitempty"`
	Preferences   *Preferences      `json:"preferences,omitempty"`
	// Transport holds the server's connection options: extra headers a
	// reverse proxy in front of it asks for, and a private CA certificate.
	// They belong to the server address, not the account, so they survive
	// sign-out and are kept while the same server address is used.
	Transport *bitwarden.TransportOptions `json:"transport,omitempty"`
}

type persistedAccount struct {
	Server              string              `json:"server"`
	Endpoints           bitwarden.Endpoints `json:"endpoints"`
	Email               string              `json:"email"`
	UserID              string              `json:"userId"`
	Name                string              `json:"name,omitempty"`
	Hint                string              `json:"hint,omitempty"`
	KDF                 crypto.KDFParams    `json:"kdf"`
	EncryptedUserKey    string              `json:"encryptedUserKey"`
	EncryptedPrivateKey string              `json:"encryptedPrivateKey,omitempty"`
	EncryptedTokens     string              `json:"encryptedTokens,omitempty"`
	SyncedAt            time.Time           `json:"syncedAt,omitzero"`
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
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.vaultCachePath())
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
	p.mu.Lock()
	defer p.mu.Unlock()
	if snap.Version == 0 {
		snap.Version = persistVersion
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return writeFileAtomic(p.vaultCachePath(), data, 0o600)
}

func (p *persistStore) removeVaultCache() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.vaultCachePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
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

func (p *persistStore) loadTouchID() (touchIDEnrollment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.touchIDPath())
	if err != nil {
		return touchIDEnrollment{}, err
	}
	var e touchIDEnrollment
	if err := json.Unmarshal(data, &e); err != nil {
		return touchIDEnrollment{}, err
	}
	return e, nil
}

func (p *persistStore) saveTouchID(e touchIDEnrollment) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Version == 0 {
		e.Version = touchIDVersion
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.touchIDPath(), data, 0o600)
}

func (p *persistStore) removeTouchID() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.touchIDPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) loadPIN() (pinEnrollment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.pinPath())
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
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Version == 0 {
		e.Version = pinVersion
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.pinPath(), data, 0o600)
}

func (p *persistStore) removePIN() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.pinPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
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

// wireSessionPersistence connects a session's token-refresh and snapshot
// hooks to the local persistStore.
func (a *app) wireSessionPersistence(sess *bitwarden.Session) {
	if sess == nil || a.store == nil {
		return
	}
	store := a.store
	sess.OnTokens = func(enc string) {
		if err := store.updateState(func(st *persistedState) {
			if st.Account != nil {
				st.Account.EncryptedTokens = enc
			}
		}); err != nil {
			log.Printf("saving refreshed tokens: %v", err)
		}
	}
	sess.OnSnapshot = func(snap bitwarden.VaultSnapshot) {
		if err := store.saveVaultCache(snap); err != nil {
			log.Printf("saving vault cache: %v", err)
			return
		}
		if err := store.updateState(func(st *persistedState) {
			if st.Account != nil {
				st.Account.SyncedAt = snap.SyncedAt
				if sess.UserID != "" {
					st.Account.UserID = sess.UserID
				}
				if sess.Name != "" {
					st.Account.Name = sess.Name
				}
				if sess.Email != "" {
					st.Account.Email = sess.Email
				}
				if sess.EncryptedPrivateKey != "" {
					st.Account.EncryptedPrivateKey = sess.EncryptedPrivateKey
				}
			}
		}); err != nil {
			log.Printf("updating sync state: %v", err)
		}
	}
}

// persistActiveSession writes the active account metadata, sealed tokens,
// form preferences, and current encrypted vault snapshot to disk.
func (a *app) persistActiveSession(sess *bitwarden.Session) {
	if a.store == nil || sess == nil {
		return
	}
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
	acc := &persistedAccount{
		Server:              sess.Server(),
		Endpoints:           sess.Endpoints(),
		Email:               sess.Email,
		UserID:              sess.UserID,
		Name:                a.account.Name,
		Hint:                a.account.Hint,
		KDF:                 sess.KDF,
		EncryptedUserKey:    sess.EncryptedUserKey,
		EncryptedPrivateKey: sess.EncryptedPrivateKey,
		EncryptedTokens:     sealed,
		SyncedAt:            syncedAt,
	}
	if err := a.store.updateState(func(st *persistedState) {
		st.DeviceID = a.deviceID
		st.Server = a.server
		st.SavedEmail = a.savedEmail
		st.RememberEmail = a.rememberEmail
		st.Account = acc
	}); err != nil {
		log.Printf("saving session state: %v", err)
	}
	if snap.Version != 0 {
		if err := a.store.saveVaultCache(snap); err != nil {
			log.Printf("saving vault cache: %v", err)
		}
	}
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
	if err := a.store.updateState(func(st *persistedState) {
		st.DeviceID = a.deviceID
		st.Server = a.server
		st.SavedEmail = a.savedEmail
		st.RememberEmail = a.rememberEmail
		st.Account = nil
	}); err != nil {
		log.Printf("clearing session state: %v", err)
	}
}

// savePreferences writes the user's preferences to state.json without
// disturbing the persisted account or form settings.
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

// clearVaultCache deletes the local offline vault cache file while keeping
// the signed-in account intact; the next sync rebuilds it.
func (a *app) clearVaultCache() error {
	if a.store == nil {
		return nil
	}
	return a.store.removeVaultCache()
}

// restorePersisted loads saved preferences and, when an active account exists
// on disk, rebuilds a locked session so the app launches on the unlock screen
// ready for offline or online unlock.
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
	if st.Transport != nil {
		a.transport = *st.Transport
		if err := a.applyTransport(); err != nil {
			log.Printf("restoring server connection options: %v", err)
		}
	}
	a.rememberEmail = st.RememberEmail
	if st.RememberEmail {
		a.savedEmail = st.SavedEmail
	}
	acc := st.Account
	if acc == nil || acc.Server == "" || acc.Email == "" || acc.EncryptedUserKey == "" || acc.KDF.Iterations <= 0 {
		return false
	}
	var tr bitwarden.TransportOptions
	if st.Transport != nil {
		tr = *st.Transport
	}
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
		EncryptedPrivateKey: acc.EncryptedPrivateKey,
		EncryptedTokens:     acc.EncryptedTokens,
		Transport:           tr,
	})
	a.wireSessionPersistence(sess)
	a.session = sess
	a.server = acc.Server
	a.lastSyncedAt = acc.SyncedAt
	name := acc.Name
	if name == "" {
		name = displayName(acc.Email)
	}
	a.account = account{
		Name:   name,
		Email:  acc.Email,
		Hint:   acc.Hint,
		Server: acc.Server,
	}
	a.user = user{Name: name, Email: acc.Email}
	a.vault.Set(vault.Vault{})
	a.bioLockGen++
	a.locked.Set(true)
	a.screen.Set(screenVault)
	a.refreshBiometricState()
	a.refreshPINState()
	return true
}
