package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
)

type pendingAttachment struct {
	fileName string
	data     []byte
}

func localAttachmentKey(cipherID, attID string) string {
	return cipherID + "/" + attID
}

func (a *app) setLocalAttachment(cipherID, attID string, data []byte) {
	a.localAttachmentsMu.Lock()
	if a.localAttachments == nil {
		a.localAttachments = map[string][]byte{}
	}
	a.localAttachments[localAttachmentKey(cipherID, attID)] = append([]byte(nil), data...)
	a.localAttachmentsMu.Unlock()
}

func (a *app) getLocalAttachment(cipherID, attID string) ([]byte, bool) {
	a.localAttachmentsMu.Lock()
	defer a.localAttachmentsMu.Unlock()
	b, ok := a.localAttachments[localAttachmentKey(cipherID, attID)]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), b...), true
}

func (a *app) deleteLocalAttachment(cipherID, attID string) {
	a.localAttachmentsMu.Lock()
	if a.localAttachments != nil {
		delete(a.localAttachments, localAttachmentKey(cipherID, attID))
	}
	a.localAttachmentsMu.Unlock()
}

func (a *app) clearLocalAttachments() {
	a.localAttachmentsMu.Lock()
	for k, v := range a.localAttachments {
		clear(v)
		delete(a.localAttachments, k)
	}
	a.localAttachmentsMu.Unlock()
}

// fetchAttachmentBytes retrieves the decrypted plaintext bytes of att either
// from the remote server or from the local in-memory store (test/offline mode).
func (a *app) fetchAttachmentBytes(ctx context.Context, cipherID string, att vault.Attachment) ([]byte, error) {
	sl := a.slotForCipher(cipherID)
	if sess := a.slotSession(sl); sess != nil {
		if err := sess.EnsureToken(ctx); err != nil {
			return nil, err
		}
		return sess.DownloadAttachment(ctx, cipherID, att)
	}
	b, ok := a.getLocalAttachment(cipherID, att.ID)
	if !ok {
		return nil, errors.New("attachment data not found")
	}
	return b, nil
}

// pickAttachmentFile opens the native file picker and reads up to MaxAttachmentBytes.
func (a *app) pickAttachmentFile(onPicked func(fileName string, data []byte, errMsg string)) {
	go func() {
		paths, err := a.openFileDialog(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  locales.AttachmentOpenTitle(),
		})
		if err != nil {
			a.post(func() { onPicked("", nil, err.Error()) })
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		data, err := readImportFileBounded(paths[0], bitwarden.MaxAttachmentBytes)
		if err != nil {
			msg := err.Error()
			if errors.Is(err, bitwarden.ErrAttachmentTooLarge) || strings.Contains(err.Error(), "maximum supported size") {
				msg = locales.AttachmentErrTooLarge()
			}
			a.post(func() { onPicked("", nil, msg) })
			return
		}
		a.post(func() { onPicked(filepath.Base(paths[0]), data, "") })
	}()
}

// downloadAttachment downloads & decrypts att, prompts for a save location via
// the native Save dialog, and writes the file with 0600 permissions.
func (a *app) downloadAttachment(c vault.Cipher, att vault.Attachment) {
	if !a.canUsePortability() {
		return
	}
	a.withReprompt(c, func() {
		a.downloadAttachmentUnchecked(c, att)
	})
}

func (a *app) downloadAttachmentUnchecked(c vault.Cipher, att vault.Attachment) {
	go func() {
		ctx := context.Background()
		plain, err := a.fetchAttachmentBytes(ctx, c.ID, att)
		if err != nil {
			a.post(func() {
				a.toast(locales.AttachmentToastErrorTitle(), bitwarden.ErrorMessage(err), "error")
			})
			return
		}
		defer clear(plain)

		savePath, err := a.saveFileDialog(mygo.SaveDialogOptions{
			Parent:            a.win,
			Title:             locales.AttachmentSaveTitle(),
			DefaultPath:       att.FileName,
			CreateDirectories: true,
		})
		if err != nil {
			a.post(func() {
				a.toast(locales.AttachmentToastErrorTitle(), err.Error(), "error")
			})
			return
		}
		if strings.TrimSpace(savePath) == "" {
			return
		}
		if err := writeFileAtomic0600(savePath, plain); err != nil {
			a.post(func() {
				a.toast(locales.AttachmentToastErrorTitle(), err.Error(), "error")
			})
			return
		}
		base := filepath.Base(savePath)
		a.post(func() {
			a.toast(locales.AttachmentToastDownloadedTitle(), locales.AttachmentToastDownloadedBody(base), "success")
		})
	}()
}

// attachFileToCipher lets the user pick a file and immediately attaches it to c.
func (a *app) attachFileToCipher(c vault.Cipher) {
	if !a.canUsePortability() || c.ID == "" {
		return
	}
	if !a.canEditCipher(c) {
		return
	}
	a.pickAttachmentFile(func(fileName string, data []byte, errMsg string) {
		if errMsg != "" {
			a.toast(locales.AttachmentToastErrorTitle(), errMsg, "error")
			return
		}
		a.uploadAttachmentNow(c.ID, fileName, data)
	})
}

func (a *app) uploadAttachmentNow(cipherID, fileName string, data []byte) {
	sl := a.slotForCipher(cipherID)
	if !a.canEditCipher(a.slotVaultPeek(sl).ByID(cipherID)) {
		return
	}
	sess := a.slotSession(sl)
	if sess == nil {
		attID := crypto.RandomID()
		a.setLocalAttachment(cipherID, attID, data)
		att := vault.Attachment{
			ID:       attID,
			FileName: fileName,
			Size:     int64(len(data)),
			SizeName: formatByteSize(len(data)),
		}
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			cur := v.ByID(cipherID)
			if cur.ID == "" {
				return v
			}
			cur.Attachments = append(slices.Clone(cur.Attachments), att)
			return v.Put(cur)
		})
		a.toast(locales.AttachmentToastUploadedTitle(), locales.AttachmentToastUploadedBody(fileName), "success")
		return
	}

	if !a.ensureSlotSessionReady(sl) {
		return
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
		return sess.UploadAttachment(ctx, cipherID, fileName, data)
	}, func(stored vault.Cipher) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
		a.toast(locales.AttachmentToastUploadedTitle(), locales.AttachmentToastUploadedBody(fileName), "success")
	})
}

// confirmDeleteAttachment asks for confirmation before permanently removing att.
func (a *app) confirmDeleteAttachment(c vault.Cipher, att vault.Attachment) {
	a.ask(locales.DetailDeleteAttachmentTitle(att.FileName), locales.DetailDeleteAttachmentMessage(), func() {
		a.deleteAttachmentNow(c.ID, att)
	})
}

func (a *app) deleteAttachmentNow(cipherID string, att vault.Attachment) {
	sl := a.slotForCipher(cipherID)
	sess := a.slotSession(sl)
	if sess == nil {
		a.deleteLocalAttachment(cipherID, att.ID)
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			cur := v.ByID(cipherID)
			if cur.ID == "" {
				return v
			}
			cur.Attachments = slices.DeleteFunc(slices.Clone(cur.Attachments), func(x vault.Attachment) bool {
				return x.ID == att.ID
			})
			return v.Put(cur)
		})
		a.toast(locales.AttachmentToastDeletedTitle(), locales.AttachmentToastDeletedBody(att.FileName), "success")
		return
	}

	if !a.ensureSlotSessionReady(sl) {
		return
	}
	go func() {
		ctx := context.Background()
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() { a.toast(locales.AttachmentToastErrorTitle(), bitwarden.ErrorMessage(err), "error") })
			return
		}
		if err := sess.DeleteAttachment(ctx, cipherID, att.ID); err != nil {
			a.post(func() { a.toast(locales.AttachmentToastErrorTitle(), bitwarden.ErrorMessage(err), "error") })
			return
		}
		a.post(func() {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
				cur := v.ByID(cipherID)
				if cur.ID == "" {
					return v
				}
				cur.Attachments = slices.DeleteFunc(slices.Clone(cur.Attachments), func(x vault.Attachment) bool {
					return x.ID == att.ID
				})
				return v.Upsert(cur)
			})
			a.toast(locales.AttachmentToastDeletedTitle(), locales.AttachmentToastDeletedBody(att.FileName), "success")
		})
	}()
}

// commitWithAttachments saves c (creating or updating) and then applies any
// staged attachment additions and removals from the item editor.
func (a *app) commitWithAttachments(c vault.Cipher, existing bool, additions []pendingAttachment, removedIDs []string) vault.Cipher {
	var sl *accountSlot
	if existing {
		sl = a.slotForCipher(c.ID)
	} else {
		sl = a.targetWriteSlot()
	}
	sess := a.slotSession(sl)
	if sess == nil {
		stored := a.commit(c, existing)
		if len(additions) == 0 && len(removedIDs) == 0 {
			return stored
		}
		drop := make(map[string]bool, len(removedIDs))
		for _, id := range removedIDs {
			drop[id] = true
			a.deleteLocalAttachment(stored.ID, id)
		}
		atts := make([]vault.Attachment, 0, len(stored.Attachments)+len(additions))
		for _, att := range stored.Attachments {
			if !drop[att.ID] {
				atts = append(atts, att)
			}
		}
		for _, add := range additions {
			attID := crypto.RandomID()
			a.setLocalAttachment(stored.ID, attID, add.data)
			atts = append(atts, vault.Attachment{
				ID:       attID,
				FileName: add.fileName,
				Size:     int64(len(add.data)),
				SizeName: formatByteSize(len(add.data)),
			})
		}
		stored.Attachments = atts
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Put(stored) })
		return stored
	}

	if !a.ensureSlotSessionReady(sl) {
		return c
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
		var stored vault.Cipher
		var err error
		if existing {
			stored, err = sess.UpdateCipher(ctx, c)
		} else {
			stored, err = sess.CreateCipher(ctx, c)
		}
		if err != nil {
			return vault.Cipher{}, err
		}
		for _, id := range removedIDs {
			if derr := sess.DeleteAttachment(ctx, stored.ID, id); derr != nil {
				return stored, fmt.Errorf("delete attachment: %w", derr)
			}
			stored.Attachments = slices.DeleteFunc(slices.Clone(stored.Attachments), func(x vault.Attachment) bool {
				return x.ID == id
			})
		}
		for _, add := range additions {
			updated, uerr := sess.UploadAttachment(ctx, stored.ID, add.fileName, add.data)
			if uerr != nil {
				return stored, fmt.Errorf("upload %q: %w", add.fileName, uerr)
			}
			stored = updated
		}
		return stored, nil
	}, func(stored vault.Cipher) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
		if !existing {
			a.selected.Set(stored.ID)
			if sl != nil {
				a.selectedAccount.Set(sl.ID)
			}
			a.showNew(stored)
		}
		a.editing.Set(nil)
		a.newOpen.Set(false)
	})
	return c
}

func attachmentSizeLabel(att vault.Attachment) string {
	if strings.TrimSpace(att.SizeName) != "" {
		return att.SizeName
	}
	if att.Size > 0 {
		return formatByteSize(int(att.Size))
	}
	return ""
}
