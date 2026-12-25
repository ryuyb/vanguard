package bitwarden

import (
	"context"
	"errors"
	"testing"

	"vanguard/internal/vault"
)

// TestRemoteArchiveRoundTrip verifies archiving against both Vaultwarden
// 1.38.0 (API 2026.6.0, native archive support) and Vaultwarden 1.30.5
// (API 2023.9.1, archive unsupported -> clean ErrServerUnsupportedArchive).
func TestRemoteArchiveRoundTrip(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	sess, password := e2eAccount(t, server)
	sess.API.ensureAPIVersion(ctx)
	t.Logf("server=%s version=%q supportsArchive=%v", server, sess.API.currentServerVersion(), sess.SupportsArchive())

	c1, err := sess.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeLogin,
		Name:  "Vanguard E2E Archive 1",
		Notes: "archive note 1",
		Login: &vault.Login{Username: "arch1@example.com", Password: "secret-1"},
	})
	if err != nil {
		t.Fatalf("CreateCipher(1): %v", err)
	}
	defer func() { _ = sess.DeleteCipher(ctx, c1.ID) }()

	c2, err := sess.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeNote,
		Name:  "Vanguard E2E Archive 2",
		Notes: "archive note 2",
	})
	if err != nil {
		t.Fatalf("CreateCipher(2): %v", err)
	}
	defer func() { _ = sess.DeleteCipher(ctx, c2.ID) }()

	if !sess.SupportsArchive() {
		// Older server (Vaultwarden 1.30.5): archive calls must cleanly return
		// ErrServerUnsupportedArchive without mutating or losing the cipher.
		if _, err := sess.ArchiveCipher(ctx, c1.ID, true); !errors.Is(err, ErrServerUnsupportedArchive) {
			t.Fatalf("ArchiveCipher on legacy server err = %v, want ErrServerUnsupportedArchive", err)
		}
		if _, err := sess.ArchiveCiphers(ctx, []string{c1.ID, c2.ID}, true); !errors.Is(err, ErrServerUnsupportedArchive) {
			t.Fatalf("ArchiveCiphers on legacy server err = %v, want ErrServerUnsupportedArchive", err)
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			t.Fatalf("Sync on legacy server: %v", err)
		}
		if got := v.ByID(c1.ID); got.ID == "" || got.Archived() || got.Notes != "archive note 1" {
			t.Fatalf("legacy cipher altered = %+v", got)
		}
		return
	}

	// Modern server (Vaultwarden 1.38.0): single archive, sync, offline snapshot,
	// edit while archived, cross-client sync & unarchive, bulk archive/unarchive,
	// archive+trash+restore state preservation, and writable org cipher archive.
	archived1, err := sess.ArchiveCipher(ctx, c1.ID, true)
	if err != nil {
		t.Fatalf("ArchiveCipher(true): %v", err)
	}
	if !archived1.Archived() {
		t.Fatalf("ArchiveCipher(true) did not set ArchivedAt: %+v", archived1)
	}

	// Sync and offline snapshot decode both preserve ArchivedAt.
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after archive: %v", err)
	}
	if !v.ByID(c1.ID).Archived() {
		t.Fatal("Sync did not return c1 as archived")
	}
	offline, err := sess.DecodeSnapshot(sess.Snapshot())
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if !offline.ByID(c1.ID).Archived() {
		t.Fatal("offline snapshot lost ArchivedAt")
	}

	// Editing an archived cipher keeps its archived state.
	editedReq := v.ByID(c1.ID)
	editedReq.Notes = "archive note 1 edited"
	edited, err := sess.UpdateCipher(ctx, editedReq)
	if err != nil {
		t.Fatalf("UpdateCipher while archived: %v", err)
	}
	if !edited.Archived() || edited.Notes != "archive note 1 edited" {
		t.Fatalf("UpdateCipher while archived = %+v", edited)
	}

	// Second independent client session (restored from persisted metadata +
	// sealed tokens so we stay under Vaultwarden's 10-login/min rate limit in CI)
	// syncs, observes the archived state, and unarchives it; client1 syncs it.
	client2 := RestoreSession(RestoreParams{
		Server:              server,
		DeviceID:            "e2e-archive-client2",
		Endpoints:           sess.Endpoints(),
		Email:               sess.Email,
		UserID:              sess.UserID,
		Name:                sess.Name,
		KDF:                 sess.KDF,
		EncryptedUserKey:    sess.EncryptedUserKey,
		EncryptedPrivateKey: sess.EncryptedPrivateKey,
		EncryptedTokens:     sess.SealedTokens(),
	})
	if err := client2.UnlockWith(password); err != nil {
		t.Fatalf("client2 UnlockWith: %v", err)
	}
	v2, err := client2.Sync(ctx)
	if err != nil {
		t.Fatalf("client2 Sync: %v", err)
	}
	if !v2.ByID(c1.ID).Archived() {
		t.Fatal("client2 did not observe archived cipher")
	}
	unarchived1, err := client2.ArchiveCipher(ctx, c1.ID, false)
	if err != nil {
		t.Fatalf("client2 ArchiveCipher(false): %v", err)
	}
	if unarchived1.Archived() {
		t.Fatal("client2 ArchiveCipher(false) left ArchivedAt set")
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("client1 Sync after client2 unarchive: %v", err)
	}
	if v.ByID(c1.ID).Archived() {
		t.Fatal("client1 still sees c1 archived after client2 unarchived it")
	}

	// Bulk archive and unarchive.
	bulkArchived, err := sess.ArchiveCiphers(ctx, []string{c1.ID, c2.ID}, true)
	if err != nil {
		t.Fatalf("ArchiveCiphers(true): %v", err)
	}
	if len(bulkArchived) != 2 {
		t.Fatalf("ArchiveCiphers(true) len = %d, want 2", len(bulkArchived))
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after bulk archive: %v", err)
	}
	if !v.ByID(c1.ID).Archived() || !v.ByID(c2.ID).Archived() {
		t.Fatalf("bulk archive did not persist: c1=%v c2=%v", v.ByID(c1.ID).Archived(), v.ByID(c2.ID).Archived())
	}

	// Trash an archived cipher -> restore -> archived state stays intact.
	if err := sess.TrashCipher(ctx, c1.ID, true); err != nil {
		t.Fatalf("TrashCipher(true) while archived: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after trash: %v", err)
	}
	if !v.ByID(c1.ID).Deleted() {
		t.Fatal("c1 not in trash")
	}
	if err := sess.TrashCipher(ctx, c1.ID, false); err != nil {
		t.Fatalf("TrashCipher(false) restore: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after restore: %v", err)
	}
	if v.ByID(c1.ID).Deleted() || !v.ByID(c1.ID).Archived() {
		t.Fatalf("restored c1 state = deleted:%v archived:%v, want false/true", v.ByID(c1.ID).Deleted(), v.ByID(c1.ID).Archived())
	}

	// Bulk unarchive restores both to active vault.
	if _, err := sess.ArchiveCiphers(ctx, []string{c1.ID, c2.ID}, false); err != nil {
		t.Fatalf("ArchiveCiphers(false): %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after bulk unarchive: %v", err)
	}
	if v.ByID(c1.ID).Archived() || v.ByID(c2.ID).Archived() {
		t.Fatalf("bulk unarchive left items archived: c1=%v c2=%v", v.ByID(c1.ID).Archived(), v.ByID(c2.ID).Archived())
	}

	// Writable org cipher archive round-trip.
	org := createOrgForTest(t, ctx, sess, password)
	defer func() { _ = deleteOrgForTest(ctx, sess, password, org.ID) }()
	col, err := sess.CreateCollection(ctx, org.ID, "Vanguard E2E Archive Col")
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	defer func() { _ = sess.DeleteCollection(ctx, org.ID, col.ID) }()
	orgCipher, err := sess.CreateCipher(ctx, vault.Cipher{
		Type:           vault.TypeNote,
		Name:           "Vanguard E2E Org Archive",
		OrganizationID: org.ID,
		CollectionIDs:  []string{col.ID},
	})
	if err != nil {
		t.Fatalf("CreateCipher(org): %v", err)
	}
	defer func() { _ = sess.DeleteCipher(ctx, orgCipher.ID) }()

	archOrg, err := sess.ArchiveCipher(ctx, orgCipher.ID, true)
	if err != nil {
		t.Fatalf("ArchiveCipher(org, true): %v", err)
	}
	if !archOrg.Archived() {
		t.Fatal("org cipher was not archived")
	}
	unarchOrg, err := sess.ArchiveCipher(ctx, orgCipher.ID, false)
	if err != nil {
		t.Fatalf("ArchiveCipher(org, false): %v", err)
	}
	if unarchOrg.Archived() {
		t.Fatal("org cipher was not unarchived")
	}
}
