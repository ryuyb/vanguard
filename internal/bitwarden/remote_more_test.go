package bitwarden

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// The tests in this file cover the server interactions the other remote
// tests do not reach: folder rename, bulk operations, a single-cipher
// fetch, attachments, the profile, the refresh-token exchange, import and
// the two-step sign-in. Each cleans up what it creates.

// TestRemoteFolderAndBulkOps drives UpdateFolder, MoveCiphers, GetCipher and
// the bulk trash/restore/delete routes against a real server.
func TestRemoteFolderAndBulkOps(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	f, err := sess.CreateFolder(ctx, "Vanguard E2E Bulk")
	if err != nil {
		t.Fatalf("createFolder: %v", err)
	}
	renamed, err := sess.UpdateFolder(ctx, f.ID, "Vanguard E2E Bulk Renamed")
	if err != nil {
		t.Fatalf("updateFolder: %v", err)
	}
	if renamed.ID != f.ID || renamed.Name != "Vanguard E2E Bulk Renamed" {
		t.Fatalf("renamed folder = %+v", renamed)
	}
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after folder rename: %v", err)
	}
	if got, ok := v.FolderByID(f.ID); !ok || got.Name != renamed.Name {
		t.Fatalf("synced folder = %+v (ok=%v)", got, ok)
	}

	ids := make([]string, 0, 3)
	for i := range 3 {
		c, err := sess.CreateCipher(ctx, vault.Cipher{
			Type: vault.TypeLogin, Name: "Vanguard E2E Bulk " + string(rune('A'+i)),
			Login: &vault.Login{Username: "bulk", Password: "pw"},
		})
		if err != nil {
			t.Fatalf("createCipher %d: %v", i, err)
		}
		ids = append(ids, c.ID)
	}
	defer func() {
		// Anything the test did not delete goes away here.
		_ = sess.DeleteCiphers(context.Background(), ids)
		_ = sess.DeleteFolder(context.Background(), f.ID)
	}()

	got, err := sess.GetCipher(ctx, ids[0])
	if err != nil {
		t.Fatalf("getCipher: %v", err)
	}
	if got.ID != ids[0] || got.Name != "Vanguard E2E Bulk A" {
		t.Fatalf("getCipher = %+v", got)
	}

	if err := sess.MoveCiphers(ctx, ids[:2], f.ID); err != nil {
		t.Fatalf("moveCiphers: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after move: %v", err)
	}
	for _, id := range ids[:2] {
		if c := v.ByID(id); c.FolderID != f.ID {
			t.Fatalf("cipher %s folder = %q, want %q", id, c.FolderID, f.ID)
		}
	}
	if c := v.ByID(ids[2]); c.FolderID != "" {
		t.Fatalf("unmoved cipher folder = %q", c.FolderID)
	}

	if err := sess.TrashCiphers(ctx, ids, true); err != nil {
		t.Fatalf("trashCiphers: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after bulk trash: %v", err)
	}
	for _, id := range ids {
		if v.ByID(id).DeletedAt == nil {
			t.Fatalf("cipher %s not trashed", id)
		}
	}
	if err := sess.TrashCiphers(ctx, ids[:2], false); err != nil {
		t.Fatalf("restore ciphers: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after bulk restore: %v", err)
	}
	for _, id := range ids[:2] {
		if v.ByID(id).DeletedAt != nil {
			t.Fatalf("cipher %s still trashed after restore", id)
		}
	}
	if err := sess.DeleteCiphers(ctx, ids[2:]); err != nil {
		t.Fatalf("deleteCiphers: %v", err)
	}
	if err := sess.DeleteFolder(ctx, f.ID); err != nil {
		t.Fatalf("deleteFolder: %v", err)
	}
}

// TestRemoteAttachments drives UploadAttachment, DownloadAttachment and
// DeleteAttachment against a real server. Vaultwarden answers the v2 upload
// endpoint with a path relative to the API base ("/ciphers/...") rather
// than an absolute URL, so this also covers where the encrypted blob is
// posted.
func TestRemoteAttachments(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	c, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeNote, Name: "Vanguard E2E Attachment", Notes: "with a file",
	})
	if err != nil {
		t.Fatalf("createCipher: %v", err)
	}
	defer func() { _ = sess.DeleteCipher(context.Background(), c.ID) }()

	plain := []byte("attachment payload " + time.Now().Format(time.RFC3339Nano))
	updated, err := sess.UploadAttachment(ctx, c.ID, "recovery.txt", plain)
	if err != nil {
		t.Fatalf("uploadAttachment: %v", err)
	}
	if len(updated.Attachments) != 1 || updated.Attachments[0].FileName != "recovery.txt" {
		t.Fatalf("attachments after upload = %+v", updated.Attachments)
	}
	att := updated.Attachments[0]
	if att.ID == "" || att.Key == "" {
		t.Fatalf("attachment metadata = %+v", att)
	}

	got, err := sess.DownloadAttachment(ctx, c.ID, att)
	if err != nil {
		t.Fatalf("downloadAttachment: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("downloaded %q, want %q", got, plain)
	}

	fresh, err := sess.GetCipher(ctx, c.ID)
	if err != nil {
		t.Fatalf("getCipher: %v", err)
	}
	if len(fresh.Attachments) != 1 || fresh.Attachments[0].ID != att.ID {
		t.Fatalf("fetched attachments = %+v", fresh.Attachments)
	}

	if err := sess.DeleteAttachment(ctx, c.ID, att.ID); err != nil {
		t.Fatalf("deleteAttachment: %v", err)
	}
	after, err := sess.GetCipher(ctx, c.ID)
	if err != nil {
		t.Fatalf("getCipher after delete: %v", err)
	}
	if len(after.Attachments) != 0 {
		t.Fatalf("attachments after delete = %+v", after.Attachments)
	}
}

// TestRemoteProfileAndTokenRefresh drives UpdateProfile, the profile read
// and the refresh-token exchange (EnsureToken) against a real server.
func TestRemoteProfileAndTokenRefresh(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	oldName := profileName(t, ctx, sess)
	const newName = "Vanguard E2E Renamed"
	if err := sess.UpdateProfile(ctx, newName); err != nil {
		t.Fatalf("updateProfile: %v", err)
	}
	defer func() {
		if err := sess.UpdateProfile(context.Background(), oldName); err != nil {
			t.Logf("restore profile name %q: %v", oldName, err)
		}
	}()
	if got := profileName(t, ctx, sess); got != newName {
		t.Fatalf("profile name = %q, want %q", got, newName)
	}

	// Force the refresh path: EnsureToken trades the refresh token at the
	// token endpoint and the new access token is then accepted by the API.
	before := sess.Token()
	sess.mu.Lock()
	sess.tokenExpired.Store(true)
	sess.mu.Unlock()
	if err := sess.EnsureToken(ctx); err != nil {
		t.Fatalf("ensureToken: %v", err)
	}
	if after := sess.Token(); after == "" || after == before {
		t.Fatalf("access token was not refreshed")
	}
	if _, err := sess.Sync(ctx); err != nil {
		t.Fatalf("sync after token refresh: %v", err)
	}
}

// profileName reads the account's display name from GET /api/accounts/profile.
// Vaultwarden 1.37+ answers lower-case keys and 1.30.5 PascalCase; Go's JSON
// decoding matches field names case-insensitively.
func profileName(t *testing.T, ctx context.Context, sess *Session) string {
	t.Helper()
	var out struct {
		Name string `json:"name"`
	}
	if err := sess.API.do(ctx, http.MethodGet, sess.API.ep.API+"/accounts/profile", nil, nil, &out); err != nil {
		t.Fatalf("get profile: %v", err)
	}
	return out.Name
}

// TestRemoteSyncProfileTwoFactor runs on the CI matrix's Vaultwarden 1.38.0
// and 1.30.5 containers. A freshly registered account has two-step login
// off: newer servers report profile.twoFactorEnabled=false; older servers
// omit the field, which must stay nil (unknown) and never turn into a
// warning or a pass. The offline snapshot keeps the same three-state value.
func TestRemoteSyncProfileTwoFactor(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if v.Security.SyncedAt.IsZero() {
		t.Fatal("Sync left Security.SyncedAt zero")
	}
	switch {
	case v.Security.TwoFactorEnabled == nil:
		t.Logf("server %s omitted profile.twoFactorEnabled; recorded as unknown", server)
	case *v.Security.TwoFactorEnabled:
		t.Fatal("fresh account without two-step login reported profile.twoFactorEnabled=true")
	default:
		t.Logf("server %s reported profile.twoFactorEnabled=false", server)
	}

	snap := sess.Snapshot()
	if !sameBoolPtr(snap.TwoFactorEnabled, v.Security.TwoFactorEnabled) {
		t.Fatalf("snapshot flag = %v, want %v", snap.TwoFactorEnabled, v.Security.TwoFactorEnabled)
	}
	v2, err := sess.DecodeSnapshot(snap)
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if !sameBoolPtr(v2.Security.TwoFactorEnabled, v.Security.TwoFactorEnabled) {
		t.Fatalf("decoded flag = %v, want %v", v2.Security.TwoFactorEnabled, v.Security.TwoFactorEnabled)
	}
}

// TestRemoteImport drives ImportVault against a real server: it creates the
// missing folders and uploads the ciphers in batches, including one with an
// attachment. Everything it creates is removed again.
func TestRemoteImport(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	before, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync before import: %v", err)
	}
	prefix := "Vanguard E2E Import " + crypto.RandomID()
	sub := prefix + "/Sub"
	items := []ImportItemEntry{
		{
			Cipher:     vault.Cipher{Type: vault.TypeLogin, Name: prefix + " Login", Login: &vault.Login{Username: "imp", Password: "one"}},
			FolderPath: sub,
		},
		{
			Cipher:     vault.Cipher{Type: vault.TypeNote, Name: prefix + " Note", Notes: "note"},
			FolderPath: prefix,
		},
		{
			Cipher:      vault.Cipher{Type: vault.TypeNote, Name: prefix + " With File", Notes: "attached"},
			Attachments: []ImportAttachmentEntry{{FileName: "imported.txt", Data: []byte("imported bytes")}},
		},
	}
	done, err := sess.ImportVault(ctx, before.Folders, []string{prefix, sub}, items, 1, nil)
	if err != nil {
		t.Fatalf("importVault: %v", err)
	}
	if done != 3 {
		t.Fatalf("imported %d items, want 3", done)
	}

	after, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after import: %v", err)
	}
	defer func() {
		var ids []string
		for _, c := range after.Ciphers {
			if strings.HasPrefix(c.Name, prefix) && before.ByID(c.ID).ID == "" {
				ids = append(ids, c.ID)
			}
		}
		if err := sess.DeleteCiphers(context.Background(), ids); err != nil {
			t.Logf("cleanup ciphers: %v", err)
		}
		for _, f := range after.Folders {
			if strings.HasPrefix(f.Name, prefix) {
				if err := sess.DeleteFolder(context.Background(), f.ID); err != nil {
					t.Logf("cleanup folder %q: %v", f.Name, err)
				}
			}
		}
	}()

	byName := map[string]vault.Cipher{}
	for _, c := range after.Ciphers {
		byName[c.Name] = c
	}
	if len(byName) == 0 {
		t.Fatal("no ciphers after import")
	}
	login, ok := byName[prefix+" Login"]
	if !ok || login.Login == nil || login.Login.Password != "one" {
		t.Fatalf("imported login = %+v (ok=%v)", login.Login, ok)
	}
	if got, ok := after.FolderByID(login.FolderID); !ok || got.Name != sub {
		t.Fatalf("imported login folder = %+v (ok=%v), want %q", got, ok, sub)
	}
	withFile, ok := byName[prefix+" With File"]
	if !ok || len(withFile.Attachments) != 1 || withFile.Attachments[0].FileName != "imported.txt" {
		t.Fatalf("imported cipher with attachment = %+v (ok=%v attachments=%+v)", withFile, ok, withFile.Attachments)
	}

	// ImportCiphersBatch is the single-batch form: the folder it points at
	// is looked up in the session's snapshot, which the sync above filled.
	importFolder, ok := after.Folders[0], false
	for _, f := range after.Folders {
		if f.Name == prefix {
			importFolder, ok = f, true
		}
	}
	if !ok {
		t.Fatalf("folder %q missing after import", prefix)
	}
	batchName := prefix + " Batched"
	if err := sess.ImportCiphersBatch(ctx, []vault.Cipher{{
		Type: vault.TypeNote, Name: batchName, Notes: "batched", FolderID: importFolder.ID,
	}}); err != nil {
		t.Fatalf("importCiphersBatch: %v", err)
	}
	reloaded, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after batch import: %v", err)
	}
	var batched *vault.Cipher
	for i := range reloaded.Ciphers {
		if reloaded.Ciphers[i].Name == batchName {
			batched = &reloaded.Ciphers[i]
		}
	}
	if batched == nil {
		t.Fatal("batch-imported cipher did not arrive")
	}
	if batched.FolderID != importFolder.ID {
		t.Fatalf("batch-imported cipher folder = %q, want %q", batched.FolderID, importFolder.ID)
	}
	if err := sess.DeleteCipher(ctx, batched.ID); err != nil {
		t.Fatalf("delete batch-imported cipher: %v", err)
	}
	note, ok := byName[prefix+" Note"]
	if !ok || note.Notes != "note" {
		t.Fatalf("imported note = %+v (ok=%v)", note, ok)
	}
}

// TestRemoteTwoFactor drives the two-step sign-in against a real server:
// turn the authenticator provider on with a TOTP code, see the password
// grant answer the challenge, then finish the sign-in with the code for the
// next time step (the server refuses a step it already accepted). It uses an
// account of its own, so it runs even when VANGUARD_E2E_EMAIL names one.
func TestRemoteTwoFactor(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	email := "vanguard-e2e-2fa-" + crypto.RandomID() + "@example.com"
	sess, err := RegisterAccount(ctx, server, "Vanguard E2E 2FA", email, e2ePassword, "vanguard e2e")
	if err != nil {
		t.Fatalf("registerAccount: %v", err)
	}

	key, err := enableAuthenticator(ctx, sess, email, e2ePassword)
	if err != nil {
		t.Fatalf("enableAuthenticator: %v", err)
	}

	// The password grant now answers the challenge instead of a session.
	_, err = OpenSession(ctx, server, email, e2ePassword)
	ch, ok := IsTwoFactorChallenge(err)
	if !ok {
		t.Fatalf("password sign-in error = %v, want a two-factor challenge", err)
	}
	found := false
	for _, p := range ch.Providers {
		if p == TwoFactorAuthenticator {
			found = true
		}
	}
	if !found {
		t.Fatalf("challenge providers = %v, want the authenticator provider", ch.Providers)
	}

	// Finish the sign-in with the code for a time step the enable did not
	// use, so the server's replay guard accepts it.
	cfg, err := crypto.ParseTOTP(key)
	if err != nil {
		t.Fatalf("parse TOTP key %q: %v", key, err)
	}
	code := cfg.CodeAt(time.Now().Add(30 * time.Second))
	deviceID := crypto.RandomID()
	sess2, err := OpenSessionWithTwoFactor(ctx, server, email, e2ePassword, deviceID, TransportOptions{}, TwoFactorCredentials{
		Provider: TwoFactorAuthenticator, Code: code, Remember: true,
	})
	if err != nil {
		t.Fatalf("openSessionWithTwoFactor: %v", err)
	}
	if _, err := sess2.Sync(ctx); err != nil {
		t.Fatalf("sync after 2FA sign-in: %v", err)
	}

	// Remember this device returns a trusted-device token on both server
	// versions; presenting it on the same device skips the TOTP challenge.
	sealed, err := sess2.SealTwoFactorToken()
	if err != nil {
		t.Fatalf("seal trusted-device token: %v", err)
	}
	if sealed == "" {
		t.Fatal("server did not issue a trusted-device token after Remember this device")
	}
	sess3, err := OpenSessionWithTransportAndDeviceTrust(ctx, server, email, e2ePassword, deviceID, TransportOptions{}, DeviceTrust{
		EncryptedToken:   sealed,
		EncryptedUserKey: sess2.EncryptedUserKey,
	})
	if err != nil {
		t.Fatalf("trusted-device sign-in: %v", err)
	}
	if _, err := sess3.Sync(ctx); err != nil {
		t.Fatalf("sync after trusted-device sign-in: %v", err)
	}
	if _, err := OpenSessionWithTwoFactor(ctx, server, email, e2ePassword, deviceID, TransportOptions{}, TwoFactorCredentials{
		Provider: "4", Code: "123456",
	}); err == nil || !strings.Contains(strings.ToLower(ErrorMessage(err)), "not supported") {
		t.Fatalf("unsupported provider error = %v", err)
	}

	// The email-code request is answered by the server itself: a container
	// with no SMTP transport cannot have email 2FA on, so the endpoint
	// accepts the address and master password hash and then refuses with its
	// own "Email 2FA is disabled"; anything else (a validation error, a
	// 404) would mean the request shape is wrong.
	err = SendEmailTwoFactorCode(ctx, server, email, e2ePassword, "vanguard-e2e-2fa-email", TransportOptions{})
	if err == nil {
		t.Fatal("sendEmailTwoFactorCode succeeded without SMTP configured")
	}
	if !strings.Contains(strings.ToLower(ErrorMessage(err)), "email 2fa is disabled") {
		t.Fatalf("sendEmailTwoFactorCode error = %v, want the server's email-2FA-disabled refusal", err)
	}
}

// enableAuthenticator turns the authenticator provider on for the session's
// account. GET /api/two-factor/get-authenticator answers with the account's
// secret (or a fresh one) and, on current servers, the user-verification
// token that POST /api/two-factor/authenticator wants; older servers
// (1.30.5) want the master password hash instead, so both are sent.
func enableAuthenticator(ctx context.Context, sess *Session, email, password string) (key string, err error) {
	mk, err := crypto.DeriveMasterKey(password, email, sess.KDF)
	if err != nil {
		return "", err
	}
	hash := crypto.MasterPasswordHash(mk, password)

	var secret struct {
		Key           string `json:"key"` // 1.30.5 answers Key at the top level
		Authenticator struct {
			Key string `json:"key"`
		} `json:"authenticator"`
		UserVerificationToken string `json:"userVerificationToken"`
	}
	if err := sess.API.do(ctx, http.MethodPost, sess.API.ep.API+"/two-factor/get-authenticator",
		map[string]any{"masterPasswordHash": hash}, nil, &secret); err != nil {
		return "", err
	}
	key = secret.Authenticator.Key
	if key == "" {
		key = secret.Key
	}

	cfg, err := crypto.ParseTOTP(key)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"key":                key,
		"token":              cfg.CodeAt(time.Now()),
		"masterPasswordHash": hash,
	}
	if secret.UserVerificationToken != "" {
		body["userVerificationToken"] = secret.UserVerificationToken
	}
	if err := sess.API.do(ctx, http.MethodPost, sess.API.ep.API+"/two-factor/authenticator", body, nil, nil); err != nil {
		return "", err
	}
	return key, nil
}
