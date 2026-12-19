package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/portability"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPortabilityEntryPointsAndEmptyVault(t *testing.T) {
	a := openVault()
	a.vault.Set(vault.Vault{})

	tt := ui.NewTester(a.view, 1080, 960)
	defer tt.Close()
	tt.Frame()

	// Empty vault guidance should show both New item and Import button.
	if !tt.HasText("Your vault is empty") || !tt.HasText("Import from another tool…") {
		t.Fatalf("empty vault guidance missing: %q", tt.Texts())
	}

	// User menu should show Import Data… and Export Vault….
	a.userMenuOpen.Set(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Import Data…") || !tt.HasText("Export Vault…") {
		t.Fatalf("user menu missing import/export: %q", tt.Texts())
	}
	a.userMenuOpen.Set(false)
	tt.Frame()

	// Verify main view & empty state have zero untracked reads or static effects.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in main view: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects in main view: %v", se)
	}

	// Preferences Account tab should show Vault Data section.
	a.prefsTab.Set(prefsAccount)
	pt := ui.NewTester(a.prefsView, 720, 520)
	defer pt.Close()
	pt.Frame()
	if !pt.HasText("VAULT DATA") || !pt.HasText("Import data") || !pt.HasText("Export vault") {
		t.Fatalf("account prefs missing vault data section: %q", pt.Texts())
	}
}

func TestExportAndImportEndToEndEncryptedJSON(t *testing.T) {
	dir := t.TempDir()
	exportPath := filepath.Join(dir, "backup.json")

	a := openVault()
	a.account.MasterPassword = "master-password-123"
	a.exportKDFOverride = crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 1, Memory: 8, Parallelism: 1}
	a.saveFileDialogFn = func(mygo.SaveDialogOptions) (string, error) {
		return exportPath, nil
	}

	tt := ui.NewTester(a.view, 1080, 960)
	defer tt.Close()
	tt.Frame()

	// Open Export dialog and verify default Argon2id encrypted JSON UI.
	a.openExportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Export Vault") || !tt.HasText("Recommended · Argon2id") {
		t.Fatalf("export dialog missing default encrypted state: %q", tt.Texts())
	}

	// Switch to Plain JSON and CSV and back to Encrypted JSON.
	if err := tt.Click("Plain JSON"); err != nil {
		t.Fatalf("click Plain JSON: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Unencrypted · Handle with care") {
		t.Fatalf("plain json badge missing: %q", tt.Texts())
	}
	if err := tt.Click("CSV"); err != nil {
		t.Fatalf("click CSV: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Unencrypted · Logins & notes only") {
		t.Fatalf("csv badge missing: %q", tt.Texts())
	}
	if err := tt.Click("Encrypted JSON"); err != nil {
		t.Fatalf("click Encrypted JSON: %v", err)
	}
	tt.Frame()

	// Execute export with wrong master password first, then right password.
	errCh := make(chan string, 1)
	a.performExport(portability.FormatBitwardenEncryptedJSON, "backup-secret-pw", "wrong-master", func(errMsg string) {
		errCh <- errMsg
	})
	waitFrame(t, tt, func() bool { return !a.exportBusy.Peek() })
	if msg := <-errCh; msg == "" {
		t.Fatal("expected error for wrong master password")
	}

	a.performExport(portability.FormatBitwardenEncryptedJSON, "backup-secret-pw", "master-password-123", func(errMsg string) {
		errCh <- errMsg
	})
	waitFrame(t, tt, func() bool { return !a.exportBusy.Peek() && !a.exportOpen.Peek() })
	if msg := <-errCh; msg != "" {
		t.Fatalf("unexpected export error: %q", msg)
	}

	info, err := os.Stat(exportPath)
	if err != nil {
		t.Fatalf("export file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("export file perm = %o, want 0600", info.Mode().Perm())
	}

	// Clear the vault and import the encrypted backup back through the Import dialog.
	origCount := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeAll})
	a.vault.Set(vault.Vault{})
	a.openFileDialogFn = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{exportPath}, nil
	}

	a.openImportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Import Data") || !tt.HasText("Choose File…") {
		t.Fatalf("import dialog missing initial state: %q", tt.Texts())
	}

	// Pick the encrypted file -> should prompt for file password.
	if err := tt.Click("Choose File…"); err != nil {
		t.Fatalf("click Choose File: %v", err)
	}
	waitFrame(t, tt, func() bool {
		return tt.HasText("Password-protected Bitwarden export detected")
	})

	// Enter the wrong password first (submit via Enter so focus stays on input), then the right one.
	tt.Type("wrong-pw")
	tt.Key(0, ui.KeyEnter)
	waitFrame(t, tt, func() bool {
		return tt.HasText("Incorrect file password. Please try again.")
	})

	// Replace with correct password and click Decrypt & Preview.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("backup-secret-pw")
	if err := tt.Click("Decrypt & Preview"); err != nil {
		t.Fatalf("click Decrypt & Preview: %v", err)
	}
	waitFrame(t, tt, func() bool {
		return tt.HasText("IMPORT PREVIEW")
	})

	// Commit import via primary CTA button.
	if err := tt.Click("Import Data"); err != nil {
		t.Fatalf("click Import Data submit: %v", err)
	}
	waitFrame(t, tt, func() bool {
		return !a.importOpen.Peek()
	})

	restoredCount := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeAll})
	if restoredCount != origCount {
		t.Fatalf("restored active items = %d, want %d", restoredCount, origCount)
	}

	// Re-importing the exact same file should detect all items as duplicates.
	a.openImportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Choose File…"); err != nil {
		t.Fatalf("click Choose File (reimport): %v", err)
	}
	waitFrame(t, tt, func() bool {
		return tt.HasText("Password-protected Bitwarden export detected")
	})
	tt.Type("backup-secret-pw")
	if err := tt.Click("Decrypt & Preview"); err != nil {
		t.Fatalf("click Decrypt & Preview (reimport): %v", err)
	}
	waitFrame(t, tt, func() bool {
		return tt.HasText("All items already exist")
	})

	// Locking the vault must immediately dismiss open portability dialogs.
	a.lock()
	tt.Frame()
	if a.importOpen.Peek() || a.exportOpen.Peek() {
		t.Fatal("lock() did not close portability dialogs")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

func TestPortabilityZhHansLocalization(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	a.openExportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("导出保险库") || !tt.HasText("推荐 · Argon2id 加密") {
		t.Fatalf("zh-Hans export dialog missing texts: %q", tt.Texts())
	}

	a.openImportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("导入数据") || !tt.HasText("选择文件…") {
		t.Fatalf("zh-Hans import dialog missing texts: %q", tt.Texts())
	}
	tt.SetLocale("en")
}

func TestCipherAttachmentsDetailEditorAndZIPRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "recovery-codes.txt")
	if err := os.WriteFile(srcFile, []byte("code-alpha\ncode-beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	downloadedPath := filepath.Join(dir, "downloaded.txt")
	zipPath := filepath.Join(dir, "vault-backup.zip")

	a := openVault()
	a.account.MasterPassword = "master-password-123"
	a.selected.Set("1")

	tt := ui.NewTester(a.view, 1080, 960)
	defer tt.Close()
	tt.Frame()

	// 1. Attach file directly to item "1" via attachFileToCipher.
	a.openFileDialogFn = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{srcFile}, nil
	}
	a.attachFileToCipher(a.vault.Peek().ByID("1"))
	waitFrame(t, tt, func() bool {
		return tt.HasText("recovery-codes.txt") && tt.HasText("Attachments")
	})

	// 2. Download attachment from detail row and verify exact bytes + 0600 perms.
	a.saveFileDialogFn = func(mygo.SaveDialogOptions) (string, error) {
		return downloadedPath, nil
	}
	if err := tt.Click("Download recovery-codes.txt"); err != nil {
		t.Fatalf("click Download attachment: %v", err)
	}
	waitFrame(t, tt, func() bool {
		_, err := os.Stat(downloadedPath)
		return err == nil
	})
	gotBytes, err := os.ReadFile(downloadedPath)
	if err != nil || string(gotBytes) != "code-alpha\ncode-beta\n" {
		t.Fatalf("downloaded bytes = %q, err = %v", gotBytes, err)
	}

	// 3. Export entire vault as ZIP (with attachment).
	a.saveFileDialogFn = func(mygo.SaveDialogOptions) (string, error) {
		return zipPath, nil
	}
	a.openExportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("ZIP"); err != nil {
		t.Fatalf("click ZIP format: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Unencrypted · With attachments") {
		t.Fatalf("ZIP badge missing: %q", tt.Texts())
	}

	errCh := make(chan string, 1)
	a.performExport(portability.FormatBitwardenZIP, "", "master-password-123", func(msg string) {
		errCh <- msg
	})
	waitFrame(t, tt, func() bool { return !a.exportBusy.Peek() && !a.exportOpen.Peek() })
	if msg := <-errCh; msg != "" {
		t.Fatalf("ZIP export error: %q", msg)
	}

	// 4. Clear vault and local attachments, then import the ZIP back!
	a.vault.Set(vault.Vault{})
	a.clearLocalAttachments()
	a.openFileDialogFn = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{zipPath}, nil
	}

	a.openImportDialog()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Choose File…"); err != nil {
		t.Fatalf("click Choose File for ZIP: %v", err)
	}
	waitFrame(t, tt, func() bool {
		return tt.HasText("IMPORT PREVIEW") && tt.HasText("1 attachments")
	})
	if err := tt.Click("Import Data"); err != nil {
		t.Fatalf("click Import Data for ZIP: %v", err)
	}
	waitFrame(t, tt, func() bool { return !a.importOpen.Peek() })

	// Find restored cipher with attachment and verify its bytes survived ZIP round-trip.
	var foundAtt *vault.Attachment
	var foundCipherID string
	for _, c := range a.vault.Peek().Ciphers {
		if len(c.Attachments) > 0 {
			att := c.Attachments[0]
			foundAtt = &att
			foundCipherID = c.ID
			break
		}
	}
	if foundAtt == nil || foundAtt.FileName != "recovery-codes.txt" {
		t.Fatalf("restored attachment not found after ZIP import")
	}
	restoredData, ok := a.getLocalAttachment(foundCipherID, foundAtt.ID)
	if !ok || string(restoredData) != "code-alpha\ncode-beta\n" {
		t.Fatalf("restored attachment data = %q (ok=%v)", restoredData, ok)
	}

	// 5. Verify editor displays the attachment section cleanly.
	a.editCipher(a.vault.Peek().ByID(foundCipherID))
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("+ Attach file…") || !tt.HasText("recovery-codes.txt") {
		t.Fatalf("editor missing attachments section: %q", tt.Texts())
	}
	a.editing.Set(nil)
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}
