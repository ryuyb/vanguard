package bitwarden

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func TestV2RegistrationLoginSyncAndBlobCRUD(t *testing.T) {
	var (
		mu             sync.Mutex
		regFinishRaw   map[string]any
		registeredUser struct {
			email       string
			mpHash      string
			wrappedKey  string
			userKeyID   string
			kdf         RegisterKDFData
			accountKeys *AccountKeys
			privKey     string
			pubKeyB64   string
		}
		ciphers            = map[string]map[string]any{}
		cipherSeq          = 0
		attachments        = map[string][]byte{}
		sharedCipherBodies []map[string]any
		passwordChangeBody map[string]any
		kdfChangeBody      map[string]any
		v1OrgKeyRaw        []byte
		v1OrgKeySym        *crypto.SymmetricKey
		v1OrgKeyRSA        string
		serverURL          string
	)

	var err error
	v1OrgKeyRaw, err = crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(v1OrgKeyRaw)
	v1OrgKeySym, err = crypto.ParseSymmetricKey(v1OrgKeyRaw)
	if err != nil {
		t.Fatal(err)
	}
	defer v1OrgKeySym.Clear()

	const userID = "user-v2-e2e"
	jwtToken := makeV2TestJWT(userID)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "2026.6.0",
				"featureStates": map[string]bool{
					"pm-27278-v2-password-registration": true,
					"pm-19148-innovation-archive":       true,
				},
				"environment": map[string]any{
					"api":      serverURL + "/api",
					"identity": serverURL + "/identity",
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"kdf":           crypto.KDFPBKDF2,
				"kdfIterations": MinimumPBKDF2,
			})

		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/register/send-verification-email":
			_ = json.NewEncoder(w).Encode("verify-tok-v2")

		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/register/finish":
			bodyBytes, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(bodyBytes, &regFinishRaw); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// Enforce Vaultwarden 1.38.0's strict no-mixing rule.
			for _, legacy := range []string{"key", "keys", "masterPasswordHash", "kdf", "kdfIterations"} {
				if _, ok := regFinishRaw[legacy]; ok {
					http.Error(w, "mixed legacy field "+legacy, http.StatusUnprocessableEntity)
					return
				}
			}
			var req RegisterV2Request
			if err := json.Unmarshal(bodyBytes, &req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			norm := NormalizeEmail(req.Email)
			if req.MasterPasswordAuthentication.Salt != norm || req.MasterPasswordUnlock.Salt != norm {
				http.Error(w, "salt mismatch", http.StatusUnprocessableEntity)
				return
			}
			if req.MasterPasswordAuthentication.KDF.KDF != req.MasterPasswordUnlock.KDF.KDF ||
				req.MasterPasswordAuthentication.KDF.KDFIterations != req.MasterPasswordUnlock.KDF.KDFIterations {
				http.Error(w, "kdf mismatch", http.StatusUnprocessableEntity)
				return
			}
			if req.AccountKeys.UserKeyEncryptedAccountPrivateKey == "" || req.AccountKeys.AccountPublicKey == "" {
				http.Error(w, "missing top-level accountKeys fields", http.StatusBadRequest)
				return
			}
			if req.AccountKeys.SignatureKeyPair.SignatureAlgorithm != "mldsa44" ||
				req.AccountKeys.SecurityState.SecurityVersion != 2 ||
				req.AccountKeys.PublicKeyEncryptionKeyPair.SignedPublicKey == "" {
				http.Error(w, "invalid V2 accountKeys", http.StatusBadRequest)
				return
			}
			registeredUser.email = norm
			registeredUser.mpHash = req.MasterPasswordAuthentication.MasterPasswordAuthenticationHash
			registeredUser.wrappedKey = req.MasterPasswordUnlock.MasterKeyWrappedUserKey
			registeredUser.userKeyID = req.MasterPasswordUnlock.ContainedKeyID
			registeredUser.kdf = req.MasterPasswordAuthentication.KDF
			registeredUser.privKey = req.AccountKeys.PublicKeyEncryptionKeyPair.WrappedPrivateKey
			registeredUser.pubKeyB64 = req.AccountKeys.PublicKeyEncryptionKeyPair.PublicKey
			registeredUser.accountKeys = &AccountKeys{
				PublicKeyEncryptionKeyPair: &AccountPublicKeyPair{
					WrappedPrivateKey: req.AccountKeys.PublicKeyEncryptionKeyPair.WrappedPrivateKey,
					PublicKey:         req.AccountKeys.PublicKeyEncryptionKeyPair.PublicKey,
					SignedPublicKey:   req.AccountKeys.PublicKeyEncryptionKeyPair.SignedPublicKey,
				},
				SignatureKeyPair: &AccountSignaturePair{
					WrappedSigningKey: req.AccountKeys.SignatureKeyPair.WrappedSigningKey,
					VerifyingKey:      req.AccountKeys.SignatureKeyPair.VerifyingKey,
				},
				SecurityState: &AccountSecurityState{
					SecurityState:   req.AccountKeys.SecurityState.SecurityState,
					SecurityVersion: req.AccountKeys.SecurityState.SecurityVersion,
				},
			}
			// Wrap the V1 org key under the registered user's RSA public key.
			spkiBytes, err := base64.StdEncoding.DecodeString(registeredUser.pubKeyB64)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			pubIface, err := x509.ParsePKIXPublicKey(spkiBytes)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			rsaPub, ok := pubIface.(*rsa.PublicKey)
			if !ok {
				http.Error(w, "expected RSA public key", http.StatusBadRequest)
				return
			}
			v1OrgKeyRSA, err = crypto.EncryptRSA(v1OrgKeyRaw, rsaPub, 4)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
			_ = r.ParseForm()
			if r.FormValue("password") != registeredUser.mpHash {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  jwtToken,
				"refresh_token": "ref-v2",
				"expires_in":    3600,
				"Key":           registeredUser.wrappedKey,
				"PrivateKey":    registeredUser.privKey,
				"AccountKeys":   registeredUser.accountKeys,
				"UserDecryptionOptions": map[string]any{
					"hasMasterPassword": true,
					"masterPasswordUnlock": map[string]any{
						"kdf":                       registeredUser.kdf,
						"masterKeyEncryptedUserKey": registeredUser.wrappedKey,
						"containedKeyId":            registeredUser.userKeyID,
						"salt":                      registeredUser.email,
					},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/sync":
			list := make([]map[string]any, 0, len(ciphers))
			for _, c := range ciphers {
				list = append(list, c)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"profile": map[string]any{
					"id":          userID,
					"email":       registeredUser.email,
					"key":         registeredUser.wrappedKey,
					"privateKey":  registeredUser.privKey,
					"userKeyId":   registeredUser.userKeyID,
					"accountKeys": registeredUser.accountKeys,
					"organizations": []map[string]any{{
						"id": "org-v1", "name": "Acme V1", "key": v1OrgKeyRSA,
						"status": 2, "type": 0, "enabled": true,
					}},
				},
				"folders":     []any{},
				"collections": []any{},
				"ciphers":     list,
				"sends":       []any{},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if body["encryptedFor"] != userID || body["encryptedByKeyId"] != registeredUser.userKeyID {
				http.Error(w, "invalid encryptedFor/encryptedByKeyId", http.StatusUnprocessableEntity)
				return
			}
			dataStr, _ := body["data"].(string)
			if !isBlobDataString(dataStr) {
				http.Error(w, "expected V2 sealed blob data", http.StatusBadRequest)
				return
			}
			for _, legacy := range []string{"name", "notes", "login", "card", "identity", "secureNote", "sshKey", "bankAccount", "driversLicense", "passport", "fields", "passwordHistory"} {
				if _, ok := body[legacy]; ok {
					http.Error(w, "unexpected legacy field "+legacy, http.StatusBadRequest)
					return
				}
			}
			cipherSeq++
			id := fmt.Sprintf("cipher-%d", cipherSeq)
			body["id"] = id
			body["edit"] = true
			body["viewPassword"] = true
			body["creationDate"] = "2026-12-26T10:00:00.000000Z"
			body["revisionDate"] = "2026-12-26T10:00:00.000000Z"
			ciphers[id] = body
			_ = json.NewEncoder(w).Encode(body)

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/ciphers/") && strings.HasSuffix(r.URL.Path, "/share"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/ciphers/"), "/share")
			var payload struct {
				Cipher        map[string]any `json:"cipher"`
				CollectionIDs []string       `json:"collectionIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			sharedCipherBodies = append(sharedCipherBodies, payload.Cipher)
			payload.Cipher["id"] = id
			payload.Cipher["collectionIds"] = payload.CollectionIDs
			payload.Cipher["edit"] = true
			payload.Cipher["viewPassword"] = true
			payload.Cipher["revisionDate"] = "2026-12-26T10:05:00.000000Z"
			ciphers[id] = payload.Cipher
			_ = json.NewEncoder(w).Encode(payload.Cipher)

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/ciphers/") && !strings.Contains(strings.TrimPrefix(r.URL.Path, "/api/ciphers/"), "/"):
			id := strings.TrimPrefix(r.URL.Path, "/api/ciphers/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if body["encryptedFor"] != userID || body["encryptedByKeyId"] != registeredUser.userKeyID {
				http.Error(w, "invalid encryptedFor/encryptedByKeyId on update", http.StatusUnprocessableEntity)
				return
			}
			if existing, ok := ciphers[id]; ok {
				body["attachments"] = existing["attachments"]
			}
			body["id"] = id
			body["edit"] = true
			body["viewPassword"] = true
			body["revisionDate"] = "2026-12-26T10:02:00.000000Z"
			ciphers[id] = body
			_ = json.NewEncoder(w).Encode(body)

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/attachment/v2"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/ciphers/"), "/attachment/v2")
			var req struct {
				FileName string `json:"fileName"`
				FileSize int64  `json:"fileSize"`
				Key      string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			attID := "att-1"
			cObj := ciphers[id]
			attObj := map[string]any{
				"id":       attID,
				"fileName": req.FileName,
				"size":     fmt.Sprintf("%d", req.FileSize),
				"sizeName": "16 B",
				"key":      req.Key,
				"url":      serverURL + "/attachments/" + id + "/" + attID,
			}
			cObj["attachments"] = []any{attObj}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"attachmentId":   attID,
				"url":            "/api/ciphers/" + id + "/attachment/" + attID,
				"fileUploadType": fileUploadDirect,
				"cipherResponse": cObj,
			})

		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/attachment/"):
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/ciphers/"), "/")
			attKey := parts[0] + "/" + parts[2]
			mr, err := r.MultipartReader()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			for {
				p, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if p.FormName() == "data" {
					b, _ := io.ReadAll(p)
					attachments[attKey] = b
				}
			}
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/attachment/"):
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/ciphers/"), "/")
			cObj := ciphers[parts[0]]
			atts, _ := cObj["attachments"].([]any)
			if len(atts) == 0 {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(atts[0])

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/attachments/"):
			attKey := strings.TrimPrefix(r.URL.Path, "/attachments/")
			_, _ = w.Write(attachments[attKey])

		case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/password":
			if err := json.NewDecoder(r.Body).Decode(&passwordChangeBody); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			authData := passwordChangeBody["authenticationData"].(map[string]any)
			unlockData := passwordChangeBody["unlockData"].(map[string]any)
			if unlockData["containedKeyId"] != registeredUser.userKeyID {
				http.Error(w, "missing or mismatched containedKeyId", http.StatusUnprocessableEntity)
				return
			}
			registeredUser.mpHash = authData["masterPasswordAuthenticationHash"].(string)
			registeredUser.wrappedKey = unlockData["masterKeyWrappedUserKey"].(string)
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/kdf":
			if err := json.NewDecoder(r.Body).Decode(&kdfChangeBody); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			authData := kdfChangeBody["authenticationData"].(map[string]any)
			unlockData := kdfChangeBody["unlockData"].(map[string]any)
			if unlockData["containedKeyId"] != registeredUser.userKeyID {
				http.Error(w, "missing or mismatched containedKeyId on KDF change", http.StatusUnprocessableEntity)
				return
			}
			registeredUser.mpHash = authData["masterPasswordAuthenticationHash"].(string)
			registeredUser.wrappedKey = unlockData["masterKeyWrappedUserKey"].(string)
			w.WriteHeader(http.StatusOK)

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	ctx := context.Background()
	sess, err := RegisterAccount(ctx, srv.URL, "Alice V2", "Alice@Example.com", "master-password-v2", "my hint")
	if err != nil {
		t.Fatalf("RegisterAccount(V2): %v", err)
	}
	if sess.SecurityVersion != 2 {
		t.Fatalf("SecurityVersion = %d, want 2", sess.SecurityVersion)
	}
	if sess.UserKeyID == "" || sess.UserKeyID != registeredUser.userKeyID {
		t.Fatalf("UserKeyID = %q, want %q", sess.UserKeyID, registeredUser.userKeyID)
	}

	// Sync to load the V1 organization key into the session.
	if _, err := sess.Sync(ctx); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	// Create all 8 cipher types as V2 sealed blobs and verify exact round-trip.
	matchExact := vault.MatchExact
	linkedUser := vault.LinkedLoginUsername
	pwTime := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	items := []vault.Cipher{
		{
			Type: vault.TypeLogin, Name: "GitHub V2", Notes: "Primary account",
			Login: &vault.Login{
				Username: "alice", Password: "pw1", TOTP: "JBSWY3DPEHPK3PXP",
				PasswordRevisionDate: pwTime,
				URIs:                 []vault.LoginURI{{URI: "https://github.com", Match: &matchExact}},
				Passkeys: []vault.Passkey{{
					CredentialID: "cred-v2", KeyType: "public-key", KeyAlgorithm: "ECDSA", KeyCurve: "P-256",
					KeyValue: "secret-key", RpID: "github.com", RpName: "GitHub", UserHandle: "uh",
					UserName: "alice", UserDisplayName: "Alice", Counter: 3, Discoverable: true, CreatedAt: pwTime,
				}},
			},
			Fields: []vault.Field{
				{Name: "Code", Value: "1234", Type: vault.FieldHidden},
				{Name: "UserLink", Type: vault.FieldLinked, LinkedID: &linkedUser},
			},
			PasswordHistory: []vault.PasswordHistoryEntry{{Password: "pw0", LastUsedDate: pwTime}},
		},
		{Type: vault.TypeNote, Name: "Recovery Codes", Notes: "code-1\ncode-2"},
		{Type: vault.TypeCard, Name: "Corporate Visa", Card: &vault.Card{CardholderName: "Alice", Brand: "Visa", Number: "4111111111111111", ExpMonth: "12", ExpYear: "2030", Code: "999"}},
		{Type: vault.TypeIdentity, Name: "Alice Profile", Identity: &vault.Identity{FirstName: "Alice", LastName: "Chen", Email: "alice@example.com"}},
		{Type: vault.TypeSSHKey, Name: "Deploy Key", SSHKey: &vault.SSHKey{PrivateKey: "priv", PublicKey: "pub", KeyFingerprint: "SHA256:fp"}},
		{Type: vault.TypeBankAccount, Name: "Checking", BankAccount: &vault.BankAccount{BankName: "Acme Bank", AccountNumber: "987654", IBAN: "DE89"}},
		{Type: vault.TypeDriversLicense, Name: "CA DL", DriversLicense: &vault.DriversLicense{FirstName: "Alice", LastName: "Chen", LicenseNumber: "D123456"}},
		{Type: vault.TypePassport, Name: "US Passport", Passport: &vault.Passport{Surname: "Chen", GivenName: "Alice", PassportNumber: "P999"}},
	}
	created := make([]vault.Cipher, 0, len(items))
	for _, it := range items {
		got, err := sess.CreateCipher(ctx, it)
		if err != nil {
			t.Fatalf("CreateCipher(%s): %v", it.Name, err)
		}
		if !got.BlobEncrypted || got.BlobUnreadable || got.ReadOnly() {
			t.Fatalf("created V2 item %q should be editable blob cipher: %+v", it.Name, got)
		}
		if !strings.HasPrefix(got.Key, "7.") {
			t.Fatalf("created V2 item %q key = %q, want Type 7", it.Name, got.Key)
		}
		if got.Name != it.Name {
			t.Fatalf("name = %q, want %q", got.Name, it.Name)
		}
		created = append(created, got)
	}
	loginCipher := created[0]
	if loginCipher.Login == nil || len(loginCipher.Login.Passkeys) != 1 || loginCipher.Login.Passkeys[0].RpID != "github.com" ||
		len(loginCipher.Fields) != 2 || len(loginCipher.PasswordHistory) != 1 {
		t.Fatalf("login blob fields did not round-trip: %+v (login=%+v)", loginCipher, loginCipher.Login)
	}

	// Upload an attachment to the blob cipher, edit the cipher, and verify the
	// per-cipher key did NOT rotate and the attachment still decrypts cleanly.
	withAtt, err := sess.UploadAttachment(ctx, loginCipher.ID, "secret.txt", []byte("top-secret-bytes"))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	origKey := withAtt.Key
	withAtt.Login.Password = "pw2-edited"
	withAtt.Notes = "Updated note"
	edited, err := sess.UpdateCipher(ctx, withAtt)
	if err != nil {
		t.Fatalf("UpdateCipher(blob): %v", err)
	}
	if edited.Key != origKey {
		t.Fatalf("UpdateCipher rotated per-cipher key (would orphan attachments): got %q, want %q", edited.Key, origKey)
	}
	if edited.Login.Password != "pw2-edited" || edited.Notes != "Updated note" {
		t.Fatalf("edited blob cipher = %+v", edited)
	}
	attData, err := sess.DownloadAttachment(ctx, edited.ID, edited.Attachments[0])
	if err != nil || string(attData) != "top-secret-bytes" {
		t.Fatalf("DownloadAttachment after blob edit = (%q, %v)", string(attData), err)
	}

	// Share a personal V2 blob cipher (without attachments) into a V1 org and
	// verify it is re-encrypted as V1 structured fields under the V1 org key.
	noteCipher := created[1]
	shared, err := sess.ShareCipher(ctx, noteCipher, "org-v1", []string{"col-1"})
	if err != nil {
		t.Fatalf("ShareCipher(V2->V1 org): %v", err)
	}
	if shared.BlobEncrypted || shared.OrganizationID != "org-v1" || shared.Name != "Recovery Codes" {
		t.Fatalf("shared cipher = %+v", shared)
	}
	if len(sharedCipherBodies) != 1 {
		t.Fatalf("expected 1 share body, got %d", len(sharedCipherBodies))
	}
	if _, hasData := sharedCipherBodies[0]["data"]; hasData {
		t.Fatalf("sharing into V1 org unexpectedly sent blob data: %v", sharedCipherBodies[0])
	}
	if _, hasKeyID := sharedCipherBodies[0]["encryptedByKeyId"]; hasKeyID {
		t.Fatalf("org cipher unexpectedly sent encryptedByKeyId: %v", sharedCipherBodies[0])
	}

	// Change master password & KDF on the V2 account and verify containedKeyId.
	if err := sess.ChangeMasterPassword(ctx, "master-password-v2", "master-password-v2-new"); err != nil {
		t.Fatalf("ChangeMasterPassword(V2): %v", err)
	}
	if passwordChangeBody == nil {
		t.Fatal("password change endpoint was not called")
	}
	newKDF := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 3, Memory: 32, Parallelism: 2}
	if err := sess.ChangeKDF(ctx, "master-password-v2-new", newKDF); err != nil {
		t.Fatalf("ChangeKDF(V2): %v", err)
	}
	if kdfChangeBody == nil {
		t.Fatal("KDF change endpoint was not called")
	}
}

func TestV1RegistrationUnchangedWithoutFeatureFlag(t *testing.T) {
	var (
		finishRaw  map[string]any
		regEmail   string
		regHash    string
		regKey     string
		regPrivKey string
		serverURL  string
	)
	jwtToken := makeV2TestJWT("user-v1-legacy")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":       "2026.6.0",
				"featureStates": map[string]bool{"pm-27278-v2-password-registration": false},
				"environment":   map[string]any{"api": serverURL + "/api", "identity": serverURL + "/identity"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
			_ = json.NewEncoder(w).Encode(map[string]any{"kdf": crypto.KDFPBKDF2, "kdfIterations": MinimumPBKDF2})
		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/register/send-verification-email":
			_ = json.NewEncoder(w).Encode("tok-v1")
		case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/register/finish":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &finishRaw)
			var req RegisterRequest
			_ = json.Unmarshal(b, &req)
			regEmail = req.Email
			regHash = req.MasterPasswordHash
			regKey = req.Key
			regPrivKey = req.Keys.EncryptedPrivateKey
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
			_ = r.ParseForm()
			if r.FormValue("password") != regHash {
				http.Error(w, "bad pass", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": jwtToken, "refresh_token": "r", "expires_in": 3600,
				"Key": regKey, "PrivateKey": regPrivKey,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	sess, err := RegisterAccount(context.Background(), srv.URL, "Bob V1", "bob@example.com", "master-password-v1", "")
	if err != nil {
		t.Fatalf("RegisterAccount(V1): %v", err)
	}
	if sess.SecurityVersion != 0 || regEmail != "bob@example.com" {
		t.Fatalf("unexpected V1 session: ver=%d email=%q", sess.SecurityVersion, regEmail)
	}
	if _, hasV2 := finishRaw["accountKeys"]; hasV2 {
		t.Fatalf("V1 registration unexpectedly sent accountKeys: %v", finishRaw)
	}
	if finishRaw["key"] == nil || finishRaw["keys"] == nil || finishRaw["masterPasswordHash"] == nil {
		t.Fatalf("V1 registration missing legacy fields: %v", finishRaw)
	}
	// Personal cipher on V1 account uses structured fields, not blob data.
	body, err := sess.encryptCipher(vault.Cipher{
		Type: vault.TypeNote, Name: "V1 Note", Notes: "plain",
	})
	if err != nil {
		t.Fatalf("encryptCipher(V1): %v", err)
	}
	if _, hasData := body["data"]; hasData {
		t.Fatalf("V1 account unexpectedly wrote blob data: %v", body)
	}
	if body["name"] == nil || body["secureNote"] == nil {
		t.Fatalf("V1 account missing structured fields: %v", body)
	}
}

func TestBlobCipherSizeLimitEnforced(t *testing.T) {
	f := makeV2AccountFixture(t)
	api := NewClientWith("https://vault.example", "dev-1", Endpoints{})
	tok := tokenResponse{
		AccessToken: makeV2TestJWT("user-v2"),
		Key:         f.wrappedUserKey,
		PrivateKey:  f.wrappedPrivKey,
		AccountKeys: f.accountKeys,
	}
	sess, err := sessionFromToken(api, f.email, f.kdf, append([]byte(nil), f.mk...), &tok)
	if err != nil {
		t.Fatalf("sessionFromToken: %v", err)
	}
	huge := strings.Repeat("A", MaxCipherDataLength)
	_, err = sess.encryptCipher(vault.Cipher{
		Type:  vault.TypeNote,
		Name:  "Too Big",
		Notes: huge,
	})
	if err == nil || !strings.Contains(err.Error(), "maximum size") {
		t.Fatalf("encryptCipher(oversized blob) = %v, want maximum size error", err)
	}
}

func makeV2TestJWT(sub string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	pay := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"` + sub + `"}`))
	return hdr + "." + pay + ".sig"
}
