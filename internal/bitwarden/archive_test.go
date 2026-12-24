package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/crypto"
)

func newArchiveTestSession(t *testing.T, serverURL string) *Session {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey("master-pw", "user@example.com", kdf)
	if err != nil {
		t.Fatal(err)
	}
	se, sm := crypto.StretchMasterKey(mk)
	uk, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(uk, se, sm)
	if err != nil {
		t.Fatal(err)
	}
	api := NewClient(serverURL)
	sess := NewSession(api, "user@example.com", kdf, wrapped, "tok-access", "tok-refresh", "user-1")
	if err := sess.UnlockWith("master-pw"); err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestArchiveWirePreservesUnknownFieldsAndSnapshot(t *testing.T) {
	sess := newArchiveTestSession(t, "http://127.0.0.1:1")
	encName, err := sess.Enc("Legacy Bank")
	if err != nil {
		t.Fatal(err)
	}
	rawJSON := `{
		"id": "c-1",
		"type": 2,
		"name": "` + encName + `",
		"archivedDate": "2026-12-20T08:30:00.000000Z",
		"deletedDate": null,
		"revisionDate": "2026-12-20T08:30:00.000000Z",
		"creationDate": "2026-12-01T00:00:00.000000Z",
		"secureNote": {"type": 0},
		"futureServerFlag": "keep-me",
		"futureNested": {"a": 42}
	}`
	var w WireCipher
	if err := json.Unmarshal([]byte(rawJSON), &w); err != nil {
		t.Fatal(err)
	}
	c, err := sess.decryptCipher(w)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Archived() || c.ArchivedAt.Format(time.RFC3339) != "2026-12-20T08:30:00Z" {
		t.Fatalf("ArchivedAt = %v, want 2026-12-20T08:30:00Z", c.ArchivedAt)
	}

	// Snapshot JSON round-trip preserves archivedDate and unknown fields.
	snapBytes, err := json.Marshal(VaultSnapshot{
		Version: 2,
		UserID:  "user-1",
		Ciphers: []WireCipher{w},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(snapBytes), `"futureServerFlag":"keep-me"`) || !strings.Contains(string(snapBytes), `"archivedDate":"2026-12-20T08:30:00.000000Z"`) {
		t.Fatalf("snapshot lost unknown field or archivedDate: %s", string(snapBytes))
	}
	var loaded VaultSnapshot
	if err := json.Unmarshal(snapBytes, &loaded); err != nil {
		t.Fatal(err)
	}
	decodedVault, err := sess.DecodeSnapshot(loaded)
	if err != nil {
		t.Fatal(err)
	}
	got := decodedVault.ByID("c-1")
	if !got.Archived() {
		t.Fatalf("DecodeSnapshot lost ArchivedAt")
	}

	// Encrypting an edit patches Raw so unknown fields and archivedDate survive.
	got.Notes = "updated note"
	body, err := sess.encryptCipher(got)
	if err != nil {
		t.Fatal(err)
	}
	if body["futureServerFlag"] != "keep-me" {
		t.Fatalf("encryptCipher dropped unknown field: %+v", body)
	}
	if body["archivedDate"] != "2026-12-20T08:30:00.000000Z" {
		t.Fatalf("encryptCipher archivedDate = %v", body["archivedDate"])
	}
	if body["lastKnownRevisionDate"] != "2026-12-20T08:30:00.000000Z" {
		t.Fatalf("lastKnownRevisionDate = %v", body["lastKnownRevisionDate"])
	}
}

func TestArchiveHTTPModernAndLegacyServerCompatibility(t *testing.T) {
	ctx := context.Background()

	t.Run("modern_1_37_5_endpoints", func(t *testing.T) {
		var mu sync.Mutex
		archived := map[string]string{}
		var rawName string

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/config":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"version":       "2026.6.0",
					"featureStates": map[string]bool{"pm-19148-innovation-archive": true},
				})
			case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c1/archive":
				mu.Lock()
				archived["c1"] = "2026-12-24T10:00:00.000000Z"
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":               "c1",
					"type":             2,
					"name":             rawName,
					"archivedDate":     "2026-12-24T10:00:00.000000Z",
					"revisionDate":     "2026-12-24T10:00:00.000000Z",
					"futureServerProp": "preserved",
				})
			case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c1/unarchive":
				mu.Lock()
				delete(archived, "c1")
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":               "c1",
					"type":             2,
					"name":             rawName,
					"archivedDate":     nil,
					"revisionDate":     "2026-12-24T10:01:00.000000Z",
					"futureServerProp": "preserved",
				})
			case r.Method == http.MethodPut && (r.URL.Path == "/api/ciphers/archive" || r.URL.Path == "/api/ciphers/unarchive"):
				var req struct {
					IDs []string `json:"ids"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				isArchive := strings.HasSuffix(r.URL.Path, "/archive")
				data := make([]map[string]any, 0, len(req.IDs))
				for _, id := range req.IDs {
					var ad any
					if isArchive {
						ad = "2026-12-24T10:02:00.000000Z"
					}
					data = append(data, map[string]any{
						"id":           id,
						"type":         2,
						"name":         rawName,
						"archivedDate": ad,
						"revisionDate": "2026-12-24T10:02:00.000000Z",
					})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		sess := newArchiveTestSession(t, srv.URL)
		var err error
		rawName, err = sess.Enc("Note")
		if err != nil {
			t.Fatal(err)
		}

		stored, err := sess.ArchiveCipher(ctx, "c1", true)
		if err != nil {
			t.Fatalf("ArchiveCipher(true): %v", err)
		}
		if !stored.Archived() || !strings.Contains(string(stored.Raw), `"futureServerProp":"preserved"`) {
			t.Fatalf("stored = %+v raw=%s", stored, string(stored.Raw))
		}
		if !sess.SupportsArchive() {
			t.Fatal("SupportsArchive = false, want true")
		}

		unarchived, err := sess.ArchiveCipher(ctx, "c1", false)
		if err != nil {
			t.Fatalf("ArchiveCipher(false): %v", err)
		}
		if unarchived.Archived() {
			t.Fatal("unarchived still has ArchivedAt")
		}

		bulk, err := sess.ArchiveCiphers(ctx, []string{"c1", "c2"}, true)
		if err != nil || len(bulk) != 2 || !bulk[0].Archived() || !bulk[1].Archived() {
			t.Fatalf("ArchiveCiphers(true) = %+v, err=%v", bulk, err)
		}
		bulkUn, err := sess.ArchiveCiphers(ctx, []string{"c1", "c2"}, false)
		if err != nil || len(bulkUn) != 2 || bulkUn[0].Archived() || bulkUn[1].Archived() {
			t.Fatalf("ArchiveCiphers(false) = %+v, err=%v", bulkUn, err)
		}
	})

	t.Run("legacy_1_30_5_unsupported", func(t *testing.T) {
		archiveHits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/api/config" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"version":       "2023.9.1",
					"featureStates": map[string]bool{"fido2-vault-credentials": true},
				})
				return
			}
			archiveHits++
			http.NotFound(w, r)
		}))
		defer srv.Close()

		sess := newArchiveTestSession(t, srv.URL)
		if _, err := sess.ArchiveCipher(ctx, "c1", true); !errors.Is(err, ErrServerUnsupportedArchive) {
			t.Fatalf("ArchiveCipher err = %v, want ErrServerUnsupportedArchive", err)
		}
		if _, err := sess.ArchiveCiphers(ctx, []string{"c1"}, true); !errors.Is(err, ErrServerUnsupportedArchive) {
			t.Fatalf("ArchiveCiphers err = %v, want ErrServerUnsupportedArchive", err)
		}
		if sess.SupportsArchive() {
			t.Fatal("SupportsArchive = true on 1.30.5, want false")
		}
		if archiveHits != 0 {
			t.Fatalf("archive endpoints called %d times on 1.30.5, want 0 (gated by /api/config)", archiveHits)
		}
	})

	t.Run("no_config_404_fallback_marks_unsupported", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()

		sess := newArchiveTestSession(t, srv.URL)
		if _, err := sess.ArchiveCipher(ctx, "c1", true); !errors.Is(err, ErrServerUnsupportedArchive) {
			t.Fatalf("ArchiveCipher 404 err = %v, want ErrServerUnsupportedArchive", err)
		}
		if sess.SupportsArchive() {
			t.Fatal("SupportsArchive should be false after 404 fallback")
		}
	})
}
