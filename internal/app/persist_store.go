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
	ID                      string                 `json:"id,omitempty"`
	LegacyRoot              bool                   `json:"legacyRoot,omitempty"`
	Label                   string                 `json:"label,omitempty"`
	ColorIndex              int                    `json:"colorIndex,omitempty"`
	Server                  string                 `json:"server"`
	Endpoints               bitwarden.Endpoints    `json:"endpoints"`
	Email                   string                 `json:"email"`
	UserID                  string                 `json:"userId"`
	Name                    string                 `json:"name,omitempty"`
	Hint                    string                 `json:"hint,omitempty"`
	AuthMethod              string                 `json:"authMethod,omitempty"`
	SSOOrgIdentifier        string                 `json:"ssoOrgIdentifier,omitempty"`
	NoMasterPassword        bool                   `json:"noMasterPassword,omitempty"`
	KDF                     crypto.KDFParams       `json:"kdf"`
	EncryptedUserKey        string                 `json:"encryptedUserKey"`
	KeyBindingHash          string                 `json:"keyBindingHash,omitempty"`
	EncryptedPrivateKey     string                 `json:"encryptedPrivateKey,omitempty"`
	AccountKeys             *bitwarden.AccountKeys `json:"accountKeys,omitempty"`
	UserKeyID               string                 `json:"userKeyId,omitempty"`
	EncryptedTokens         string                 `json:"encryptedTokens,omitempty"`
	EncryptedTwoFactorToken string                 `json:"encryptedTwoFactorToken,omitempty"`
	TimeoutAction           string                 `json:"timeoutAction,omitempty"`
	SyncedAt                time.Time              `json:"syncedAt,omitzero"`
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

func (p *persistStore) statePath() string       { return filepath.Join(p.dir, "state.json") }
func (p *persistStore) vaultCachePath() string  { return filepath.Join(p.dir, "vault-cache.json") }
func (p *persistStore) recentPath() string      { return filepath.Join(p.dir, "recent-apps.json") }
func (p *persistStore) touchIDPath() string     { return filepath.Join(p.dir, "touchid.json") }
func (p *persistStore) pinPath() string         { return filepath.Join(p.dir, "pin.json") }
func (p *persistStore) deviceTrustPath() string { return filepath.Join(p.dir, "device-trust.json") }
func (p *persistStore) iconCacheDir() string    { return filepath.Join(p.dir, "icon-cache") }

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

func (p *persistStore) deviceTrustPathFor(accountID string, legacyRoot bool) string {
	if accountID == "" || legacyRoot {
		return p.deviceTrustPath()
	}
	return filepath.Join(p.accountDir(accountID), "device-trust.json")
}

func (p *persistStore) loadDeviceTrustFor(accountID string, legacyRoot bool) (crypto.DeviceTrustEnvelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := os.ReadFile(p.deviceTrustPathFor(accountID, legacyRoot))
	if err != nil {
		return crypto.DeviceTrustEnvelope{}, err
	}
	var env crypto.DeviceTrustEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return crypto.DeviceTrustEnvelope{}, err
	}
	return env, nil
}

func (p *persistStore) saveDeviceTrustFor(accountID string, legacyRoot bool, env crypto.DeviceTrustEnvelope) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.deviceTrustPathFor(accountID, legacyRoot), data, 0o600)
}

func (p *persistStore) removeDeviceTrustFor(accountID string, legacyRoot bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Remove(p.deviceTrustPathFor(accountID, legacyRoot)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *persistStore) removeDeviceTrust() error {
	return p.removeDeviceTrustFor("", true)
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
		for _, path := range []string{p.vaultCachePath(), p.touchIDPath(), p.pinPath(), p.generatorHistoryPath(), p.deviceTrustPath()} {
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

func (p *persistStore) removeIconCache() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.RemoveAll(p.iconCacheDir()); err != nil && !errors.Is(err, os.ErrNotExist) {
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
