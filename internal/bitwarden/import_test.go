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
				Ciphers []WireCipher `json:"ciphers"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewBufferString(err.Error()))}, nil
			}
			importBatches++
			receivedCiphers = append(receivedCiphers, body.Ciphers...)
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
