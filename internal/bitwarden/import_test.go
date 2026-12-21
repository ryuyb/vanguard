package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newTestUnlockedSession(t *testing.T, serverURL, email, password string) *Session {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	enc, mac := crypto.StretchMasterKey(mk)
	uk, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(uk, enc, mac)
	if err != nil {
		t.Fatal(err)
	}
	api := NewClient(serverURL)
	sess := NewSession(api, email, kdf, wrapped, "tok-access", "tok-refresh", "user-1")
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestVerifyMasterPassword(t *testing.T) {
	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "master-secret")

	if err := sess.VerifyMasterPassword("master-secret"); err != nil {
		t.Fatalf("expected valid master password, got %v", err)
	}
	if err := sess.VerifyMasterPassword("wrong-secret"); err == nil {
		t.Fatal("expected error for wrong master password")
	}
	if sess.Locked() {
		t.Fatal("VerifyMasterPassword must not lock or alter session")
	}
}

func TestImportVaultBatchesAndFolders(t *testing.T) {
	var (
		mu              sync.Mutex
		createdFolders  []string
		importBatches   int
		receivedCiphers []WireCipher
		receivedFolders []map[string]any
		receivedRels    []map[string]int
	)

	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")
	sess.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/folders":
			var body struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewBufferString(err.Error()))}, nil
			}
			id := fmt.Sprintf("new-folder-%d", len(createdFolders)+1)
			createdFolders = append(createdFolders, body.Name)
			raw, _ := json.Marshal(WireFolder{ID: id, Name: body.Name})
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil

		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/import":
			var body struct {
				Ciphers             []WireCipher     `json:"ciphers"`
				Folders             []map[string]any `json:"folders"`
				FolderRelationships []map[string]int `json:"folderRelationships"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewBufferString(err.Error()))}, nil
			}
			importBatches++
			receivedCiphers = append(receivedCiphers, body.Ciphers...)
			receivedFolders = body.Folders
			receivedRels = body.FolderRelationships
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil

		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	existing := []vault.Folder{{ID: "existing-work", Name: "Work"}}
	newFolders := []string{"Work", "Work/AWS", "Personal"}
	items := []ImportItemEntry{
		{FolderPath: "Work", Cipher: vault.Cipher{Type: vault.TypeLogin, Name: "Item 1", Login: &vault.Login{Username: "a", Password: "1"}}},
		{FolderPath: "Work/AWS", Cipher: vault.Cipher{Type: vault.TypeLogin, Name: "Item 2", Login: &vault.Login{Username: "b", Password: "2"}}},
		{FolderPath: "Personal", Cipher: vault.Cipher{Type: vault.TypeNote, Name: "Item 3", Notes: "hi"}},
	}

	var progressCalls int
	done, err := sess.ImportVault(context.Background(), existing, newFolders, items, 2, func(p ImportProgress) {
		progressCalls++
	})
	if err != nil {
		t.Fatalf("ImportVault: %v", err)
	}
	if done != 3 {
		t.Fatalf("done = %d, want 3", done)
	}
	if len(createdFolders) != 2 {
		t.Fatalf("createdFolders = %d, want 2 (Work should be reused)", len(createdFolders))
	}
	if importBatches != 2 {
		t.Fatalf("importBatches = %d, want 2", importBatches)
	}
	if len(receivedCiphers) != 3 {
		t.Fatalf("receivedCiphers = %d, want 3", len(receivedCiphers))
	}
	if progressCalls == 0 {
		t.Fatal("expected progress callbacks")
	}

	// The last batch is the one with the folder-bound cipher: Vaultwarden
	// places ciphers through folderRelationships only (a cipher's own
	// folderId is overwritten with nil), so the folders it points at and the
	// relationships must travel with the batch.
	if len(receivedFolders) == 0 || len(receivedRels) == 0 {
		t.Fatalf("import payload folders=%v relationships=%v, want both present", receivedFolders, receivedRels)
	}
	// The last batch holds the Personal cipher, whose folder is new-folder-2.
	if got := receivedFolders[0]["id"]; got != "new-folder-2" {
		t.Fatalf("import folder id = %v, want new-folder-2", got)
	}
	if got := receivedFolders[0]["name"]; got == "" || got == nil {
		t.Fatalf("import folder name = %v, want the encrypted name", got)
	}
	if len(receivedRels) != 1 || receivedRels[0]["key"] != 0 || receivedRels[0]["value"] != 0 {
		t.Fatalf("import relationships = %v, want [[key:0 value:0]]", receivedRels)
	}

	// Verify folder IDs resolved properly and ciphers decrypt back cleanly.
	dec, err := sess.decryptCiphers(receivedCiphers)
	if err != nil {
		t.Fatalf("decrypt uploaded ciphers: %v", err)
	}
	if dec[0].FolderID != "existing-work" || dec[1].FolderID != "new-folder-1" || dec[2].FolderID != "new-folder-2" {
		t.Fatalf("folder IDs = [%q, %q, %q]", dec[0].FolderID, dec[1].FolderID, dec[2].FolderID)
	}
	if dec[0].Name != "Item 1" || dec[2].Notes != "hi" {
		t.Fatalf("decrypted content mismatch: %+v", dec)
	}
}

// supportsImportFolderIDs decides whether ciphers with a folder can ride the
// import endpoint: Vaultwarden 1.30.5 (API 2023.9.1) ignores a folder's id
// and creates a duplicate per entry, 1.31.0 (2024.2.0) reuses it.
func TestSupportsImportFolderIDs(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"2023.9.1", false},
		{"2024.2.0", true},
		{"2025.1.0", true},
		{"2026.6.0", true},
		{"", true},
		{"not-a-version", true},
	}
	for _, c := range cases {
		cl := NewClient("https://vault.example.test")
		cl.serverVersion = c.version
		if got := cl.supportsImportFolderIDs(); got != c.want {
			t.Errorf("supportsImportFolderIDs(%q) = %v, want %v", c.version, got, c.want)
		}
	}
}

// An older server (no folder-id reuse on import) must get folder-bound
// ciphers through CreateCipher instead of the import endpoint, or the folder
// would be duplicated as a copy per entry; ciphers without a folder still
// ride the import endpoint.
func TestImportVaultLegacyServerUsesCreateCipherForFolders(t *testing.T) {
	var (
		mu          sync.Mutex
		created     []string
		imported    int
		session     = newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")
		createCalls = 0
	)
	session.API.serverVersion = "2023.9.1" // Vaultwarden 1.30.5
	session.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers":
			createCalls++
			var cipher map[string]any
			_ = json.NewDecoder(r.Body).Decode(&cipher)
			name, _ := cipher["name"].(string)
			id := fmt.Sprintf("created-%d", createCalls)
			created = append(created, id)
			raw, _ := json.Marshal(map[string]any{
				"id": id, "type": cipher["type"], "name": name,
				"folderId": cipher["folderId"],
			})
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/import":
			imported++
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	existing := []vault.Folder{{ID: "f-1", Name: "Work"}}
	items := []ImportItemEntry{
		{FolderPath: "Work", Cipher: vault.Cipher{Type: vault.TypeLogin, Name: "In Folder", Login: &vault.Login{Username: "a", Password: "1"}}},
		{Cipher: vault.Cipher{Type: vault.TypeNote, Name: "Loose Note", Notes: "n"}},
	}
	done, err := session.ImportVault(context.Background(), existing, nil, items, 500, nil)
	if err != nil {
		t.Fatalf("ImportVault: %v", err)
	}
	if done != 2 {
		t.Fatalf("done = %d, want 2", done)
	}
	if createCalls != 1 || imported != 1 {
		t.Fatalf("CreateCipher calls = %d, import calls = %d, want 1 and 1", createCalls, imported)
	}
	if len(created) != 1 {
		t.Fatalf("created = %v", created)
	}
}

// ImportCiphersBatch on an older server (one that does not reuse folder ids
// on import) must not send folder-bound ciphers through the import endpoint:
// it creates them with CreateCipher, and only loose ciphers ride the batch.
func TestImportCiphersBatchLegacyServerRoutesFoldersThroughCreateCipher(t *testing.T) {
	var (
		mu          sync.Mutex
		creates     int
		importCalls int
	)
	sess := newTestUnlockedSession(t, "https://vault.example.test", "u@example.com", "pw")
	sess.API.serverVersion = "2023.9.1" // Vaultwarden 1.30.5
	sess.API.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers":
			creates++
			var cipher map[string]any
			_ = json.NewDecoder(r.Body).Decode(&cipher)
			raw, _ := json.Marshal(map[string]any{
				"id": "created-1", "type": cipher["type"], "name": cipher["name"],
				"folderId": cipher["folderId"],
			})
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/import":
			importCalls++
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	err := sess.ImportCiphersBatch(context.Background(), []vault.Cipher{
		{Type: vault.TypeLogin, Name: "In Folder", FolderID: "f-1", Login: &vault.Login{Username: "a", Password: "1"}},
		{Type: vault.TypeNote, Name: "Loose", Notes: "n"},
	})
	if err != nil {
		t.Fatalf("ImportCiphersBatch: %v", err)
	}
	if creates != 1 || importCalls != 1 {
		t.Fatalf("CreateCipher calls = %d, import calls = %d, want 1 and 1", creates, importCalls)
	}
}
