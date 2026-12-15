package bitwarden

import (
	"context"
	"os"
	"testing"
	"time"
	"vanguard/internal/vault"
)

// The integration tests below run against a real Vaultwarden server when
// VANGUARD_E2E_SERVER names one. They are skipped otherwise: the normal
// suite never touches the network.

func e2eServer(t *testing.T) string {
	t.Helper()
	srv := os.Getenv("VANGUARD_E2E_SERVER")
	if srv == "" {
		t.Skip("set VANGUARD_E2E_SERVER to run against a real Vaultwarden server")
	}
	return srv
}

func TestRemoteRoundTrip(t *testing.T) {
	server := e2eServer(t)
	email := os.Getenv("VANGUARD_E2E_EMAIL")
	password := os.Getenv("VANGUARD_E2E_PASSWORD")
	if email == "" || password == "" {
		t.Skip("set VANGUARD_E2E_EMAIL and VANGUARD_E2E_PASSWORD")
	}
	ctx := context.Background()

	sess, err := OpenSession(ctx, server, email, password)
	if err != nil {
		t.Fatalf("openSession: %v", err)
	}
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	t.Logf("synced %d ciphers, %d folders", len(v.Ciphers), len(v.Folders))

	// Folder round trip.
	f, err := sess.CreateFolder(ctx, "Vanguard/E2E Test")
	if err != nil {
		t.Fatalf("createFolder: %v", err)
	}
	if f.Name != "Vanguard/E2E Test" {
		t.Fatalf("folder name = %q", f.Name)
	}
	before := time.Now()
	_ = before

	// Cipher create + read back.
	rev := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	uriMatchExact := vault.MatchExact
	c := vault.Cipher{
		Type: vault.TypeLogin, Name: "E2E Login", FolderID: f.ID, Favorite: true, Reprompt: 1,
		Notes: "note text",
		Login: &vault.Login{
			Username: "u@example.com", Password: "p@ss w0rd", TOTP: "JBSWY3DPEHPK3PXP",
			PasswordRevisionDate: rev,
			URIs: []vault.LoginURI{
				{URI: "https://example.com", Match: &uriMatchExact},
				{URI: "https://example.org"},
			},
		},
		Fields: []vault.Field{
			{Name: "Recovery", Value: "yes", Type: vault.FieldText},
			{Name: "PIN", Value: "1234", Type: vault.FieldHidden},
			{Name: "Agree", Value: "true", Type: vault.FieldBoolean},
		},
	}
	stored, err := sess.CreateCipher(ctx, c)
	if err != nil {
		t.Fatalf("createCipher: %v", err)
	}
	t.Logf("created cipher %s", stored.ID)
	if stored.Name != c.Name || stored.Login == nil || stored.Login.Username != c.Login.Username ||
		stored.Login.Password != c.Login.Password || stored.Login.TOTP != c.Login.TOTP {
		t.Fatalf("stored = %+v login=%+v", stored, stored.Login)
	}
	if len(stored.Login.URIs) != 2 || stored.Login.URIs[0].Match == nil || *stored.Login.URIs[0].Match != vault.MatchExact {
		t.Fatalf("uris = %+v", stored.Login.URIs)
	}
	if len(stored.Fields) != 3 || stored.Fields[1].Type != vault.FieldHidden || stored.Fields[2].Type != vault.FieldBoolean {
		t.Fatalf("fields = %+v", stored.Fields)
	}
	if !stored.Favorite || stored.Reprompt != 1 || stored.FolderID != f.ID {
		t.Fatalf("meta = fav %v reprompt %d folder %q", stored.Favorite, stored.Reprompt, stored.FolderID)
	}

	// Update: rename and move.
	c2 := stored
	c2.Name = "E2E Login Renamed"
	c2.FolderID = ""
	c2.Login.Password = "new-password"
	updated, err := sess.UpdateCipher(ctx, c2)
	if err != nil {
		t.Fatalf("updateCipher: %v", err)
	}
	if updated.Name != c2.Name || updated.FolderID != "" || updated.Login.Password != "new-password" {
		t.Fatalf("updated = %+v", updated)
	}

	// Partial: favorite off and back to the folder.
	part, err := sess.PartialCipher(ctx, stored.ID, f.ID, false)
	if err != nil {
		t.Fatalf("partialCipher: %v", err)
	}
	if part.Favorite || part.FolderID != f.ID {
		t.Fatalf("partial = fav %v folder %q", part.Favorite, part.FolderID)
	}

	// Trash and restore.
	if err := sess.TrashCipher(ctx, stored.ID, true); err != nil {
		t.Fatalf("trash: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after trash: %v", err)
	}
	if got := v.ByID(stored.ID); got.DeletedAt == nil {
		t.Fatalf("cipher not in trash after trash")
	}
	if err := sess.TrashCipher(ctx, stored.ID, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after restore: %v", err)
	}
	if got := v.ByID(stored.ID); got.DeletedAt != nil {
		t.Fatalf("cipher still trashed after restore")
	}

	// Delete forever.
	if err := sess.DeleteCipher(ctx, stored.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := sess.DeleteFolder(ctx, f.ID); err != nil {
		t.Fatalf("deleteFolder: %v", err)
	}
}

func TestRemotePush(t *testing.T) {
	server := e2eServer(t)
	access := os.Getenv("VANGUARD_E2E_ACCESS_TOKEN")
	if access == "" {
		t.Skip("set VANGUARD_E2E_ACCESS_TOKEN")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan PushEvent, 4)
	up := make(chan bool, 4)
	n := StartNotifier(ctx, server+"/notifications", func() string { return access }, func(ev PushEvent) { got <- ev }, func(ok bool) { up <- ok })
	defer n.Stop()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case ok := <-up:
			t.Logf("connected: %v", ok)
			if ok {
				return
			}
		case <-deadline:
			t.Fatal("never connected")
		}
	}
}
