package bitwarden

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

type v2AccountFixture struct {
	email          string
	password       string
	kdf            crypto.KDFParams
	mk             []byte
	userKey        *crypto.SymmetricKey
	encodedUserKey []byte
	wrappedUserKey string
	rsaPriv        *rsa.PrivateKey
	signingKey     *crypto.SigningKey
	accountKeys    *AccountKeys
	wrappedPrivKey string
}

func makeV2AccountFixture(t *testing.T) *v2AccountFixture {
	t.Helper()
	email := "v2@example.com"
	password := "correct-horse-v2"
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}

	uk, err := crypto.NewXAes256GCMKey()
	if err != nil {
		t.Fatal(err)
	}
	encodedUK, err := uk.ToEncoded()
	if err != nil {
		t.Fatal(err)
	}
	wrappedUK, _, mk, err := crypto.WrapUserKey(password, email, kdf, encodedUK)
	if err != nil {
		t.Fatal(err)
	}

	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(rsaPriv)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&rsaPriv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	wrappedPriv, err := uk.WrapPrivateKey(pkcs8)
	if err != nil {
		t.Fatal(err)
	}

	sk, err := crypto.NewMLDSA44SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	wrappedSK, err := uk.WrapSigningKey(sk)
	if err != nil {
		t.Fatal(err)
	}
	vkCOSE, err := sk.VerifyingKey().ToCOSE()
	if err != nil {
		t.Fatal(err)
	}
	signedPubRaw, err := sk.SignObject(crypto.SignedPublicKeyPayload{
		Algorithm:     crypto.PublicKeyAlgRSAOAEPSha1,
		ContentFormat: crypto.PublicKeyFormatSPKI,
		PublicKey:     spki,
	}, crypto.SigningNamespaceSignedPublicKey)
	if err != nil {
		t.Fatal(err)
	}
	signedSecRaw, err := sk.SignObject(struct {
		Version uint64 `cbor:"version"`
	}{Version: 2}, crypto.SigningNamespaceSecurityState)
	if err != nil {
		t.Fatal(err)
	}

	acctKeys := &AccountKeys{
		PublicKeyEncryptionKeyPair: &AccountPublicKeyPair{
			WrappedPrivateKey: wrappedPriv,
			PublicKey:         base64.StdEncoding.EncodeToString(spki),
			SignedPublicKey:   base64.StdEncoding.EncodeToString(signedPubRaw),
		},
		SignatureKeyPair: &AccountSignaturePair{
			WrappedSigningKey:  wrappedSK,
			VerifyingKey:       base64.StdEncoding.EncodeToString(vkCOSE),
			SignatureAlgorithm: "mldsa44",
		},
		SecurityState: &AccountSecurityState{
			SecurityState:   base64.StdEncoding.EncodeToString(signedSecRaw),
			SecurityVersion: 2,
		},
	}

	return &v2AccountFixture{
		email:          email,
		password:       password,
		kdf:            kdf,
		mk:             mk,
		userKey:        uk,
		encodedUserKey: encodedUK,
		wrappedUserKey: wrappedUK,
		rsaPriv:        rsaPriv,
		signingKey:     sk,
		accountKeys:    acctKeys,
		wrappedPrivKey: wrappedPriv,
	}
}

func TestV2AccountLoginUnlockSyncAndOfflineSnapshot(t *testing.T) {
	if IsNetworkError(ErrUnsupportedV2Encryption) {
		t.Fatal("IsNetworkError(ErrUnsupportedV2Encryption) = true, want false")
	}
	f := makeV2AccountFixture(t)
	api := NewClient("https://vault.example")

	tok := tokenResponse{
		AccessToken:  "access-v2",
		RefreshToken: "refresh-v2",
		ExpiresIn:    3600,
		Key:          f.wrappedUserKey,
		PrivateKey:   f.wrappedPrivKey,
		AccountKeys:  f.accountKeys,
	}
	sess, err := sessionFromToken(api, f.email, f.kdf, append([]byte(nil), f.mk...), &tok)
	if err != nil {
		t.Fatalf("sessionFromToken(V2): %v", err)
	}
	if sess.Locked() {
		t.Fatal("V2 session is locked after sessionFromToken")
	}
	if sess.SecurityVersion != 2 {
		t.Fatalf("SecurityVersion = %d, want 2", sess.SecurityVersion)
	}
	if sess.UserKeyID != f.userKey.KeyIDHex() {
		t.Fatalf("UserKeyID = %q, want %q", sess.UserKeyID, f.userKey.KeyIDHex())
	}
	if sess.EncryptedTokens == "" || !crypto.IsCOSEEncString(sess.EncryptedTokens) {
		t.Fatalf("EncryptedTokens = %q, want type 7 COSE EncString", sess.EncryptedTokens)
	}

	// VerifyMasterPassword works on V2 accounts.
	if err := sess.VerifyMasterPassword(f.password); err != nil {
		t.Fatalf("VerifyMasterPassword(V2): %v", err)
	}
	if err := sess.VerifyMasterPassword("wrong-pw"); err == nil {
		t.Fatal("VerifyMasterPassword accepted wrong password")
	}

	// ExportUserKey -> DropKeys -> UnlockWithUserKey -> DropKeys -> UnlockWith.
	exported, err := sess.ExportUserKey()
	if err != nil {
		t.Fatalf("ExportUserKey(V2): %v", err)
	}
	if len(exported) <= 64 {
		t.Fatalf("ExportUserKey(V2) len = %d, want > 64", len(exported))
	}
	sess.DropKeys()
	if !sess.Locked() || sess.SecurityVersion != 0 {
		t.Fatal("DropKeys did not lock V2 session and clear SecurityVersion")
	}
	if err := sess.UnlockWithUserKey(exported); err != nil {
		t.Fatalf("UnlockWithUserKey(V2): %v", err)
	}
	if sess.SecurityVersion != 2 || sess.AccessToken != "access-v2" {
		t.Fatalf("after UnlockWithUserKey: secVer=%d token=%q", sess.SecurityVersion, sess.AccessToken)
	}
	sess.DropKeys()
	if err := sess.UnlockWith(f.password); err != nil {
		t.Fatalf("UnlockWith(V2): %v", err)
	}
	if sess.SecurityVersion != 2 || sess.AccessToken != "access-v2" {
		t.Fatalf("after UnlockWith: secVer=%d token=%q", sess.SecurityVersion, sess.AccessToken)
	}

	// Build a V2 sync payload: Type 7 folder, V2 SealedCipherBlob (login),
	// Type 7 Send, and an organization whose key is RSA-wrapped to our V2 RSA key.
	encFolderName, err := f.userKey.EncryptString("Work V2")
	if err != nil {
		t.Fatal(err)
	}
	orgKeyRaw, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	encOrgKey, err := crypto.EncryptRSA(orgKeyRaw, &f.rsaPriv.PublicKey, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		t.Fatal(err)
	}
	encColName, err := crypto.EncryptString("Shared V2", orgKeyRaw[:32], orgKeyRaw[32:])
	if err != nil {
		t.Fatal(err)
	}

	// Seal a Login CipherBlobV1 using a fresh AES-256-GCM CEK wrapped with our V2 userKey.
	cek, err := crypto.NewAes256GCMKey()
	if err != nil {
		t.Fatal(err)
	}
	wrappedCEK, err := f.userKey.WrapSymmetricKey(cek)
	if err != nil {
		t.Fatal(err)
	}
	notes := "V2 login notes"
	user := "avery@example.com"
	pw := "s3cr3t-v2"
	uri := "https://github.com"
	envB64, err := crypto.SealDataEnvelope(map[string]any{
		"version": "1",
		"content": map[string]any{
			"name":  "GitHub V2",
			"notes": notes,
			"typeData": map[string]any{
				"type":     "login",
				"username": user,
				"password": pw,
				"uris":     []map[string]any{{"uri": uri}},
			},
		},
	}, cek, crypto.DataEnvelopeNamespaceVaultItem)
	if err != nil {
		t.Fatal(err)
	}
	sealedJSON, err := json.Marshal(crypto.SealedCipherBlob{
		FormatVersion: 1,
		WrappedCEK:    wrappedCEK,
		Envelope:      envB64,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawBlobCipher, err := json.Marshal(map[string]any{
		"id":           "c-v2-login",
		"type":         1,
		"folderId":     "f-v2",
		"favorite":     true,
		"data":         string(sealedJSON),
		"revisionDate": "2026-12-26T10:00:00Z",
		"edit":         true,
		"viewPassword": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var wBlob WireCipher
	if err := json.Unmarshal(rawBlobCipher, &wBlob); err != nil {
		t.Fatal(err)
	}

	// Also build a V2 Send (16B send key wrapped with Type 7 under V2 userKey).
	sendKey, err := crypto.NewSendKey()
	if err != nil {
		t.Fatal(err)
	}
	wrappedSendKey, err := f.userKey.EncryptBytesWithFormat(sendKey, crypto.ContentFormatOctetStream)
	if err != nil {
		t.Fatal(err)
	}
	sEnc, sMac, err := crypto.StretchSendKey(sendKey)
	if err != nil {
		t.Fatal(err)
	}
	encSendName, _ := crypto.EncryptString("Secret Drop", sEnc, sMac)
	encSendText, _ := crypto.EncryptString("hello send", sEnc, sMac)

	var syncResp syncResponse
	syncResp.Profile.ID = "user-v2"
	syncResp.Profile.Email = f.email
	syncResp.Profile.AccountKeys = f.accountKeys
	syncResp.Profile.UserKeyID = f.userKey.KeyIDHex()
	syncResp.Profile.Organizations = []WireOrganization{
		{ID: "org-1", Name: "Acme", Enabled: true, Status: 2, Key: encOrgKey},
	}
	syncResp.Collections = []WireCollection{
		{ID: "col-1", OrganizationID: "org-1", Name: encColName},
	}
	syncResp.Folders = []WireFolder{{ID: "f-v2", Name: encFolderName}}
	syncResp.Ciphers = []WireCipher{wBlob}
	syncResp.Sends = []WireSend{{
		ID: "s-1", Type: 0, Name: encSendName, Key: wrappedSendKey,
		Text: &WireSendText{Text: encSendText},
	}}

	v, err := decodeSync(&syncResp, sess)
	if err != nil {
		t.Fatalf("decodeSync(V2): %v", err)
	}
	if len(v.Folders) != 1 || v.Folders[0].Name != "Work V2" {
		t.Fatalf("folders = %+v", v.Folders)
	}
	if len(v.Collections) != 1 || v.Collections[0].Name != "Shared V2" {
		t.Fatalf("collections = %+v", v.Collections)
	}
	if len(v.Ciphers) != 1 {
		t.Fatalf("ciphers = %+v", v.Ciphers)
	}
	c := v.Ciphers[0]
	if !c.BlobEncrypted || c.BlobUnreadable || c.ReadOnly() {
		t.Fatalf("decrypted blob cipher should be editable in Phase 2: %+v", c)
	}
	if c.Name != "GitHub V2" || c.Notes != notes || c.Login == nil || c.Login.Username != user || c.Login.Password != pw || len(c.Login.URIs) != 1 || c.Login.URIs[0].URI != uri {
		t.Fatalf("decrypted blob cipher = %+v (login=%+v)", c, c.Login)
	}
	// Editing a decrypted blob cipher seals a fresh SealedCipherBlob (generating
	// a Type 7 per-cipher key when absent) and clears legacy structured fields.
	c.Login.Password = "updated-v2-pass"
	encBody, err := sess.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher(decrypted blob): %v", err)
	}
	if keyStr, _ := encBody["key"].(string); !crypto.IsCOSEEncString(keyStr) {
		t.Fatalf("encryptCipher key = %q, want Type 7 per-cipher key", keyStr)
	}
	if _, hasLegacyName := encBody["name"]; hasLegacyName {
		t.Fatalf("blob cipher write retained legacy name field: %v", encBody)
	}
	if encBody["encryptedByKeyId"] != f.userKey.KeyIDHex() {
		t.Fatalf("encryptedByKeyId = %v, want %s", encBody["encryptedByKeyId"], f.userKey.KeyIDHex())
	}
	encJSON, err := json.Marshal(encBody)
	if err != nil {
		t.Fatal(err)
	}
	var wUpdated WireCipher
	if err := json.Unmarshal(encJSON, &wUpdated); err != nil {
		t.Fatal(err)
	}
	cUpdated, err := sess.decryptCipher(wUpdated)
	if err != nil {
		t.Fatalf("decryptCipher(updated blob): %v", err)
	}
	if !cUpdated.BlobEncrypted || cUpdated.BlobUnreadable || cUpdated.Login == nil || cUpdated.Login.Password != "updated-v2-pass" {
		t.Fatalf("round-tripped blob cipher = %+v (login=%+v)", cUpdated, cUpdated.Login)
	}

	// Verify V2 Send decryption.
	sends := sess.decryptSends(syncResp.Sends)
	if len(sends) != 1 || sends[0].Name != "Secret Drop" || sends[0].Text == nil || sends[0].Text.Text != "hello send" {
		t.Fatalf("sends = %+v", sends)
	}

	// Offline snapshot round-trip: persist & restore V2 session with AccountKeys.
	snap := VaultSnapshot{
		Version:             2,
		UserID:              "user-v2",
		EncryptedPrivateKey: f.wrappedPrivKey,
		AccountKeys:         f.accountKeys,
		UserKeyID:           f.userKey.KeyIDHex(),
		Organizations:       syncResp.Profile.Organizations,
		Collections:         syncResp.Collections,
		Folders:             syncResp.Folders,
		Ciphers:             syncResp.Ciphers,
		Sends:               syncResp.Sends,
	}
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var snapBack VaultSnapshot
	if err := json.Unmarshal(snapJSON, &snapBack); err != nil {
		t.Fatal(err)
	}
	restored := RestoreSession(RestoreParams{
		Server:              "https://vault.example",
		Email:               f.email,
		UserID:              "user-v2",
		KDF:                 f.kdf,
		EncryptedUserKey:    f.wrappedUserKey,
		EncryptedPrivateKey: f.wrappedPrivKey,
		AccountKeys:         f.accountKeys,
		UserKeyID:           f.userKey.KeyIDHex(),
		EncryptedTokens:     sess.EncryptedTokens,
	})
	if err := restored.UnlockWith(f.password); err != nil {
		t.Fatalf("restored.UnlockWith(V2): %v", err)
	}
	offlineVault, err := restored.DecodeSnapshot(snapBack)
	if err != nil {
		t.Fatalf("restored.DecodeSnapshot(V2): %v", err)
	}
	if len(offlineVault.Ciphers) != 1 || offlineVault.Ciphers[0].Name != "GitHub V2" {
		t.Fatalf("offline vault ciphers = %+v", offlineVault.Ciphers)
	}

	// SSO MasterPassword unlock & AuthRequest token exchange work with V2 accounts.
	pending := &SSOPendingUnlock{
		Email:             f.email,
		KDF:               f.kdf,
		HasMasterPassword: true,
		client:            api,
		accessToken:       "access-sso-v2",
		encUserKey:        f.wrappedUserKey,
		encPrivateKey:     f.wrappedPrivKey,
		accountKeys:       f.accountKeys,
		userKeyID:         f.userKey.KeyIDHex(),
	}
	ssoSess, err := pending.UnlockWithMasterPassword(context.Background(), f.password)
	if err != nil {
		t.Fatalf("SSOPendingUnlock.UnlockWithMasterPassword(V2): %v", err)
	}
	if ssoSess.SecurityVersion != 2 {
		t.Fatalf("ssoSess.SecurityVersion = %d, want 2", ssoSess.SecurityVersion)
	}
	arSess, err := sessionFromAuthRequestToken(context.Background(), api, f.email, f.encodedUserKey, &tok)
	if err != nil {
		t.Fatalf("sessionFromAuthRequestToken(V2): %v", err)
	}
	if arSess.SecurityVersion != 2 {
		t.Fatalf("arSess.SecurityVersion = %d, want 2", arSess.SecurityVersion)
	}
}

func TestV2TamperAndIncompatibleKeyRejections(t *testing.T) {
	f := makeV2AccountFixture(t)
	api := NewClient("https://vault.example")

	// 1. Tampered SignedSecurityState must be rejected.
	badSec := f.accountKeys.Clone()
	badSec.SecurityState.SecurityState = base64.StdEncoding.EncodeToString([]byte("tampered"))
	tok := tokenResponse{AccessToken: "a", Key: f.wrappedUserKey, PrivateKey: f.wrappedPrivKey, AccountKeys: badSec}
	if _, err := sessionFromToken(api, f.email, f.kdf, append([]byte(nil), f.mk...), &tok); err == nil {
		t.Fatal("sessionFromToken accepted tampered SignedSecurityState")
	}

	// 2. Tampered SignedPublicKey (signed for a DIFFERENT RSA key) must be rejected.
	otherRSA, _ := rsa.GenerateKey(rand.Reader, 2048)
	otherSPKI, _ := x509.MarshalPKIXPublicKey(&otherRSA.PublicKey)
	wrongSignedPub, _ := f.signingKey.SignObject(crypto.SignedPublicKeyPayload{
		Algorithm:     crypto.PublicKeyAlgRSAOAEPSha1,
		ContentFormat: crypto.PublicKeyFormatSPKI,
		PublicKey:     otherSPKI,
	}, crypto.SigningNamespaceSignedPublicKey)
	badPub := f.accountKeys.Clone()
	badPub.PublicKeyEncryptionKeyPair.SignedPublicKey = base64.StdEncoding.EncodeToString(wrongSignedPub)
	tok2 := tokenResponse{AccessToken: "a", Key: f.wrappedUserKey, PrivateKey: f.wrappedPrivKey, AccountKeys: badPub}
	if _, err := sessionFromToken(api, f.email, f.kdf, append([]byte(nil), f.mk...), &tok2); err == nil {
		t.Fatal("sessionFromToken accepted SignedPublicKey mismatched with account RSA private key")
	}

	// 3. Stripped AccountKeys with Type 7 PrivateKey must be rejected.
	tok3 := tokenResponse{AccessToken: "a", Key: f.wrappedUserKey, PrivateKey: f.wrappedPrivKey}
	if _, err := sessionFromToken(api, f.email, f.kdf, append([]byte(nil), f.mk...), &tok3); err == nil {
		t.Fatal("sessionFromToken accepted stripped AccountKeys on Type 7 PrivateKey")
	}

	// 4. V1 unlocked session encountering V2 AccountKeys during sync returns ErrUnsupportedV2Encryption.
	v1Sess := encSession(t, "user-1")
	var syncV2 syncResponse
	syncV2.Profile.AccountKeys = f.accountKeys
	if _, err := decodeSync(&syncV2, v1Sess); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("decodeSync(V2 on V1 session) = %v, want ErrUnsupportedV2Encryption", err)
	}
}

func TestBlobCipherUnreadableFallbackAndWriteGuard(t *testing.T) {
	s := encSession(t, "user-1")
	folderID := "folder-1"
	// Future format_version=99 cannot be unsealed, so decryptCipher falls back
	// to an empty read-only placeholder without failing sync.
	blob := `{"format_version":99,"wrapped_cek":"2.a|b|c","envelope":"invalid"}`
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
	if !c.BlobEncrypted || !c.BlobUnreadable || !c.ReadOnly() {
		t.Fatal("c must be BlobEncrypted, BlobUnreadable, and ReadOnly")
	}
	if c.ID != "c-blob" || c.Type != vault.TypeLogin || c.FolderID != folderID || !c.Favorite {
		t.Fatalf("metadata not preserved: %+v", c)
	}
	if len(c.Raw) == 0 {
		t.Fatal("blob cipher lost Raw JSON")
	}
	if _, err := s.encryptCipher(c); !errors.Is(err, ErrUnsupportedBlobCipher) {
		t.Fatalf("encryptCipher(blob) error = %v, want ErrUnsupportedBlobCipher", err)
	}

	// Even if BlobEncrypted and BlobUnreadable were cleared by a caller,
	// rawHasBlobData with an empty name must still refuse to overwrite the blob.
	c.BlobEncrypted = false
	c.BlobUnreadable = false
	if _, err := s.encryptCipher(c); !errors.Is(err, ErrUnsupportedBlobCipher) {
		t.Fatalf("encryptCipher(raw blob) error = %v, want ErrUnsupportedBlobCipher", err)
	}
}
