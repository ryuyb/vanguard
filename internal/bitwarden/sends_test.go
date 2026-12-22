package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func newTestSession(t *testing.T, serverURL string) *Session {
	t.Helper()
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	api := NewClient(serverURL)
	api.SetTokens("test-access-token", "test-refresh-token")
	return &Session{
		API:          api,
		UserID:       "user-1",
		Email:        "avery@example.com",
		userKey:      userKey,
		encKey:       userKey[:32],
		macKey:       userKey[32:],
		AccessToken:  "test-access-token",
		RefreshToken: "test-refresh-token",
	}
}

func TestSendTextAndFileV2AndFallback(t *testing.T) {
	var (
		storedSend  WireSend
		storedBytes []byte
		legacyOnly  bool
		lastPath    string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sends":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			txtObj, _ := req["text"].(map[string]any)
			var pw *string
			if p, ok := req["password"].(string); ok && p != "" {
				pw = &p
			}
			var notes *string
			if n, ok := req["notes"].(string); ok && n != "" {
				notes = &n
			}
			storedSend = WireSend{
				ID:           "send-1",
				AccessID:     "access-1",
				Type:         0,
				Name:         req["name"].(string),
				Notes:        notes,
				Key:          req["key"].(string),
				DeletionDate: req["deletionDate"].(string),
				RevisionDate: FormatWireTime(time.Now()),
				Password:     pw,
				Disabled:     req["disabled"].(bool),
				HideEmail:    req["hideEmail"].(bool),
				Text: &WireSendText{
					Text:   txtObj["text"].(string),
					Hidden: txtObj["hidden"].(bool),
				},
			}
			_ = json.NewEncoder(w).Encode(storedSend)

		case r.Method == http.MethodPut && r.URL.Path == "/api/sends/send-1/remove-password":
			storedSend.Password = nil
			_ = json.NewEncoder(w).Encode(storedSend)

		case r.Method == http.MethodPost && r.URL.Path == "/api/sends/file/v2":
			if legacyOnly {
				http.NotFound(w, r)
				return
			}
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			fileObj, _ := req["file"].(map[string]any)
			storedSend = WireSend{
				ID:           "send-file-1",
				AccessID:     "access-file-1",
				Type:         1,
				Name:         req["name"].(string),
				Key:          req["key"].(string),
				DeletionDate: req["deletionDate"].(string),
				RevisionDate: FormatWireTime(time.Now()),
				File: &WireSendFile{
					ID:       "file-1",
					FileName: fileObj["fileName"].(string),
					Size:     FlexSize(int64(req["fileLength"].(float64))),
					SizeName: "12 B",
				},
			}
			_ = json.NewEncoder(w).Encode(sendFileUploadV2Response{
				FileUploadType: fileUploadDirect,
				URL:            "/sends/send-file-1/file/file-1",
				SendResponse:   &storedSend,
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/sends/send-file-1/file/file-1":
			mr, err := r.MultipartReader()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			part, err := mr.NextPart()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			storedBytes, _ = io.ReadAll(part)
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodPost && r.URL.Path == "/api/sends/file":
			mr, err := r.MultipartReader()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			var model map[string]any
			for {
				part, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				raw, _ := io.ReadAll(part)
				switch part.FormName() {
				case "model":
					_ = json.Unmarshal(raw, &model)
				case "data":
					storedBytes = raw
				}
			}
			fileObj, _ := model["file"].(map[string]any)
			storedSend = WireSend{
				ID:           "send-legacy-1",
				AccessID:     "access-legacy-1",
				Type:         1,
				Name:         model["name"].(string),
				Key:          model["key"].(string),
				DeletionDate: model["deletionDate"].(string),
				RevisionDate: FormatWireTime(time.Now()),
				File: &WireSendFile{
					ID:       "file-legacy-1",
					FileName: fileObj["fileName"].(string),
					Size:     FlexSize(len(storedBytes)),
					SizeName: "12 B",
				},
			}
			_ = json.NewEncoder(w).Encode(storedSend)

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/sends/"):
			_ = json.NewEncoder(w).Encode(storedSend)

		case r.Method == http.MethodPost && r.URL.Path == "/api/sends/send-file-1/access/file/file-1":
			_ = json.NewEncoder(w).Encode(sendFileDownloadResponse{
				ID:  "file-1",
				URL: "/sends/send-file-1/file-1?t=signed",
			})

		case r.Method == http.MethodGet && r.URL.Path == "/sends/send-file-1/file-1":
			_, _ = w.Write(storedBytes)

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/sends/"):
			w.WriteHeader(http.StatusOK)

		default:
			http.Error(w, "unhandled "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sess := newTestSession(t, srv.URL)
	ctx := context.Background()

	// Text send create + remove password.
	s, err := sess.CreateTextSend(ctx, vault.Send{
		Name:         "Secret",
		Notes:        "my note",
		DeletionDate: time.Now().UTC().Add(24 * time.Hour),
		Text:         &vault.SendText{Text: "hello world", Hidden: true},
	}, "pw123")
	if err != nil {
		t.Fatalf("CreateTextSend: %v", err)
	}
	if !s.HasPassword || s.Text == nil || s.Text.Text != "hello world" {
		t.Fatalf("unexpected text send: %+v", s)
	}
	s, err = sess.RemoveSendPassword(ctx, s.ID)
	if err != nil || s.HasPassword {
		t.Fatalf("RemoveSendPassword: %+v, err=%v", s, err)
	}

	// File send v2 upload + download & decrypt.
	plain := []byte("hello binary")
	fs, err := sess.CreateFileSend(ctx, vault.Send{
		Name:         "Doc",
		DeletionDate: time.Now().UTC().Add(24 * time.Hour),
	}, "doc.txt", plain, "")
	if err != nil {
		t.Fatalf("CreateFileSend v2: %v (last=%s)", err, lastPath)
	}
	got, err := sess.DownloadSendFile(ctx, fs, "")
	if err != nil {
		t.Fatalf("DownloadSendFile: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("downloaded %q, want %q", got, plain)
	}

	// File send legacy 404 fallback.
	legacyOnly = true
	fsLegacy, err := sess.CreateFileSend(ctx, vault.Send{
		Name:         "Legacy Doc",
		DeletionDate: time.Now().UTC().Add(24 * time.Hour),
	}, "legacy.txt", plain, "")
	if err != nil {
		t.Fatalf("CreateFileSend legacy fallback: %v", err)
	}
	if fsLegacy.ID != "send-legacy-1" || fsLegacy.File == nil || fsLegacy.File.FileName != "legacy.txt" {
		t.Fatalf("unexpected legacy send: %+v", fsLegacy)
	}
}
