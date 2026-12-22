package bitwarden

import (
	"bytes"
	"context"
	"testing"
	"time"

	"vanguard/internal/vault"
)

// TestRemoteSends exercises the full Bitwarden Send lifecycle against a real
// Vaultwarden container (both 1.37.5 and 1.30.5):
//   - Text Send create, sync, get, update, password protection (including
//     recipient access check with wrong & right password), disable/enable,
//     remove password, and delete.
//   - File Send upload (v2 direct or legacy fallback), sync, update metadata,
//     recipient file download & local decryption, password protection on file
//     download, and delete.
func TestRemoteSends(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	// 1. Text Send round-trip with password, maxAccessCount, expiration & notes.
	maxAccess := 3
	exp := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	del := time.Now().UTC().Add(7 * 24 * time.Hour).Truncate(time.Second)

	createdText, err := sess.CreateTextSend(ctx, vault.Send{
		Name:           "E2E Text Send",
		Notes:          "private sender notes",
		MaxAccessCount: &maxAccess,
		ExpirationDate: &exp,
		DeletionDate:   del,
		HideEmail:      true,
		Text: &vault.SendText{
			Text:   "super-secret-send-body",
			Hidden: true,
		},
	}, "open-sesame")
	if err != nil {
		t.Fatalf("CreateTextSend: %v", err)
	}
	defer func() {
		if createdText.ID != "" {
			_ = sess.DeleteSend(ctx, createdText.ID)
		}
	}()

	if createdText.ID == "" || createdText.AccessID == "" || createdText.URLKey == "" {
		t.Fatalf("missing IDs/URLKey on created text send: %+v", createdText)
	}
	if createdText.Name != "E2E Text Send" || createdText.Notes != "private sender notes" {
		t.Fatalf("text send metadata mismatch: %+v", createdText)
	}
	if createdText.Text == nil || createdText.Text.Text != "super-secret-send-body" || !createdText.Text.Hidden {
		t.Fatalf("text payload mismatch: %+v", createdText.Text)
	}
	if !createdText.HasPassword || !createdText.HideEmail {
		t.Fatalf("expected HasPassword=true, HideEmail=true: %+v", createdText)
	}
	if shareURL := createdText.ShareURL(sess.WebVaultURL()); shareURL == "" {
		t.Fatalf("empty ShareURL")
	}

	// Verify Sync and ListSends include the created Send.
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	synced := v.SendByID(createdText.ID)
	if synced.ID == "" || synced.Name != "E2E Text Send" || synced.Text == nil || synced.Text.Text != "super-secret-send-body" {
		t.Fatalf("synced send mismatch: %+v", synced)
	}
	listed, err := sess.ListSends(ctx)
	if err != nil {
		t.Fatalf("ListSends: %v", err)
	}
	foundInList := false
	for _, item := range listed {
		if item.ID == createdText.ID {
			foundInList = true
			break
		}
	}
	if !foundInList {
		t.Fatalf("created send %s missing from ListSends", createdText.ID)
	}

	// Recipient access check: wrong password must fail, right password succeeds
	// and increments AccessCount.
	if _, err := sess.AccessSend(ctx, createdText.AccessID, createdText.Key, "wrong-password"); err == nil {
		t.Fatal("expected AccessSend to reject wrong password")
	}
	accessed, err := sess.AccessSend(ctx, createdText.AccessID, createdText.Key, "open-sesame")
	if err != nil {
		t.Fatalf("AccessSend with right password: %v", err)
	}
	if accessed.Text == nil || accessed.Text.Text != "super-secret-send-body" {
		t.Fatalf("accessed send text = %+v", accessed.Text)
	}

	// GetSend reflects incremented AccessCount.
	fetched, err := sess.GetSend(ctx, createdText.ID)
	if err != nil {
		t.Fatalf("GetSend: %v", err)
	}
	if fetched.AccessCount < 1 {
		t.Fatalf("AccessCount = %d, want >= 1", fetched.AccessCount)
	}

	// UpdateSend (disable + rename + edit text, preserving existing password).
	fetched.Name = "E2E Text Send Renamed"
	fetched.Disabled = true
	fetched.Text.Text = "updated-secret-body"
	fetched.Text.Hidden = false
	updated, err := sess.UpdateSend(ctx, fetched, "")
	if err != nil {
		t.Fatalf("UpdateSend: %v", err)
	}
	if updated.Name != "E2E Text Send Renamed" || !updated.Disabled || !updated.HasPassword {
		t.Fatalf("updated send mismatch: %+v", updated)
	}
	if updated.Text == nil || updated.Text.Text != "updated-secret-body" || updated.Text.Hidden {
		t.Fatalf("updated text mismatch: %+v", updated.Text)
	}

	// RemoveSendPassword clears password protection.
	noPass, err := sess.RemoveSendPassword(ctx, updated.ID)
	if err != nil {
		t.Fatalf("RemoveSendPassword: %v", err)
	}
	if noPass.HasPassword {
		t.Fatalf("expected HasPassword=false after RemoveSendPassword")
	}

	// Re-enable and verify recipient can access without password.
	noPass.Disabled = false
	enabled, err := sess.UpdateSend(ctx, noPass, "")
	if err != nil {
		t.Fatalf("UpdateSend (re-enable): %v", err)
	}
	if enabled.Disabled {
		t.Fatalf("expected Disabled=false")
	}
	if _, err := sess.AccessSend(ctx, enabled.AccessID, enabled.Key, ""); err != nil {
		t.Fatalf("AccessSend without password after removal: %v", err)
	}

	// Delete text Send.
	if err := sess.DeleteSend(ctx, createdText.ID); err != nil {
		t.Fatalf("DeleteSend (text): %v", err)
	}
	createdText.ID = ""

	// 2. File Send round-trip (upload, sync, update metadata, download & decrypt, delete).
	payload := []byte("vanguard e2e encrypted file send content\x00\x01\x02\x03\xff")
	createdFile, err := sess.CreateFileSend(ctx, vault.Send{
		Name:         "E2E File Send",
		Notes:        "file send notes",
		DeletionDate: del,
		HideEmail:    false,
	}, "report.bin", payload, "")
	if err != nil {
		t.Fatalf("CreateFileSend: %v", err)
	}
	defer func() {
		if createdFile.ID != "" {
			_ = sess.DeleteSend(ctx, createdFile.ID)
		}
	}()

	if createdFile.Type != vault.SendTypeFile || createdFile.File == nil {
		t.Fatalf("expected file send, got: %+v", createdFile)
	}
	if createdFile.File.ID == "" || createdFile.File.FileName != "report.bin" {
		t.Fatalf("file send metadata = %+v", createdFile.File)
	}
	if createdFile.File.Size <= 0 {
		t.Fatalf("expected positive file size, got %d", createdFile.File.Size)
	}

	// Download & decrypt file content.
	downloaded, err := sess.DownloadSendFile(ctx, createdFile, "")
	if err != nil {
		t.Fatalf("DownloadSendFile: %v", err)
	}
	if !bytes.Equal(downloaded, payload) {
		t.Fatalf("downloaded file mismatch: got %d bytes, want %d bytes", len(downloaded), len(payload))
	}

	// Update file Send metadata (rename + set password) and download with password.
	createdFile.Name = "E2E File Send Renamed"
	updatedFile, err := sess.UpdateSend(ctx, createdFile, "file-pass")
	if err != nil {
		t.Fatalf("UpdateSend (file): %v", err)
	}
	if updatedFile.Name != "E2E File Send Renamed" || !updatedFile.HasPassword {
		t.Fatalf("updated file send mismatch: %+v", updatedFile)
	}
	if _, err := sess.DownloadSendFile(ctx, updatedFile, "bad-pass"); err == nil {
		t.Fatal("expected DownloadSendFile to fail with wrong password")
	}
	downloaded2, err := sess.DownloadSendFile(ctx, updatedFile, "file-pass")
	if err != nil {
		t.Fatalf("DownloadSendFile with password: %v", err)
	}
	if !bytes.Equal(downloaded2, payload) {
		t.Fatalf("downloaded2 file mismatch")
	}

	// Verify Sync sees the file Send and its encrypted offline snapshot round-trips.
	v2, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after file send: %v", err)
	}
	if s2 := v2.SendByID(updatedFile.ID); s2.ID == "" || s2.File == nil || s2.File.FileName != "report.bin" {
		t.Fatalf("synced file send mismatch: %+v", s2)
	}
	decodedSnap, err := sess.DecodeSnapshot(sess.Snapshot())
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if sSnap := decodedSnap.SendByID(updatedFile.ID); sSnap.ID == "" || sSnap.Name != "E2E File Send Renamed" {
		t.Fatalf("snapshot send mismatch: %+v", sSnap)
	}

	// Delete file Send and confirm it disappears from Sync.
	if err := sess.DeleteSend(ctx, updatedFile.ID); err != nil {
		t.Fatalf("DeleteSend (file): %v", err)
	}
	createdFile.ID = ""

	v3, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after delete: %v", err)
	}
	if v3.SendByID(updatedFile.ID).ID != "" {
		t.Fatalf("deleted send still present after sync")
	}
}
