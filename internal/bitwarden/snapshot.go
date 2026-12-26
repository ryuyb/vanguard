package bitwarden

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// VaultSnapshot is the encrypted vault cache written to disk: the exact
// wire objects the server returned, where every secret field is still an
// EncString encrypted under the user or organization key.
type VaultSnapshot struct {
	Version             int                `json:"version"`
	UserID              string             `json:"userId"`
	SyncedAt            time.Time          `json:"syncedAt"`
	EncryptedPrivateKey string             `json:"encryptedPrivateKey,omitempty"`
	AccountKeys         *AccountKeys       `json:"accountKeys,omitempty"`
	UserKeyID           string             `json:"userKeyId,omitempty"`
	TwoFactorEnabled    *bool              `json:"twoFactorEnabled,omitempty"`
	Organizations       []WireOrganization `json:"organizations,omitempty"`
	Collections         []WireCollection   `json:"collections,omitempty"`
	Folders             []WireFolder       `json:"folders"`
	Ciphers             []WireCipher       `json:"ciphers"`
	Sends               []WireSend         `json:"sends,omitempty"`
}

// RestoreParams carries the persisted account metadata needed to rebuild a
// locked Session across restarts without contacting the server.
type RestoreParams struct {
	Server              string
	DeviceID            string
	Endpoints           Endpoints
	Email               string
	UserID              string
	Name                string
	Hint                string
	AuthMethod          string
	SSOOrgIdentifier    string
	NoMasterPassword    bool
	KDF                 crypto.KDFParams
	EncryptedUserKey    string
	EncryptedPrivateKey string
	AccountKeys         *AccountKeys
	UserKeyID           string
	KeyBindingHash      string
	EncryptedTokens     string
	Transport           TransportOptions
}

// RestoreSession builds a locked Session from persisted account state. No
// decryption keys or plaintext tokens are in memory until UnlockWith succeeds.
func RestoreSession(p RestoreParams) *Session {
	api := NewClientWith(p.Server, p.DeviceID, p.Endpoints)
	_ = api.SetTransport(p.Transport)
	s := &Session{
		API:                 api,
		Email:               p.Email,
		UserID:              p.UserID,
		Name:                p.Name,
		Hint:                p.Hint,
		AuthMethod:          p.AuthMethod,
		SSOOrgIdentifier:    p.SSOOrgIdentifier,
		NoMasterPassword:    p.NoMasterPassword,
		KDF:                 p.KDF,
		EncryptedUserKey:    p.EncryptedUserKey,
		EncryptedPrivateKey: p.EncryptedPrivateKey,
		AccountKeys:         p.AccountKeys.Clone(),
		UserKeyID:           p.UserKeyID,
		KeyBindingHash:      p.KeyBindingHash,
		EncryptedTokens:     p.EncryptedTokens,
	}
	s.WireClient()
	return s
}

type sealedTokens struct {
	AccessToken  string    `json:"accessToken,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	TokenExpiry  time.Time `json:"tokenExpiry,omitzero"`
}

// SealTokens encrypts the session's current OAuth tokens with the user key
// so they can be stored alongside persisted account metadata safely.
func (s *Session) SealTokens() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sealTokensLocked()
}

func (s *Session) sealTokensLocked() (string, error) {
	uk, err := s.userSymmetricKeyLocked()
	if err != nil {
		return "", err
	}
	if s.AccessToken == "" && s.RefreshToken == "" {
		return "", nil
	}
	raw, err := json.Marshal(sealedTokens{
		AccessToken:  s.AccessToken,
		RefreshToken: s.RefreshToken,
		TokenExpiry:  s.tokenExpiry,
	})
	if err != nil {
		return "", err
	}
	return uk.EncryptString(string(raw))
}

// UnsealTokens decrypts sealed OAuth tokens with the unlocked user key and
// loads them into the session and its HTTP client.
func (s *Session) UnsealTokens(enc string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unsealTokensLocked(enc)
}

// SealTwoFactorToken encrypts the server-issued trusted-device token with
// the unlocked user key for state.json. It returns empty when the server
// did not issue one (for example when it disabled remember-device or the
// sign-in did not ask to remember this device).
func (s *Session) SealTwoFactorToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token := strings.TrimSpace(s.TwoFactorToken)
	if token == "" {
		return "", nil
	}
	uk, err := s.userSymmetricKeyLocked()
	if err != nil {
		return "", err
	}
	return uk.EncryptString(token)
}

// ClearTwoFactorToken drops the plaintext trusted-device token once the
// app has sealed it for persistence.
func (s *Session) ClearTwoFactorToken() {
	s.mu.Lock()
	s.TwoFactorToken = ""
	s.mu.Unlock()
}

func (s *Session) unsealTokensLocked(enc string) error {
	uk, err := s.userSymmetricKeyLocked()
	if err != nil {
		return err
	}
	if enc == "" {
		return nil
	}
	plain, err := uk.DecryptString(enc)
	if err != nil {
		return err
	}
	var tok sealedTokens
	if err := json.Unmarshal([]byte(plain), &tok); err != nil {
		return err
	}
	s.AccessToken = tok.AccessToken
	s.RefreshToken = tok.RefreshToken
	s.tokenExpiry = tok.TokenExpiry
	if s.AccessToken == "" || (!s.tokenExpiry.IsZero() && time.Until(s.tokenExpiry) < time.Minute) {
		s.tokenExpired.Store(true)
	} else {
		s.tokenExpired.Store(false)
	}
	if s.API != nil {
		s.API.ClearTokens()
		s.API.SetTokens(tok.AccessToken, tok.RefreshToken)
	}
	return nil
}

// DecodeSnapshot decrypts an encrypted VaultSnapshot with the unlocked user
// and organization keys and adopts it as the session's current snapshot.
func (s *Session) DecodeSnapshot(snap VaultSnapshot) (vault.Vault, error) {
	if s.Locked() {
		return vault.Vault{}, errors.New("session is locked")
	}
	if snap.EncryptedPrivateKey != "" || snap.AccountKeys != nil || snap.UserKeyID != "" {
		s.mu.Lock()
		if snap.EncryptedPrivateKey != "" && s.EncryptedPrivateKey == "" {
			s.EncryptedPrivateKey = snap.EncryptedPrivateKey
		}
		if snap.AccountKeys != nil && s.AccountKeys == nil {
			s.AccountKeys = snap.AccountKeys.Clone()
		}
		if snap.UserKeyID != "" && s.UserKeyID == "" {
			s.UserKeyID = snap.UserKeyID
		}
		if uk, uerr := s.userSymmetricKeyLocked(); uerr == nil {
			if verr := s.verifyAndLoadV2StateLocked(uk); verr != nil {
				s.mu.Unlock()
				return vault.Vault{}, verr
			}
		}
		s.mu.Unlock()
	}
	orgs := s.decryptOrganizations(snap.Organizations)
	collections := s.decryptCollections(snap.Collections)
	folders, err := s.decryptFolders(snap.Folders)
	if err != nil {
		return vault.Vault{}, err
	}
	ciphers, err := s.decryptCiphers(snap.Ciphers)
	if err != nil {
		return vault.Vault{}, err
	}
	sends := s.decryptSends(snap.Sends)
	s.snapMu.Lock()
	s.snapshot = cloneSnapshot(snap)
	s.snapMu.Unlock()
	return vault.Vault{
		Ciphers:       ciphers,
		Folders:       folders,
		Organizations: orgs,
		Collections:   collections,
		Sends:         sends,
		Security: vault.AccountSecurity{
			TwoFactorEnabled: cloneBoolPtr(snap.TwoFactorEnabled),
			SyncedAt:         snap.SyncedAt,
		},
	}, nil
}

// Snapshot returns a copy of the session's latest encrypted wire snapshot.
func (s *Session) Snapshot() VaultSnapshot {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	return cloneSnapshot(s.snapshot)
}

// Endpoints returns the API, identity, and notifications endpoints in use.
func (s *Session) Endpoints() Endpoints {
	if s.API == nil {
		return Endpoints{}
	}
	return s.API.Endpoints()
}

// DeviceID returns the device identifier sent to the server.
func (s *Session) DeviceID() string {
	if s.API == nil {
		return ""
	}
	return s.API.DeviceID()
}

// HasRefreshToken reports whether the session currently holds a refresh token.
func (s *Session) HasRefreshToken() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.RefreshToken != ""
}

// HasTokens reports whether the session currently holds any OAuth token.
func (s *Session) HasTokens() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.AccessToken != "" || s.RefreshToken != ""
}

// SealedTokens returns the latest user-key-encrypted OAuth token string.
func (s *Session) SealedTokens() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.EncryptedTokens
}

func cloneSnapshot(in VaultSnapshot) VaultSnapshot {
	out := VaultSnapshot{
		Version:             in.Version,
		UserID:              in.UserID,
		SyncedAt:            in.SyncedAt,
		EncryptedPrivateKey: in.EncryptedPrivateKey,
		AccountKeys:         in.AccountKeys.Clone(),
		UserKeyID:           in.UserKeyID,
		TwoFactorEnabled:    cloneBoolPtr(in.TwoFactorEnabled),
	}
	if len(in.Organizations) > 0 {
		out.Organizations = make([]WireOrganization, len(in.Organizations))
		copy(out.Organizations, in.Organizations)
	}
	if len(in.Collections) > 0 {
		out.Collections = make([]WireCollection, len(in.Collections))
		copy(out.Collections, in.Collections)
	}
	if len(in.Folders) > 0 {
		out.Folders = make([]WireFolder, len(in.Folders))
		copy(out.Folders, in.Folders)
	}
	if len(in.Ciphers) > 0 {
		out.Ciphers = make([]WireCipher, len(in.Ciphers))
		copy(out.Ciphers, in.Ciphers)
	}
	if len(in.Sends) > 0 {
		out.Sends = make([]WireSend, len(in.Sends))
		copy(out.Sends, in.Sends)
	}
	return out
}

func (s *Session) setSnapshot(snap VaultSnapshot) {
	s.snapMu.Lock()
	s.snapshot = cloneSnapshot(snap)
	cp := cloneSnapshot(s.snapshot)
	s.snapMu.Unlock()
	if cb := s.OnSnapshot; cb != nil {
		cb(cp)
	}
}

func (s *Session) mutateSnapshot(fn func(snap *VaultSnapshot)) {
	s.snapMu.Lock()
	if s.snapshot.Version == 0 {
		s.snapshot.Version = 1
		s.snapshot.UserID = s.UserID
	}
	fn(&s.snapshot)
	s.snapshot.SyncedAt = time.Now().UTC()
	cp := cloneSnapshot(s.snapshot)
	s.snapMu.Unlock()
	if cb := s.OnSnapshot; cb != nil {
		cb(cp)
	}
}

func (s *Session) upsertWireCipher(w WireCipher) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Ciphers {
			if snap.Ciphers[i].ID == w.ID {
				snap.Ciphers[i] = w
				return
			}
		}
		snap.Ciphers = append(snap.Ciphers, w)
	})
}

func (s *Session) markWireCipherTrashed(id string, to bool) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Ciphers {
			if snap.Ciphers[i].ID != id {
				continue
			}
			if to {
				ts := FormatWireTime(time.Now())
				snap.Ciphers[i].DeletedDate = &ts
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["deletedDate"] = ts })
			} else {
				snap.Ciphers[i].DeletedDate = nil
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["deletedDate"] = nil })
			}
			return
		}
	})
}

func (s *Session) markWireCipherArchived(id string, to bool) {
	s.markWireCiphersArchived([]string{id}, to)
}

func (s *Session) markWireCiphersArchived(ids []string, to bool) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		ts := FormatWireTime(time.Now())
		for i := range snap.Ciphers {
			if !set[snap.Ciphers[i].ID] {
				continue
			}
			if to {
				t := ts
				snap.Ciphers[i].ArchivedDate = &t
				patchRaw(&snap.Ciphers[i], func(m map[string]any) {
					delete(m, "ArchivedDate")
					m["archivedDate"] = t
				})
			} else {
				snap.Ciphers[i].ArchivedDate = nil
				patchRaw(&snap.Ciphers[i], func(m map[string]any) {
					delete(m, "ArchivedDate")
					m["archivedDate"] = nil
				})
			}
		}
	})
}

func (s *Session) removeWireCipher(id string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		out := snap.Ciphers[:0]
		for _, c := range snap.Ciphers {
			if c.ID != id {
				out = append(out, c)
			}
		}
		snap.Ciphers = out
	})
}

func (s *Session) upsertWireFolder(w WireFolder) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Folders {
			if snap.Folders[i].ID == w.ID {
				snap.Folders[i] = w
				return
			}
		}
		snap.Folders = append(snap.Folders, w)
	})
}

func (s *Session) removeWireFolder(id string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		out := snap.Folders[:0]
		for _, f := range snap.Folders {
			if f.ID != id {
				out = append(out, f)
			}
		}
		snap.Folders = out
		for i := range snap.Ciphers {
			if snap.Ciphers[i].FolderID != nil && *snap.Ciphers[i].FolderID == id {
				snap.Ciphers[i].FolderID = nil
			}
		}
	})
}

func (s *Session) moveWireCiphers(ids []string, folderID string) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Ciphers {
			if !set[snap.Ciphers[i].ID] {
				continue
			}
			if folderID == "" {
				snap.Ciphers[i].FolderID = nil
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["folderId"] = nil })
			} else {
				fid := folderID
				snap.Ciphers[i].FolderID = &fid
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["folderId"] = fid })
			}
		}
	})
}

func (s *Session) markWireCiphersTrashed(ids []string, to bool) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		ts := FormatWireTime(time.Now())
		for i := range snap.Ciphers {
			if !set[snap.Ciphers[i].ID] {
				continue
			}
			if to {
				t := ts
				snap.Ciphers[i].DeletedDate = &t
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["deletedDate"] = t })
			} else {
				snap.Ciphers[i].DeletedDate = nil
				patchRaw(&snap.Ciphers[i], func(m map[string]any) { m["deletedDate"] = nil })
			}
		}
	})
}

func (s *Session) removeWireCiphers(ids []string) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		out := snap.Ciphers[:0]
		for _, c := range snap.Ciphers {
			if !set[c.ID] {
				out = append(out, c)
			}
		}
		snap.Ciphers = out
	})
}

func (s *Session) wireCipherByID(id string) (WireCipher, bool) {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	for _, c := range s.snapshot.Ciphers {
		if c.ID == id {
			return c, true
		}
	}
	return WireCipher{}, false
}

func (s *Session) wireCollectionByID(id string) (WireCollection, bool) {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	for _, c := range s.snapshot.Collections {
		if c.ID == id {
			return c, true
		}
	}
	return WireCollection{}, false
}

func (s *Session) setWireCipherCollections(cipherID string, collectionIDs []string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Ciphers {
			if snap.Ciphers[i].ID != cipherID {
				continue
			}
			snap.Ciphers[i].CollectionIDs = slices.Clone(collectionIDs)
			patchRaw(&snap.Ciphers[i], func(m map[string]any) {
				m["collectionIds"] = slices.Clone(collectionIDs)
			})
			return
		}
	})
}

func (s *Session) upsertWireCollection(w WireCollection) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Collections {
			if snap.Collections[i].ID == w.ID {
				snap.Collections[i] = w
				return
			}
		}
		snap.Collections = append(snap.Collections, w)
	})
}

func (s *Session) removeWireCollection(id string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		out := snap.Collections[:0]
		for _, c := range snap.Collections {
			if c.ID != id {
				out = append(out, c)
			}
		}
		snap.Collections = out
		for i := range snap.Ciphers {
			if slices.Contains(snap.Ciphers[i].CollectionIDs, id) {
				next := slices.DeleteFunc(slices.Clone(snap.Ciphers[i].CollectionIDs), func(cid string) bool {
					return cid == id
				})
				snap.Ciphers[i].CollectionIDs = next
				patchRaw(&snap.Ciphers[i], func(m map[string]any) {
					m["collectionIds"] = next
				})
			}
		}
	})
}

func (s *Session) upsertWireSend(w WireSend) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		for i := range snap.Sends {
			if snap.Sends[i].ID == w.ID {
				snap.Sends[i] = w
				return
			}
		}
		snap.Sends = append(snap.Sends, w)
	})
}

func (s *Session) removeWireSend(id string) {
	s.mutateSnapshot(func(snap *VaultSnapshot) {
		out := snap.Sends[:0]
		for _, item := range snap.Sends {
			if item.ID != id {
				out = append(out, item)
			}
		}
		snap.Sends = out
	})
}

func (s *Session) wireSendByID(id string) (WireSend, bool) {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	for _, item := range s.snapshot.Sends {
		if item.ID == id {
			return item, true
		}
	}
	return WireSend{}, false
}
