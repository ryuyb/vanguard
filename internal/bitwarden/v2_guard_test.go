package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func TestBlobCipherDecryptReadOnlyAndRefusesWrite(t *testing.T) {
	s := encSession(t, "user-1")
	folderID := "folder-1"
	blob := `{"format_version":1,"wrapped_cek":"2.a|b|c","envelope":"7.cose-envelope"}`
	raw := map[string]any{
		"id":             "c-blob",
		"type":           1,
		"folderId":       folderID,
		"favorite":       true,
		"name":           "",
		"key":            "7.cose-per-item-key",
		"data":           blob,
		"revisionDate":   "2026-12-26T10:00:00.000000Z",
		"creationDate":   "2026-12-26T09:00:00.000000Z",
		"organizationId": "org-1",
		"collectionIds":  []string{"col-1"},
		"edit":           true,
		"viewPassword":   true,
	}
	rawBytes, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var w WireCipher
	if err := json.Unmarshal(rawBytes, &w); err != nil {
		t.Fatal(err)
	}

	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher(blob): %v", err)
	}
	if !c.BlobEncrypted {
		t.Fatal("c.BlobEncrypted = false, want true")
	}
	if !c.ReadOnly() {
		t.Fatal("c.ReadOnly() = false, want true")
	}
	if c.ID != "c-blob" || c.Type != vault.TypeLogin || c.FolderID != folderID || !c.Favorite {
		t.Fatalf("metadata not preserved: %+v", c)
	}
	if c.OrganizationID != "org-1" || len(c.CollectionIDs) != 1 || c.CollectionIDs[0] != "col-1" {
		t.Fatalf("org metadata not preserved: %+v", c)
	}
	if len(c.Raw) == 0 {
		t.Fatal("blob cipher lost Raw JSON")
	}
	if _, err := s.encryptCipher(c); !errors.Is(err, ErrUnsupportedBlobCipher) {
		t.Fatalf("encryptCipher(blob) error = %v, want ErrUnsupportedBlobCipher", err)
	}

	// Even if BlobEncrypted was cleared by a caller, rawHasBlobData must
	// still refuse to overwrite the sealed V2 blob.
	c.BlobEncrypted = false
	if _, err := s.encryptCipher(c); !errors.Is(err, ErrUnsupportedBlobCipher) {
		t.Fatalf("encryptCipher(raw blob) error = %v, want ErrUnsupportedBlobCipher", err)
	}
}

func makeWrappedV2COSEUserKey(t *testing.T, password, email string, kdf crypto.KDFParams) (string, []byte, []byte, []byte) {
	t.Helper()
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	stEnc, stMac := crypto.StretchMasterKey(mk)
	coseKey := make([]byte, 96)
	for i := range coseKey {
		coseKey[i] = byte(i + 7)
	}
	wrapped, err := crypto.EncryptBytes(coseKey, stEnc, stMac)
	if err != nil {
		t.Fatal(err)
	}
	return wrapped, mk, stEnc, stMac
}

func TestV2AccountEncryptionDetection(t *testing.T) {
	if IsNetworkError(ErrUnsupportedV2Encryption) {
		t.Fatal("IsNetworkError(ErrUnsupportedV2Encryption) = true, want false")
	}

	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	wrappedCOSE, mk, stEnc, stMac := makeWrappedV2COSEUserKey(t, "secret-pw", "v2@example.com", kdf)

	// 1. UnlockWith and VerifyMasterPassword distinguish V2 COSE UserKey
	// from an incorrect master password.
	s := &Session{
		Email:            "v2@example.com",
		KDF:              kdf,
		EncryptedUserKey: wrappedCOSE,
	}
	if err := s.UnlockWith("secret-pw"); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("UnlockWith(COSE userKey) = %v, want ErrUnsupportedV2Encryption", err)
	}
	if err := s.VerifyMasterPassword("secret-pw"); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("VerifyMasterPassword(COSE userKey) = %v, want ErrUnsupportedV2Encryption", err)
	}

	// 2. UnlockWith and UnlockWithUserKey reject a Type-7 wrapped private key.
	v1Key, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrappedV1, err := crypto.EncryptBytes(v1Key, stEnc, stMac)
	if err != nil {
		t.Fatal(err)
	}
	sPriv := &Session{
		Email:               "v2@example.com",
		KDF:                 kdf,
		EncryptedUserKey:    wrappedV1,
		EncryptedPrivateKey: "7.dGVzdC1jb3NlLXByaXZhdGUta2V5",
	}
	if err := sPriv.UnlockWith("secret-pw"); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("UnlockWith(7. privateKey) = %v, want ErrUnsupportedV2Encryption", err)
	}
	if err := sPriv.UnlockWithUserKey(v1Key); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("UnlockWithUserKey(7. privateKey) = %v, want ErrUnsupportedV2Encryption", err)
	}
	if err := (&Session{}).UnlockWithUserKey(make([]byte, 96)); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("UnlockWithUserKey(96B COSE key) = %v, want ErrUnsupportedV2Encryption", err)
	}

	// 3. sessionFromToken rejects V2 token responses across all indicators.
	api := NewClient("https://vault.example")
	tokenCases := []struct {
		name string
		tok  tokenResponse
	}{
		{
			name: "cose_user_key",
			tok:  tokenResponse{Key: wrappedCOSE, AccessToken: "a"},
		},
		{
			name: "cose_private_key",
			tok:  tokenResponse{Key: wrappedV1, PrivateKey: "7.cose", AccessToken: "a"},
		},
		{
			name: "account_keys_security_v2",
			tok: tokenResponse{
				Key:         wrappedV1,
				AccessToken: "a",
				AccountKeys: &accountKeysPayload{
					SecurityState: &struct {
						SecurityVersion int `json:"securityVersion"`
					}{SecurityVersion: 2},
				},
			},
		},
		{
			name: "account_keys_cose_private_key",
			tok: tokenResponse{
				Key:         wrappedV1,
				AccessToken: "a",
				AccountKeys: &accountKeysPayload{
					PublicKeyEncryptionKeyPair: &struct {
						WrappedPrivateKey string `json:"wrappedPrivateKey"`
					}{WrappedPrivateKey: "7.cose-wrapped"},
				},
			},
		},
	}
	for _, tc := range tokenCases {
		t.Run("token/"+tc.name, func(t *testing.T) {
			tok := tc.tok
			if _, err := sessionFromToken(api, "v2@example.com", kdf, mk, &tok); !errors.Is(err, ErrUnsupportedV2Encryption) {
				t.Fatalf("sessionFromToken(%s) = %v, want ErrUnsupportedV2Encryption", tc.name, err)
			}
		})
	}

	// 4. decodeSync rejects a V2 profile returned on /api/sync.
	v1Sess := encSession(t, "user-1")
	var syncV2 syncResponse
	syncV2.Profile.AccountKeys = &accountKeysPayload{
		SecurityState: &struct {
			SecurityVersion int `json:"securityVersion"`
		}{SecurityVersion: 2},
	}
	if _, err := decodeSync(&syncV2, v1Sess); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("decodeSync(securityVersion=2) = %v, want ErrUnsupportedV2Encryption", err)
	}
	var syncPriv7 syncResponse
	syncPriv7.Profile.PrivateKey = "7.cose-priv"
	if _, err := decodeSync(&syncPriv7, v1Sess); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("decodeSync(7. privateKey) = %v, want ErrUnsupportedV2Encryption", err)
	}

	// 5. SSOPendingUnlock.UnlockWithMasterPassword propagates ErrUnsupportedV2Encryption.
	pending := &SSOPendingUnlock{
		Email:             "v2@example.com",
		KDF:               kdf,
		HasMasterPassword: true,
		client:            api,
		accessToken:       "a",
		encUserKey:        wrappedCOSE,
	}
	if _, err := pending.UnlockWithMasterPassword(context.Background(), "secret-pw"); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("SSOPendingUnlock.UnlockWithMasterPassword(COSE) = %v, want ErrUnsupportedV2Encryption", err)
	}
}
