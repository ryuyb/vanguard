package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vanguard/internal/vault"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSendWorkspaceAndFlows(t *testing.T) {
	a := openVault()
	var toasts []string
	a.toastFn = func(title, desc, kind string) {
		toasts = append(toasts, title+":"+desc)
	}

	tt := ui.NewTester(a.view, 1080, 680)

	// Switch to Send from the pinned sidebar entry.
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("click Send in rail: %v", err)
	}
	if got := a.scope.Peek(); got != vault.ScopeSend {
		t.Fatalf("scope = %q, want send", got)
	}
	if !tt.HasText("New Send") {
		t.Fatalf("top bar CTA did not switch to New Send: %q", tt.Texts())
	}
	if !tt.HasText("Share text and files securely") {
		t.Fatalf("empty Send detail state missing: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on empty Send view: %v", u)
	}

	// Create a Text Send via saveSend (local mode) and verify detail view renders.
	max5 := 5
	exp := time.Now().UTC().Add(18 * time.Hour)
	del := time.Now().UTC().Add(7 * 24 * time.Hour)
	a.saveSend(vault.Send{
		Type:           vault.SendTypeText,
		Name:           "Staging DB Credentials",
		Notes:          "Shared with contractor",
		MaxAccessCount: &max5,
		ExpirationDate: &exp,
		DeletionDate:   del,
		HideEmail:      true,
		Text: &vault.SendText{
			Text:   "HOST=db.staging.internal",
			Hidden: true,
		},
	}, false, "", nil, "pass123", true, nil)
	tt.Frame()

	if len(a.vault.Peek().Sends) != 1 {
		t.Fatalf("expected 1 Send, got %d", len(a.vault.Peek().Sends))
	}
	textSend := a.vault.Peek().Sends[0]
	if !tt.HasText("Staging DB Credentials") || !tt.HasText("Copy Link") || !tt.HasText("Password protected") {
		t.Fatalf("text Send detail missing expected elements: %q", tt.Texts())
	}
	if !tt.HasText("Shared with contractor") {
		t.Fatalf("private notes missing: %q", tt.Texts())
	}

	// Create a File Send and test downloading it via mocked save dialog.
	filePayload := []byte("encrypted-send-file-bytes-12345")
	a.saveSend(vault.Send{
		Type:         vault.SendTypeFile,
		Name:         "Q4-Audit.pdf",
		DeletionDate: del,
	}, false, "Q4-Audit.pdf", filePayload, "", false, nil)
	tt.Frame()

	fileSend := a.chosenSend.Peek()
	if fileSend.Type != vault.SendTypeFile || fileSend.File == nil || fileSend.File.FileName != "Q4-Audit.pdf" {
		t.Fatalf("expected chosen file Send, got %+v", fileSend)
	}
	if !tt.HasText("Q4-Audit.pdf") || !tt.HasText("Download") {
		t.Fatalf("file Send detail missing expected elements: %q", tt.Texts())
	}

	outPath := filepath.Join(t.TempDir(), "Q4-Audit.pdf")
	a.saveFileDialogFn = func(mygo.SaveDialogOptions) (string, error) {
		return outPath, nil
	}
	a.downloadSendFile(fileSend)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if _, err := os.Stat(outPath); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("downloaded file not written: %v", err)
	}
	if !bytes.Equal(gotBytes, filePayload) {
		t.Fatalf("downloaded bytes = %q, want %q", gotBytes, filePayload)
	}

	// Disable and re-enable textSend, then remove its password.
	a.showSend(textSend)
	tt.Frame()
	a.toggleSendDisabled(textSend)
	tt.Frame()
	if !a.chosenSend.Peek().Disabled {
		t.Fatal("expected textSend to be disabled")
	}
	if !tt.HasText("Enable Send") {
		t.Fatalf("disabled banner missing Enable Send: %q", tt.Texts())
	}
	a.toggleSendDisabled(a.chosenSend.Peek())
	tt.Frame()
	if a.chosenSend.Peek().Disabled {
		t.Fatal("expected textSend to be re-enabled")
	}
	a.removeSendPassword(a.chosenSend.Peek())
	tt.Frame()
	if a.chosenSend.Peek().HasPassword {
		t.Fatal("expected HasPassword=false after removal")
	}

	// Filter by type (File only) and by query.
	a.sendTypeFilter.Set(vault.SendFilterFile)
	tt.Frame()
	if len(a.shownSends.Peek()) != 1 || a.shownSends.Peek()[0].ID != fileSend.ID {
		t.Fatalf("file filter mismatch: %+v", a.shownSends.Peek())
	}
	a.sendTypeFilter.Set(vault.SendFilterAll)
	a.sendQuery.Set("staging")
	tt.Frame()
	if len(a.shownSends.Peek()) != 1 || a.shownSends.Peek()[0].ID != textSend.ID {
		t.Fatalf("query filter mismatch: %+v", a.shownSends.Peek())
	}
	a.sendQuery.Set("")
	tt.Frame()

	// Open New Send modal and verify zero untracked signals.
	a.openNewSend()
	tt.Frame()
	if !tt.HasText("Create Send") {
		t.Fatalf("New Send modal did not render: %q", tt.Texts())
	}
	a.sendEditorReq.Set(nil)
	tt.Frame()

	// Global search finds Sends and jumps to them.
	a.scope.Set(vault.ScopeAll)
	tt.Frame()
	a.globalOpen.Set(true)
	a.globalQuery.Set("Q4-Audit")
	tt.Frame()
	if !tt.HasText("Sends") || !tt.HasText("Q4-Audit.pdf") {
		t.Fatalf("global search did not show Send results: %q", tt.Texts())
	}
	a.closeGlobal()
	tt.Frame()

	// Delete a Send.
	a.deleteSend(textSend)
	tt.Frame()
	if len(a.vault.Peek().Sends) != 1 {
		t.Fatalf("expected 1 Send after delete, got %d", len(a.vault.Peek().Sends))
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals detected: %v", u)
	}
}

func TestSendPreviewScreenshots(t *testing.T) {
	dir := os.Getenv("SEND_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set SEND_PREVIEW_DIR to render Send UI preview screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := openVault()
	max5 := 5
	max3 := 3
	exp := time.Now().UTC().Add(18 * time.Hour)
	del7 := time.Now().UTC().Add(7 * 24 * time.Hour)
	del6 := time.Now().UTC().Add(6 * 24 * time.Hour)
	del2 := time.Now().UTC().Add(2 * 24 * time.Hour)

	a.vault.Update(func(v vault.Vault) vault.Vault {
		v.Sends = []vault.Send{
			{
				ID: "s1", AccessID: "a8f9c2K1xP9m", URLKey: "7kL2mQ9xR4vN8pT1wZ6cB3",
				Type: vault.SendTypeText, Name: "Staging DB Credentials",
				Notes:       "Shared with frontend contractor for staging testing.",
				AccessCount: 2, MaxAccessCount: &max5,
				ExpirationDate: &exp, DeletionDate: del7, RevisionDate: time.Now().UTC(),
				HasPassword: true,
				Text:        &vault.SendText{Text: "HOST=db-staging.internal.acme.dev\nUSER=readonly_audit\nPASS=k9#Vm2!pQx8L@4nR", Hidden: true},
			},
			{
				ID: "s2", AccessID: "m4P8vQ2nR7kL", URLKey: "9wX5cB1zN6vM3kP8qR2tY7",
				Type: vault.SendTypeFile, Name: "Q4-Security-Audit.pdf",
				Notes:       "Email hidden — shared with legal review team.",
				AccessCount: 1, DeletionDate: del6, RevisionDate: time.Now().UTC().Add(-2 * time.Hour),
				HideEmail: true,
				File:      &vault.SendFile{ID: "f1", FileName: "Q4-Security-Audit.pdf", Size: 2516582, SizeName: "2.4 MB"},
			},
			{
				ID: "s3", AccessID: "x2K9pL4mN8vQ", URLKey: "3cB7nM2kP9qR5tY1wX8zL4",
				Type: vault.SendTypeText, Name: "Guest Wi-Fi Password",
				AccessCount: 7, DeletionDate: del7, RevisionDate: time.Now().UTC().Add(-24 * time.Hour),
				Disabled: true,
				Text:     &vault.SendText{Text: "Atelier-Winter-2026"},
			},
			{
				ID: "s4", AccessID: "q9R3tY7wX1zL", URLKey: "5vN8pT2wZ6cB4kL9mQ1xR3",
				Type: vault.SendTypeText, Name: "Onboarding API Token",
				AccessCount: 3, MaxAccessCount: &max3, DeletionDate: del2, RevisionDate: time.Now().UTC().Add(-48 * time.Hour),
				HasPassword: true,
				Text:        &vault.SendText{Text: "vg_live_98fa12bc", Hidden: true},
			},
		}
		return v
	})
	a.selectSendScope()
	a.selectedSend.Set("s1")
	renderLight(t, dir, "send-light.png", a.view, 1080, 680)

	a.selectedSend.Set("s2")
	renderDark(t, dir, "send-dark-file.png", a.view, 1080, 680)

	a.openNewSend()
	renderLight(t, dir, "send-new-modal.png", a.view, 1080, 680)
}
