package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// sendsState holds the Send workspace's filters, selection, dialogs, and local
// file store.
type sendsState struct {
	sendTypeFilter     *ui.Signal[vault.SendTypeFilter]
	sendStatusFilter   *ui.Signal[vault.SendStatus]
	sendSortBy         *ui.Signal[vault.SendSortBy]
	sendQuery          *ui.Signal[string]
	sendSearchOpen     *ui.Signal[bool]
	sendTypeMenuOpen   *ui.Signal[bool]
	sendSortMenuOpen   *ui.Signal[bool]
	selectedSend       *ui.Signal[string]
	shownSends         *ui.Memo[[]vault.Send]
	chosenSend         *ui.Memo[vault.Send]
	sendEditorReq      *ui.Signal[*sendEditorRequest]
	sendPasswordPrompt *ui.Signal[*sendDownloadPrompt]
	localSendFilesMu   sync.Mutex
	localSendFiles     map[string][]byte
}

func (s *sendsState) init() {
	s.sendTypeFilter = ui.NewSignal(vault.SendFilterAll)
	s.sendStatusFilter = ui.NewSignal(vault.SendStatusAll)
	s.sendSortBy = ui.NewSignal(vault.SendSortDefault)
	s.sendQuery = ui.NewSignal("")
	s.sendSearchOpen = ui.NewSignal(false)
	s.sendTypeMenuOpen = ui.NewSignal(false)
	s.sendSortMenuOpen = ui.NewSignal(false)
	s.selectedSend = ui.NewSignal("")
	s.sendEditorReq = ui.NewSignal[*sendEditorRequest](nil)
	s.sendPasswordPrompt = ui.NewSignal[*sendDownloadPrompt](nil)
}

func (s *sendsState) closeTransientOnLock() {
	s.sendSearchOpen.Set(false)
	s.sendTypeMenuOpen.Set(false)
	s.sendSortMenuOpen.Set(false)
	s.sendEditorReq.Set(nil)
	s.sendPasswordPrompt.Set(nil)
}

func (s *sendsState) resetSendsView() {
	s.sendTypeFilter.Set(vault.SendFilterAll)
	s.sendStatusFilter.Set(vault.SendStatusAll)
	s.sendSortBy.Set(vault.SendSortDefault)
	s.sendQuery.Set("")
	s.selectedSend.Set("")
	s.closeTransientOnLock()
}

type sendEditorRequest struct {
	Editing         bool
	Send            vault.Send
	InitialPassword string
}

type sendDownloadPrompt struct {
	Send vault.Send
}

func (a *app) setLocalSendFile(sendID string, data []byte) {
	a.localSendFilesMu.Lock()
	if a.localSendFiles == nil {
		a.localSendFiles = map[string][]byte{}
	}
	a.localSendFiles[sendID] = append([]byte(nil), data...)
	a.localSendFilesMu.Unlock()
}

func (a *app) getLocalSendFile(sendID string) ([]byte, bool) {
	a.localSendFilesMu.Lock()
	defer a.localSendFilesMu.Unlock()
	b, ok := a.localSendFiles[sendID]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), b...), true
}

func (a *app) deleteLocalSendFile(sendID string) {
	a.localSendFilesMu.Lock()
	if a.localSendFiles != nil {
		if b, ok := a.localSendFiles[sendID]; ok {
			clear(b)
			delete(a.localSendFiles, sendID)
		}
	}
	a.localSendFilesMu.Unlock()
}

func (a *app) clearLocalSendFiles() {
	a.localSendFilesMu.Lock()
	for k, v := range a.localSendFiles {
		clear(v)
		delete(a.localSendFiles, k)
	}
	a.localSendFilesMu.Unlock()
}

// sendWebVaultBaseForSlot returns the web vault origin used to build shareable
// Send links for sl.
func (a *app) sendWebVaultBaseForSlot(sl *accountSlot) string {
	sl = a.slotOrFallback(sl)
	if sl.Session != nil {
		if base := sl.Session.WebVaultURL(); base != "" {
			return base
		}
	}
	if sl.Account.Server != "" {
		return sl.Account.Server
	}
	return a.serverAddr()
}

func (a *app) sendShareURL(s vault.Send) string {
	return s.ShareURL(a.sendWebVaultBaseForSlot(a.slotForSend(s.ID)))
}

func (a *app) copySendLink(s vault.Send) {
	link := a.sendShareURL(s)
	if link == "" {
		return
	}
	a.copyText(link)
	a.toast(locales.SendToastCopiedTitle(), locales.SendToastCopiedBody(), "success")
}

func (a *app) openNewSend() {
	a.sendEditorReq.Set(&sendEditorRequest{
		Editing: false,
		Send: vault.Send{
			Type:         vault.SendTypeText,
			DeletionDate: time.Now().UTC().Add(7 * 24 * time.Hour),
			Text:         &vault.SendText{Hidden: false},
		},
	})
}

func (a *app) openEditSend(s vault.Send) {
	a.sendEditorReq.Set(&sendEditorRequest{
		Editing: true,
		Send:    s,
	})
}

func (a *app) selectSendScope() {
	a.leaveWatchtower()
	a.closeGeneratorPage()
	a.scope.Set(vault.ScopeSend)
	a.folder.Set("")
	a.collection.Set("")
	a.clearMultiSelection()
	a.selected.Set("")
	if cur := a.selectedSend.Peek(); cur == "" || a.displayVaultPeek().SendByID(cur).ID == "" {
		if list := a.shownSends.Peek(); len(list) > 0 {
			a.selectedSend.Set(list[0].ID)
		}
	}
}

func (a *app) showSend(s vault.Send) {
	a.scope.Set(vault.ScopeSend)
	a.folder.Set("")
	a.collection.Set("")
	a.clearMultiSelection()
	a.selected.Set("")
	if tf := a.sendTypeFilter.Peek(); tf >= 0 && vault.SendType(tf) != s.Type {
		a.sendTypeFilter.Set(vault.SendFilterAll)
	}
	if st := a.sendStatusFilter.Peek(); st != vault.SendStatusAll {
		if (st == vault.SendStatusActive && !s.IsActive()) || (st == vault.SendStatusInactive && s.IsActive()) {
			a.sendStatusFilter.Set(vault.SendStatusAll)
		}
	}
	if a.sendQuery.Peek() != "" {
		a.sendQuery.Set("")
	}
	a.selectedSend.Set(s.ID)
}

func (a *app) saveSend(send vault.Send, existing bool, fileName string, fileData []byte, password string, copyAfterSave bool, onDone func(errMsg string)) {
	var sl *accountSlot
	if existing {
		sl = a.slotForSend(send.ID)
	} else {
		sl = a.targetWriteSlot()
	}
	sess := a.slotSession(sl)
	if sess == nil {
		a.saveLocalSend(sl, send, existing, fileName, fileData, password, copyAfterSave)
		if onDone != nil {
			onDone("")
		}
		return
	}
	if !a.ensureSlotSessionReady(sl) {
		if onDone != nil {
			onDone(locales.ToastSessionExpiredBody())
		}
		return
	}
	go func() {
		ctx := context.Background()
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() {
				if onDone != nil {
					onDone(bitwarden.ErrorMessage(err))
				}
			})
			return
		}
		var stored vault.Send
		var err error
		switch {
		case existing:
			stored, err = sess.UpdateSend(ctx, send, password)
		case send.Type == vault.SendTypeFile:
			stored, err = sess.CreateFileSend(ctx, send, fileName, fileData, password)
		default:
			stored, err = sess.CreateTextSend(ctx, send, password)
		}
		a.post(func() {
			if err != nil {
				if onDone != nil {
					onDone(bitwarden.ErrorMessage(err))
				}
				return
			}
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
				return v.UpsertSend(stored)
			})
			a.sendEditorReq.Set(nil)
			a.showSend(stored)
			switch {
			case !existing && copyAfterSave:
				if link := stored.ShareURL(a.sendWebVaultBaseForSlot(sl)); link != "" {
					a.copyText(link)
					a.toast(locales.SendToastCreatedTitle(), locales.SendToastCreatedCopiedBody(), "success")
				} else {
					a.toast(locales.SendToastCreatedTitle(), stored.Name, "success")
				}
			case existing:
				a.toast(locales.SendToastUpdatedTitle(), stored.Name, "success")
			default:
				a.toast(locales.SendToastCreatedTitle(), stored.Name, "success")
			}
			if onDone != nil {
				onDone("")
			}
		})
	}()
}

func (a *app) saveLocalSend(sl *accountSlot, send vault.Send, existing bool, fileName string, fileData []byte, password string, copyAfterSave bool) {
	if !existing {
		key, err := crypto.NewSendKey()
		if err == nil {
			send.Key = key
			send.URLKey = crypto.EncodeSendURLKey(key)
		}
		send.ID = crypto.RandomID()
		send.AccessID = strings.ReplaceAll(crypto.RandomID(), "-", "")[:16]
		send.RevisionDate = time.Now().UTC()
		if password != "" {
			send.HasPassword = true
		}
		if send.Type == vault.SendTypeFile {
			a.setLocalSendFile(send.ID, fileData)
			send.File = &vault.SendFile{
				ID:       crypto.RandomID(),
				FileName: fileName,
				Size:     int64(len(fileData)),
				SizeName: formatByteSize(len(fileData)),
			}
			send.Text = nil
		}
		var stored vault.Send
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			v, stored = v.AddSend(send)
			return v
		})
		a.sendEditorReq.Set(nil)
		a.showSend(stored)
		if copyAfterSave {
			if link := stored.ShareURL(a.sendWebVaultBaseForSlot(sl)); link != "" {
				a.copyText(link)
				a.toast(locales.SendToastCreatedTitle(), locales.SendToastCreatedCopiedBody(), "success")
				return
			}
		}
		a.toast(locales.SendToastCreatedTitle(), stored.Name, "success")
		return
	}

	if password != "" {
		send.HasPassword = true
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		return v.PutSend(send)
	})
	a.sendEditorReq.Set(nil)
	a.toast(locales.SendToastUpdatedTitle(), send.Name, "success")
}

func (a *app) toggleSendDisabled(s vault.Send) {
	sl := a.slotForSend(s.ID)
	sess := a.slotSession(sl)
	next := s
	next.Disabled = !s.Disabled
	if sess == nil {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			return v.PutSend(next)
		})
		if next.Disabled {
			a.toast(locales.SendToastUpdatedTitle(), locales.SendToastDisabled(), "success")
		} else {
			a.toast(locales.SendToastUpdatedTitle(), locales.SendToastEnabled(), "success")
		}
		return
	}
	if !a.ensureSlotSessionReady(sl) {
		return
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Send, error) {
		return sess.UpdateSend(ctx, next, "")
	}, func(stored vault.Send) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.UpsertSend(stored) })
		if stored.Disabled {
			a.toast(locales.SendToastUpdatedTitle(), locales.SendToastDisabled(), "success")
		} else {
			a.toast(locales.SendToastUpdatedTitle(), locales.SendToastEnabled(), "success")
		}
	})
}

func (a *app) removeSendPassword(s vault.Send) {
	if !s.HasPassword {
		return
	}
	sl := a.slotForSend(s.ID)
	sess := a.slotSession(sl)
	if sess == nil {
		next := s
		next.HasPassword = false
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			return v.PutSend(next)
		})
		a.toast(locales.SendToastUpdatedTitle(), locales.SendToastPasswordRemoved(), "success")
		return
	}
	if !a.ensureSlotSessionReady(sl) {
		return
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Send, error) {
		return sess.RemoveSendPassword(ctx, s.ID)
	}, func(stored vault.Send) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.UpsertSend(stored) })
		a.toast(locales.SendToastUpdatedTitle(), locales.SendToastPasswordRemoved(), "success")
	})
}

func (a *app) confirmDeleteSend(s vault.Send) {
	a.ask(
		locales.SendDeleteConfirmTitle(s.Name),
		locales.SendDeleteConfirmMessage(),
		func() { a.deleteSend(s) },
	)
}

func (a *app) deleteSend(s vault.Send) {
	sl := a.slotForSend(s.ID)
	sess := a.slotSession(sl)
	if sess == nil {
		a.deleteLocalSendFile(s.ID)
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			return v.RemoveSend(s.ID)
		})
		if a.selectedSend.Peek() == s.ID {
			a.selectedSend.Set("")
		}
		a.toast(locales.SendToastDeletedTitle(), s.Name, "success")
		return
	}
	if !a.ensureSlotSessionReady(sl) {
		return
	}
	runRemoteVoidForSlot(a, sl, func(ctx context.Context) error {
		return sess.DeleteSend(ctx, s.ID)
	})
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		return v.RemoveSend(s.ID)
	})
	if a.selectedSend.Peek() == s.ID {
		a.selectedSend.Set("")
	}
	a.toast(locales.SendToastDeletedTitle(), s.Name, "success")
}

func (a *app) pickSendFile(onPicked func(fileName string, data []byte, errMsg string)) {
	go func() {
		paths, err := a.openFileDialog(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  locales.SendFileOpenTitle(),
		})
		if err != nil {
			a.post(func() { onPicked("", nil, err.Error()) })
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		data, err := readImportFileBounded(paths[0], bitwarden.MaxSendFileBytes)
		if err != nil {
			msg := err.Error()
			if errors.Is(err, bitwarden.ErrSendFileTooLarge) || strings.Contains(err.Error(), "maximum supported size") {
				msg = locales.SendEditorErrFileTooLarge()
			}
			a.post(func() { onPicked("", nil, msg) })
			return
		}
		a.post(func() { onPicked(filepath.Base(paths[0]), data, "") })
	}()
}

func (a *app) downloadSendFile(s vault.Send) {
	if !a.canUsePortability() || s.File == nil {
		return
	}
	sl := a.slotForSend(s.ID)
	if a.slotSession(sl) != nil && s.HasPassword {
		a.sendPasswordPrompt.Set(&sendDownloadPrompt{Send: s})
		return
	}
	a.downloadSendFileWithPassword(s, "", nil)
}

func (a *app) downloadSendFileWithPassword(s vault.Send, password string, onResult func(errMsg string)) {
	sl := a.slotForSend(s.ID)
	sess := a.slotSession(sl)
	go func() {
		var plain []byte
		var err error
		if sess != nil {
			plain, err = sess.DownloadSendFile(context.Background(), s, password)
		} else {
			var ok bool
			plain, ok = a.getLocalSendFile(s.ID)
			if !ok {
				err = errors.New("send file data not found")
			}
		}
		if err != nil {
			msg := bitwarden.ErrorMessage(err)
			a.post(func() {
				if onResult != nil {
					onResult(msg)
				} else {
					a.toast(locales.SendToastErrorTitle(), msg, "error")
				}
			})
			return
		}
		defer clear(plain)

		if onResult != nil {
			a.post(func() { onResult("") })
		}

		defaultName := "send-file"
		if s.File != nil && s.File.FileName != "" {
			defaultName = s.File.FileName
		}
		savePath, err := a.saveFileDialog(mygo.SaveDialogOptions{
			Parent:            a.win,
			Title:             locales.SendFileSaveTitle(),
			DefaultPath:       defaultName,
			CreateDirectories: true,
		})
		if err != nil {
			a.post(func() {
				a.toast(locales.SendToastErrorTitle(), err.Error(), "error")
			})
			return
		}
		if strings.TrimSpace(savePath) == "" {
			return
		}
		if err := writeFileAtomic0600(savePath, plain); err != nil {
			a.post(func() {
				a.toast(locales.SendToastErrorTitle(), err.Error(), "error")
			})
			return
		}
		base := filepath.Base(savePath)
		a.post(func() {
			a.toast(locales.SendToastDownloadedTitle(), locales.SendToastDownloadedBody(base), "success")
			if sess != nil {
				a.beginSlotSyncWith(sl, true)
			}
		})
	}()
}

// formatSendDateTime formats a timestamp with both medium date and time.
func formatSendDateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	local := t.Local()
	return i18n.FormatDate(i18n.Locale(), local, i18n.DateOptions{Date: i18n.MediumStyle}) + " · " + clock(local)
}

func formatSendRelative(target time.Time) string {
	d := time.Until(target)
	if d <= 0 {
		return locales.SendRelSoon()
	}
	if d >= 24*time.Hour {
		days := int(math.Ceil(d.Hours() / 24))
		return locales.SendRelDays(days)
	}
	if d >= time.Hour {
		hours := int(math.Ceil(d.Hours()))
		return locales.SendRelHours(hours)
	}
	mins := int(math.Ceil(d.Minutes()))
	if mins < 1 {
		return locales.SendRelSoon()
	}
	return locales.SendRelMinutes(mins)
}

func formatSendExpirySummary(s vault.Send) string {
	if s.ExpirationDate != nil && !s.ExpirationDate.IsZero() && s.ExpirationDate.After(time.Now()) {
		return locales.SendExpiresIn(formatSendRelative(*s.ExpirationDate))
	}
	if !s.DeletionDate.IsZero() && s.DeletionDate.After(time.Now()) {
		return locales.SendDeletesIn(formatSendRelative(s.DeletionDate))
	}
	return ""
}

func formatSendViewsCompact(s vault.Send) string {
	if s.MaxAccessCount != nil && *s.MaxAccessCount > 0 {
		return locales.SendViewsOfMax(s.AccessCount, *s.MaxAccessCount)
	}
	return locales.SendViewsCount(s.AccessCount)
}

func formatSendSubtitle(s vault.Send) string {
	views := formatSendViewsCompact(s)
	if !s.IsActive() {
		return views
	}
	if exp := formatSendExpirySummary(s); exp != "" {
		return views + " · " + exp
	}
	return views
}

func formatSendHeroSub(s vault.Send) string {
	kind := locales.SendTypeTextNoun()
	if s.Type == vault.SendTypeFile {
		kind = locales.SendTypeFileNoun()
	}
	parts := []string{kind}
	if s.ExpirationDate != nil && !s.ExpirationDate.IsZero() && s.ExpirationDate.After(time.Now()) {
		parts = append(parts, locales.SendExpiresIn(formatSendRelative(*s.ExpirationDate)))
	}
	if !s.DeletionDate.IsZero() && s.DeletionDate.After(time.Now()) {
		parts = append(parts, locales.SendDeletesIn(formatSendRelative(s.DeletionDate)))
	}
	return strings.Join(parts, " · ")
}

func sendFileSizeLabel(f *vault.SendFile) string {
	if f == nil {
		return ""
	}
	if strings.TrimSpace(f.SizeName) != "" {
		return f.SizeName
	}
	if f.Size > 0 {
		return formatByteSize(int(f.Size))
	}
	return fmt.Sprintf("%d B", f.Size)
}
