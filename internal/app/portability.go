package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/portability"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// portabilityState holds Import / Export dialog and background task state.
type portabilityState struct {
	importOpen        *ui.Signal[bool]
	exportOpen        *ui.Signal[bool]
	exportBusy        *ui.Signal[bool]
	importBusy        *ui.Signal[bool]
	importProgress    *ui.Signal[bitwarden.ImportProgress]
	importCancel      context.CancelFunc
	exportKDFOverride crypto.KDFParams
	openFileDialogFn  func(mygo.OpenDialogOptions) ([]string, error)
	saveFileDialogFn  func(mygo.SaveDialogOptions) (string, error)
}

func (s *portabilityState) init() {
	s.importOpen = ui.NewSignal(false)
	s.exportOpen = ui.NewSignal(false)
	s.exportBusy = ui.NewSignal(false)
	s.importBusy = ui.NewSignal(false)
	s.importProgress = ui.NewSignal(bitwarden.ImportProgress{})
}

func (a *app) canUsePortability() bool {
	return a.screen.Peek() == screenVault && a.hasAnyUnlockedAccountPeek()
}

// openImportDialog brings up the Import Data dialog on the main window.
func (a *app) openImportDialog() {
	if !a.canUsePortability() {
		return
	}
	a.userMenuOpen.Set(false)
	a.exportOpen.Set(false)
	if a.win != nil {
		a.show()
	}
	a.importOpen.Set(true)
}

// openExportDialog brings up the Export Vault dialog on the main window.
func (a *app) openExportDialog() {
	if !a.canUsePortability() {
		return
	}
	a.userMenuOpen.Set(false)
	a.importOpen.Set(false)
	if a.win != nil {
		a.show()
	}
	a.exportOpen.Set(true)
}

// closePortabilityDialogs dismisses import/export dialogs and cancels any
// in-flight background import (called on lock, sign out, and vault reset).
func (a *app) closePortabilityDialogs() {
	if a.importCancel != nil {
		a.importCancel()
		a.importCancel = nil
	}
	if a.importOpen != nil {
		a.importOpen.Set(false)
	}
	if a.exportOpen != nil {
		a.exportOpen.Set(false)
	}
	if a.importBusy != nil {
		a.importBusy.Set(false)
	}
	if a.exportBusy != nil {
		a.exportBusy.Set(false)
	}
}

func (a *app) openFileDialog(opts mygo.OpenDialogOptions) ([]string, error) {
	if a.openFileDialogFn != nil {
		return a.openFileDialogFn(opts)
	}
	return mygo.Dialog.Open(opts)
}

func (a *app) saveFileDialog(opts mygo.SaveDialogOptions) (string, error) {
	if a.saveFileDialogFn != nil {
		return a.saveFileDialogFn(opts)
	}
	return mygo.Dialog.Save(opts)
}

func (a *app) performExport(format portability.Format, filePassword, masterPassword string, onDone func(errMsg string)) {
	if a.exportBusy.Peek() || !a.canUsePortability() {
		return
	}
	sl := a.slotOrFallback(a.targetWriteSlot())
	sess := sl.Session
	expectedPw := sl.Account.MasterPassword
	if a.isActiveOrFallback(sl) && a.account.MasterPassword != "" {
		expectedPw = a.account.MasterPassword
	}
	v := a.slotVaultPeek(sl)
	kdf := a.exportKDFOverride
	a.exportBusy.Set(true)

	go func() {
		var verifyErr error
		if sess != nil {
			verifyErr = sess.VerifyMasterPassword(masterPassword)
		} else if masterPassword != expectedPw {
			verifyErr = errors.New("incorrect master password")
		}
		if verifyErr != nil {
			a.post(func() {
				a.exportBusy.Set(false)
				if onDone != nil {
					onDone(locales.AuthErrWrongPassword())
				}
			})
			return
		}

		ctx := context.Background()
		data, stats, err := portability.Export(v, portability.ExportOptions{
			Format:   format,
			Password: filePassword,
			KDF:      kdf,
			FetchAttachment: func(cipherID string, att vault.Attachment) ([]byte, error) {
				return a.fetchAttachmentBytes(ctx, cipherID, att)
			},
		})
		if err != nil {
			a.post(func() {
				a.exportBusy.Set(false)
				if onDone != nil {
					onDone(err.Error())
				}
			})
			return
		}
		defer clear(data)

		ext := "json"
		filterName := "JSON"
		switch format {
		case portability.FormatBitwardenCSV:
			ext = "csv"
			filterName = "CSV"
		case portability.FormatBitwardenZIP:
			ext = "zip"
			filterName = "ZIP"
		}
		defaultName := fmt.Sprintf("vanguard-export-%s.%s", time.Now().Format("20060102"), ext)
		savePath, err := a.saveFileDialog(mygo.SaveDialogOptions{
			Parent:            a.win,
			Title:             locales.ExportSaveDialogTitle(),
			DefaultPath:       defaultName,
			CreateDirectories: true,
			Filters: []mygo.FileFilter{
				{Name: filterName, Extensions: []string{ext}},
			},
		})
		if err != nil {
			a.post(func() {
				a.exportBusy.Set(false)
				if onDone != nil {
					onDone(err.Error())
				}
			})
			return
		}
		if strings.TrimSpace(savePath) == "" {
			// User cancelled the native save dialog: stay in the export dialog.
			a.post(func() {
				a.exportBusy.Set(false)
			})
			return
		}

		if err := writeFileAtomic0600(savePath, data); err != nil {
			a.post(func() {
				a.exportBusy.Set(false)
				if onDone != nil {
					onDone(err.Error())
				}
			})
			return
		}

		base := filepath.Base(savePath)
		a.post(func() {
			a.exportBusy.Set(false)
			a.exportOpen.Set(false)
			if onDone != nil {
				onDone("")
			}
			switch format {
			case portability.FormatBitwardenEncryptedJSON:
				a.toast(locales.ExportToastSuccessTitle(), locales.ExportToastSuccessBody(stats.ExportedCiphers, stats.Folders, base), "success")
			case portability.FormatBitwardenZIP:
				a.toast(locales.ExportToastSuccessTitle(), locales.ExportToastZIPReminder(stats.ExportedCiphers, stats.ExportedAttachments, base), "success")
			default:
				a.toast(locales.ExportToastSuccessTitle(), locales.ExportToastPlainReminder(stats.ExportedCiphers, base), "success")
			}
			if stats.SkippedCiphers > 0 {
				hasHidden := false
				for _, c := range v.Ciphers {
					if !c.CanViewPassword() {
						hasHidden = true
						break
					}
				}
				if hasHidden {
					a.toast(locales.ExportToastSuccessTitle(), locales.ExportOrgHiddenSkipped(stats.SkippedCiphers), "")
				} else {
					a.toast(locales.ExportToastSuccessTitle(), locales.ExportToastSkipped(stats.SkippedCiphers), "")
				}
			}
		})
	}()
}

// pickImportFile opens the native file chooser and reads up to MaxImportFileBytes.
func (a *app) pickImportFile(onPicked func(filename string, data []byte, errMsg string)) {
	go func() {
		paths, err := a.openFileDialog(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  locales.ImportOpenDialogTitle(),
			Filters: []mygo.FileFilter{
				{Name: "Vault Exports", Extensions: []string{"json", "zip", "csv", "1pux"}},
			},
		})
		if err != nil {
			a.post(func() { onPicked("", nil, err.Error()) })
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		data, err := readImportFileBounded(paths[0], portability.MaxImportFileBytes)
		if err != nil {
			msg := err.Error()
			if errors.Is(err, portability.ErrFileTooLarge) {
				msg = locales.ImportErrTooLarge()
			}
			a.post(func() { onPicked("", nil, msg) })
			return
		}
		a.post(func() { onPicked(filepath.Base(paths[0]), data, "") })
	}()
}

// parseImportFileAsync parses raw import bytes off the UI thread so Argon2id
// or PBKDF2 key derivation does not stall the window.
func (a *app) parseImportFileAsync(filename string, data []byte, format portability.Format, password string, onResult func(*portability.ImportBundle, error)) {
	sess := a.slotSession(a.targetWriteSlot())
	var decFn func(string) (string, error)
	if sess != nil && !sess.Locked() {
		decFn = sess.Dec
	}
	go func() {
		bundle, err := portability.Parse(data, portability.ParseOptions{
			Format:             format,
			Filename:           filename,
			Password:           password,
			DecryptWithAccount: decFn,
		})
		a.post(func() { onResult(bundle, err) })
	}()
}

// executeImport commits plan either via POST /api/ciphers/import (remote
// session) or directly into the in-memory vault (local test mode).
func (a *app) executeImport(plan portability.ImportPlan, onDone func(errMsg string)) {
	if a.importBusy.Peek() || !a.canUsePortability() || plan.ToImportCount == 0 {
		return
	}

	sl := a.targetWriteSlot()
	sess := a.slotSession(sl)

	// Local in-memory vault (headless/unit test mode without a server session).
	if sess == nil {
		var imported, skipped int
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			merged, imp, sk := portability.ApplyImportLocalWithAttachments(v, plan, func(cipherID, attID string, data []byte) {
				a.setLocalAttachment(cipherID, attID, data)
			})
			imported, skipped = imp, sk
			return merged
		})
		a.importOpen.Set(false)
		if onDone != nil {
			onDone("")
		}
		a.showImportSuccessToast(imported, skipped)
		return
	}

	if sess.Locked() || !sess.HasTokens() {
		if onDone != nil {
			onDone(locales.ImportErrOffline())
		}
		return
	}

	existingFolders := append([]vault.Folder(nil), a.slotVaultPeek(sl).Folders...)
	plannedItems := portability.PlannedItems(plan)
	entries := make([]bitwarden.ImportItemEntry, len(plannedItems))
	for i, it := range plannedItems {
		var atts []bitwarden.ImportAttachmentEntry
		if len(it.Attachments) > 0 {
			atts = make([]bitwarden.ImportAttachmentEntry, len(it.Attachments))
			for j, ia := range it.Attachments {
				atts[j] = bitwarden.ImportAttachmentEntry{
					FileName: ia.FileName,
					Data:     ia.Data,
				}
			}
		}
		entries[i] = bitwarden.ImportItemEntry{
			Cipher:      it.Cipher,
			FolderPath:  it.FolderPath,
			Attachments: atts,
		}
	}
	skipped := 0
	if plan.SkipDuplicates {
		skipped = plan.DuplicateCount
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.importCancel = cancel
	a.importBusy.Set(true)
	a.importProgress.Set(bitwarden.ImportProgress{
		Batch:        1,
		TotalBatches: (len(entries) + bitwarden.DefaultImportBatchSize - 1) / bitwarden.DefaultImportBatchSize,
		Done:         0,
		Total:        len(entries),
	})

	go func() {
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() {
				a.importCancel = nil
				a.importBusy.Set(false)
				if onDone != nil {
					if bitwarden.IsAuthRejected(err) || bitwarden.IsNetworkError(err) {
						onDone(locales.ImportErrOffline())
					} else {
						onDone(bitwarden.ErrorMessage(err))
					}
				}
			})
			return
		}

		imported, err := sess.ImportVault(ctx, existingFolders, plan.NewFolders, entries, bitwarden.DefaultImportBatchSize, func(p bitwarden.ImportProgress) {
			a.post(func() { a.importProgress.Set(p) })
		})
		if err != nil {
			a.post(func() {
				a.importCancel = nil
				a.importBusy.Set(false)
				if !errors.Is(err, context.Canceled) && onDone != nil {
					if bitwarden.IsNetworkError(err) {
						onDone(locales.ImportErrOffline())
					} else {
						onDone(bitwarden.ErrorMessage(err))
					}
				}
			})
			return
		}

		// Pull the fresh vault from the server so IDs, timestamps, and local
		// encrypted snapshot stay 100% consistent.
		syncedVault, syncErr := sess.Sync(context.Background())
		now := time.Now()
		a.post(func() {
			a.importCancel = nil
			a.importBusy.Set(false)
			target := a.slotOrFallback(sl)
			curSess := target.Session
			if a.isFallbackSlot(target) {
				curSess = a.session
			}
			if curSess != sess || target.Locked.Peek() {
				return
			}
			if syncErr == nil {
				target.LastSyncedAt = now
				a.applySyncedVaultToSlot(target, syncedVault)
				status := locales.SyncSynced(clock(now))
				target.SyncStatus.Set(status)
				if a.isActiveOrFallback(target) {
					a.lastSyncedAt = now
					a.syncStatus.Set(status)
				}
			} else {
				a.beginSlotSyncWith(target, true)
			}
			a.importOpen.Set(false)
			if onDone != nil {
				onDone("")
			}
			a.showImportSuccessToast(imported, skipped)
		})
	}()
}

func (a *app) showImportSuccessToast(imported, skipped int) {
	if skipped > 0 {
		a.toast(locales.ImportToastSuccessTitle(), locales.ImportToastSuccessBody(imported, skipped), "success")
	} else {
		a.toast(locales.ImportToastSuccessTitle(), locales.ImportToastSuccessNoSkip(imported), "success")
	}
}

func readImportFileBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > limit {
		return nil, portability.ErrFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, portability.ErrFileTooLarge
	}
	return data, nil
}

// writeFileAtomic0600 writes data to a temporary sibling file with mode 0600,
// syncs it, and atomically renames it to dst.
func writeFileAtomic0600(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vanguard-export-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func formatByteSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func formatLabel(f portability.Format) string {
	switch f {
	case portability.FormatBitwardenEncryptedJSON:
		return locales.ImportFormatBWEncJSON()
	case portability.FormatBitwardenJSON:
		return locales.ImportFormatBWJSON()
	case portability.FormatBitwardenZIP:
		return locales.ImportFormatBWZIP()
	case portability.FormatBitwardenCSV:
		return locales.ImportFormatBWCSV()
	case portability.Format1Password1PUX:
		return locales.ImportFormat1PUX()
	case portability.Format1PasswordCSV:
		return locales.ImportFormat1PCSV()
	case portability.FormatAppleCSV:
		return locales.ImportFormatAppleCSV()
	case portability.FormatChromeCSV:
		return locales.ImportFormatChromeCSV()
	case portability.FormatFirefoxCSV:
		return locales.ImportFormatFirefoxCSV()
	default:
		return locales.ImportFormatAuto()
	}
}

func friendlyImportError(err error) string {
	switch {
	case errors.Is(err, portability.ErrWrongPassword):
		return locales.ImportErrWrongPassword()
	case errors.Is(err, portability.ErrAccountKeyMismatch):
		return locales.ImportErrAccountMismatch()
	case errors.Is(err, portability.ErrFileTooLarge):
		return locales.ImportErrTooLarge()
	case errors.Is(err, portability.ErrEmptyImport):
		return locales.ImportErrEmpty()
	case errors.Is(err, portability.ErrUnsupportedFormat):
		return locales.ImportErrUnsupported()
	default:
		return err.Error()
	}
}
