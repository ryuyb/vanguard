package bitwarden

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestSendAuthTypeInWrites checks the authType every Send write carries.
// Vaultwarden 1.38+ / Bitwarden 2026.7+ require it (422 without it):
// 1 = password protection (new or already stored), 2 = none, 0 = emailed
// code, which must keep its addresses because the server refuses one with
// no addresses and sending 2 would strip the protection.
func TestSendAuthTypeInWrites(t *testing.T) {
	var (
		sess       *Session
		lastBody   map[string]any
		lastPath   string
		lastMethod string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod = r.URL.Path, r.Method
		lastBody = nil
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		enc, mac := sess.keys()
		sendKey, err := crypto.NewSendKey()
		if err != nil {
			t.Errorf("NewSendKey: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		wrappedKey, err := crypto.EncryptBytes(sendKey, enc, mac)
		if err != nil {
			t.Errorf("encrypt send key: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sEnc, sMac, err := crypto.StretchSendKey(sendKey)
		if err != nil {
			t.Errorf("StretchSendKey: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		encStr := func(v string) string {
			s, err := crypto.EncryptString(v, sEnc, sMac)
			if err != nil {
				t.Errorf("encrypt %q: %v", v, err)
			}
			return s
		}
		stored := WireSend{
			ID:           "send-1",
			AccessID:     "access-1",
			Type:         0,
			Name:         encStr("Doc"),
			Key:          wrappedKey,
			DeletionDate: FormatWireTime(time.Now().UTC().Add(24 * time.Hour)),
			RevisionDate: FormatWireTime(time.Now()),
			Text:         &WireSendText{Text: encStr("hello")},
			Object:       "send",
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/sends/file/v2" {
			stored.Type = 1
			stored.Text = nil
			stored.File = &WireSendFile{ID: "f-1", FileName: encStr("a.txt"), Size: 3, SizeName: "3 B"}
			_ = json.NewEncoder(w).Encode(sendFileUploadV2Response{
				FileUploadType: fileUploadDirect,
				URL:            "/api/sends/send-1/attachment/f-1",
				SendResponse:   &stored,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(stored)
	}))
	defer srv.Close()

	sess = newTestSession(t, srv.URL)
	ctx := context.Background()
	base := vault.Send{
		Name:         "Doc",
		DeletionDate: time.Now().UTC().Add(24 * time.Hour),
	}
	newKey := func() []byte {
		k, err := crypto.NewSendKey()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	// New Send with a password: authType 1, and the password hash is sent.
	withPassword := base
	withPassword.Text = &vault.SendText{Text: "hello"}
	if _, err := sess.CreateTextSend(ctx, withPassword, "pw-one"); err != nil {
		t.Fatalf("CreateTextSend: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/sends" {
		t.Fatalf("create request = %s %s", lastMethod, lastPath)
	}
	if got := lastBody["authType"]; got != float64(sendAuthTypePassword) {
		t.Fatalf("create with password authType = %v, want %d", got, sendAuthTypePassword)
	}
	if _, ok := lastBody["password"]; !ok {
		t.Fatalf("create with password sent no password field: %v", lastBody)
	}

	// New Send without a password: authType 2, and no password field.
	plain := base
	plain.Text = &vault.SendText{Text: "hello"}
	if _, err := sess.CreateTextSend(ctx, plain, ""); err != nil {
		t.Fatalf("CreateTextSend (no password): %v", err)
	}
	if got := lastBody["authType"]; got != float64(sendAuthTypeNone) {
		t.Fatalf("create without password authType = %v, want %d", got, sendAuthTypeNone)
	}
	if _, ok := lastBody["password"]; ok {
		t.Fatalf("create without password sent a password field: %v", lastBody)
	}

	// Updating a Send that already has a password without sending a new one
	// keeps authType 1; authType 2 would strip the stored password.
	existing := base
	existing.ID = "send-1"
	existing.Key = newKey()
	existing.HasPassword = true
	existing.Text = &vault.SendText{Text: "hello"}
	if _, err := sess.UpdateSend(ctx, existing, ""); err != nil {
		t.Fatalf("UpdateSend (keep password): %v", err)
	}
	if lastMethod != http.MethodPut || lastPath != "/api/sends/send-1" {
		t.Fatalf("update request = %s %s", lastMethod, lastPath)
	}
	if got := lastBody["authType"]; got != float64(sendAuthTypePassword) {
		t.Fatalf("update keeping password authType = %v, want %d", got, sendAuthTypePassword)
	}
	if _, ok := lastBody["password"]; ok {
		t.Fatalf("update keeping password sent a new password: %v", lastBody)
	}

	// Updating a Send with a new password sends authType 1 and the hash.
	if _, err := sess.UpdateSend(ctx, existing, "pw-two"); err != nil {
		t.Fatalf("UpdateSend (new password): %v", err)
	}
	if got := lastBody["authType"]; got != float64(sendAuthTypePassword) {
		t.Fatalf("update setting password authType = %v, want %d", got, sendAuthTypePassword)
	}
	if _, ok := lastBody["password"]; !ok {
		t.Fatalf("update setting password sent no password field: %v", lastBody)
	}

	// A Send already protected by an emailed code keeps authType 0 and its
	// addresses; a password-less update must not downgrade it to 2.
	emailVerified := base
	emailVerified.ID = "send-email"
	emailVerified.Key = newKey()
	emailVerified.Text = &vault.SendText{Text: "hello"}
	authEmail := sendAuthTypeEmail
	emails := "a@example.com,b@example.com"
	sess.upsertWireSend(WireSend{
		ID:       "send-email",
		Type:     0,
		AuthType: &authEmail,
		Emails:   &emails,
	})
	if _, err := sess.UpdateSend(ctx, emailVerified, ""); err != nil {
		t.Fatalf("UpdateSend (email verified): %v", err)
	}
	if got := lastBody["authType"]; got != float64(sendAuthTypeEmail) {
		t.Fatalf("update of email-verified send authType = %v, want %d", got, sendAuthTypeEmail)
	}
	if got := lastBody["emails"]; got != emails {
		t.Fatalf("update of email-verified send emails = %v, want %q", got, emails)
	}
}
