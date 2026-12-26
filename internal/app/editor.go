package app

import (
	"context"
	"strings"
	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// folderRequest is the folder dialog's subject: the ID of the folder being
// renamed, empty while the dialog adds a new one. Parent is the ID of the
// folder a new one goes under, empty for the top level.
type folderRequest struct {
	ID     string
	Name   string
	Parent string
}

type typePickPillMatch struct{}

var (
	dlgBody  = s.Of(s.Width(548), s.MaxWidth(s.Fill), s.Gap(12))
	dlgHead  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12))
	dlgBadge = s.Of(s.Width(36), s.Height(36), s.Radius(10), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	dlgTitle = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	dlgSub   = s.Of(s.FontSize(12), s.TextColor(cTextMuted))
	dlgClose = s.Of(
		s.Width(28), s.Height(28), s.Radius(7), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	dlgScroll  = s.Of(s.Width(s.Fill), s.MaxHeight(424))
	dlgFields  = s.Of(s.Width(s.Fill), s.Gap(12), s.Padding(2, 10, 4, 0))
	dlgSection = s.Of(
		s.Width(s.Fill), s.Padding(14, 14, 14, 14), s.Gap(11),
		s.Radius(11), s.Background(cDetailBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	dlgSectionHead = s.Of(
		s.FontSize(10), s.FontWeight(s.Semibold), s.LetterSpacing(0.7),
		s.TextColor(cTextMuted),
	)
	dlgField = s.Of(s.Gap(5))
	dlgLabel = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
	dlgInput = s.Of(
		s.Height(34), s.FontSize(13), s.Padding(6, 10), s.Radius(8),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.5))),
		s.Focused(s.BorderColor(cInputBorderFocus), s.Background(cCardBg)),
	)
	dlgInputMono = s.Of(dlgInput, s.Font("SF Mono"), s.FontSize(12.5))
	dlgArea      = s.Of(
		s.Height(68), s.FontSize(13), s.Padding(8, 10), s.Radius(8),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.5))),
		s.Focused(s.BorderColor(cInputBorderFocus), s.Background(cCardBg)),
	)
	dlgAreaMono = s.Of(dlgArea, s.Font("SF Mono"), s.FontSize(12.5))
	dlgSelect   = s.Of(
		s.Width(s.Fill), s.Height(34), s.Radius(8), s.FontSize(13),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
	)
	dlgEye = s.Of(
		s.Position(s.Absolute), s.Right(4), s.Top(4), s.Bottom(4),
		s.Width(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
		s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	dlgGenBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
		s.Height(22), s.Padding(0, 8), s.Radius(6),
		s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent),
		s.Background(cAccentSoft),
		s.Hover(s.Background(cAccent.Alpha(0.18))),
		uiColorFast,
	)
	dlgRow      = s.Of(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(10))
	dlgFoot     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider))
	dlgFootNote = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.FontSize(11), s.TextColor(cTextMuted))
	dlgError    = s.Of(s.FontSize(11.5), s.TextColor(cDanger))
	dlgHint     = s.Of(s.FontSize(11), s.TextColor(cTextMuted))
	dlgSave     = s.Of(
		s.Height(34), s.Padding(0, 16), s.Radius(8), s.FontSize(12.5), s.FontWeight(s.Semibold),
		s.Background(cAccent), s.TextColor(cAccentText),
		s.Hover(s.Background(cAccentHover)),
		uiColorFast,
	)
	dlgCancel = s.Of(
		s.Height(34), s.Padding(0, 14), s.Radius(8), s.FontSize(12.5), s.FontWeight(s.Medium),
		s.Background(cCardBg), s.TextColor(cTextPrimary),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	// The custom-field rows: a line of controls with the button taking
	// the field out at its end.
	dlgLink = s.Of(
		s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent),
		s.Padding(2, 8), s.Radius(6), s.Background(cAccentSoft),
		s.Hover(s.Background(cAccent.Alpha(0.18))),
	)
	dlgFieldRows = s.Of(s.Gap(8))
	dlgFieldRow  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6))
	dlgRowRemove = s.Of(
		s.Width(28), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(7), s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder), s.TextColor(cTextMuted),
		s.Hover(s.Background(cHoverBg), s.TextColor(cDanger)),
	)
	dlgReprompt = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Radius(11), s.Padding(12, 14),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)

	// The type picker of the new-item form: one button per type, the
	// chosen one raised on the track.
	typeTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(2),
		s.Wrap(true), s.Padding(3), s.Radius(10), s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	typePick = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.NoShrink(true),
		s.Height(29), s.Padding(0, 11), s.Radius(7), s.FontSize(12),
		s.TextColor(cTextSecondary),
		s.Hover(s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	typePickOn = s.Of(
		typePick,
		s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
	)
	typePickPill = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(7), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: typePickPillMatch{}}),
	)
)

// dialogs lays the window's dialogs over its content: the new-item form,
// the edit form, the folder form, and the confirmations of what cannot be
// undone. It is called from view, after the three columns.
func (a *app) dialogs() {
	ui.DialogFor(a.editing, func(c *vault.Cipher, panel ui.Element) {
		panel.Label(locales.DetailEditItem()).Style(dialogAnim)
		a.itemEditor(panel, *c)
	})
	ui.Dialog(a.newOpen, func(panel ui.Element) {
		panel.Label(locales.EditorNewItem()).Style(dialogAnim)
		a.newItemEditor(panel)
	})
	ui.DialogFor(a.folderDialog, func(req *folderRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		if req.ID == "" {
			panel.Label(locales.EditorFolderNew())
		} else {
			panel.Label(locales.EditorFolderRename())
		}
		a.folderEditor(panel, req)
	})
	ui.DialogFor(a.assignDialog, func(c *vault.Cipher, panel ui.Element) {
		panel.Label(locales.AssignCollectionsTitle()).Style(dialogAnim)
		a.assignCollectionsDialog(panel, *c)
	})
	ui.DialogFor(a.shareDialog, func(req *shareRequest, panel ui.Element) {
		panel.Label(locales.ShareTitle()).Style(dialogAnim)
		a.shareDialogView(panel, req)
	})
	ui.DialogFor(a.collectionDialog, func(req *collectionRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		if req.ID == "" {
			panel.Label(locales.CollectionDialogNew())
		} else {
			panel.Label(locales.CollectionDialogRename())
		}
		a.collectionEditor(panel, req)
	})
	ui.DialogFor(a.orgAdminInviteReq, func(req *orgInviteRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		panel.Label(locales.OrgAdminInviteTitle())
		a.orgInviteDialog(panel, req)
	})
	ui.DialogFor(a.orgAdminMemberReq, func(req *orgMemberRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		panel.Label(locales.OrgAdminMemberDetail())
		a.orgMemberDialog(panel, req)
	})
	ui.DialogFor(a.orgAdminGroupReq, func(req *orgGroupRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		if req.GroupID == "" {
			panel.Label(locales.OrgAdminGroupTitleNew())
		} else {
			panel.Label(locales.OrgAdminGroupTitleEdit())
		}
		a.orgGroupDialog(panel, req)
	})
	ui.DialogFor(a.orgAdminAccessReq, func(req *orgCollectionAccessRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		panel.Label(locales.OrgAdminAccessTitle())
		a.orgCollectionAccessDialog(panel, req)
	})
	ui.DialogFor(a.orgAdminDeleteReq, func(req *orgDeleteRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		panel.Label(locales.OrgAdminDeleteButton())
		a.orgDeleteDialog(panel, req)
	})
	ui.DialogFor(a.passkeyDialog, func(req *passkeyDialogRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		a.passkeyEditor(panel, req)
	})
	ui.AlertDialog(a.confirmOpen, a.confirmTitle, a.confirmMessage,
		ui.AlertButton{Label: locales.CommonCancel()},
		ui.AlertButton{
			Label:       locales.CommonDelete(),
			Destructive: true,
			OnClick: func() {
				if a.confirmDo != nil {
					a.confirmDo()
				}
			},
		},
	)
	a.exportDialog()
	a.importDialog()
	a.hibpDialog(a.hibpDialogMain)
	a.repromptDialog()
	a.authApprovalDialog()
	a.sshPromptDialog()
	a.passwordHistoryDialog()
	a.sendDialogs()
	a.generatorHistoryDialog()
}

// commit saves a cipher: an existing one is replaced, a new one is added
// and chosen. It returns the cipher as stored, its ID and times set.
// With a server session the write goes to the server and the vault takes
// what it answers; the local vault is the path the tests run on.
func (a *app) commit(c vault.Cipher, existing bool) vault.Cipher {
	sl := a.targetWriteSlot()
	if existing {
		sl = a.slotForCipher(c.ID)
	}
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess != nil {
		a.remoteCommitForSlot(sl, c, existing)
		return c
	}
	var stored vault.Cipher
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		if existing {
			v = v.Put(c)
			stored = v.ByID(c.ID)
			return v
		}
		v, stored = v.Add(c)
		return v
	})
	if !existing {
		if sl != nil {
			a.selectedAccount.Set(sl.ID)
		}
		a.selected.Set(stored.ID)
	}
	return stored
}

// remoteCommitForSlot sends a cipher create or update to the owning server and
// stores what it answers, choosing a new item.
func (a *app) remoteCommitForSlot(sl *accountSlot, c vault.Cipher, existing bool) {
	if !a.ensureSlotSessionReady(sl) {
		return
	}
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
		if existing {
			return sess.UpdateCipher(ctx, c)
		}
		return sess.CreateCipher(ctx, c)
	}, func(stored vault.Cipher) {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
		if !existing {
			if sl != nil {
				a.selectedAccount.Set(sl.ID)
			}
			a.selected.Set(stored.ID)
			a.showNew(stored)
		}
		a.editing.Set(nil)
		a.newOpen.Set(false)
	})
}

// commitFolder saves the folder dialog: adding a folder of name (under the
// parent the dialog asked for), or renaming the one asked about. Returns false
// when a rename target is invalid or conflicts with an existing folder.
func (a *app) commitFolder(req *folderRequest, name string) bool {
	if req.ID != "" {
		targets, ok := a.vault.Peek().FolderRenamePlan(req.ID, name)
		if !ok {
			return false
		}
		if len(targets) == 0 {
			a.folderDialog.Set(nil)
			return true
		}
		if a.session != nil {
			a.remoteRenameFolder(targets)
			return true
		}
		a.vault.Update(func(v vault.Vault) vault.Vault {
			return v.RenameFolder(req.ID, name)
		})
		a.folderDialog.Set(nil)
		return true
	}

	// The path being added: under the parent, as "Work/Dev", or the name
	// itself for a top-level folder.
	p, ok := vault.FolderPath(name)
	if !ok {
		return false
	}
	path := p
	if parent := req.Parent; parent != "" {
		if f, ok := a.vault.Peek().FolderByID(parent); ok {
			path = f.Name + "/" + p
		}
	}
	if a.session != nil {
		a.remoteCreateFolder(path)
		return true
	}
	a.vault.Update(func(v vault.Vault) vault.Vault {
		return v.AddFolder(path)
	})
	if path != "" {
		// Expand the ancestors, so the folder just made shows where it is.
		parts := strings.Split(path, "/")
		for i := 1; i < len(parts); i++ {
			prefix := strings.Join(parts[:i], "/")
			if f, ok := a.vault.Peek().FolderByPath(prefix); ok {
				a.expanded.Add(f.ID)
			}
		}
	}
	a.folderDialog.Set(nil)
	return true
}

// remoteRenameFolder updates a folder and all of its nested descendant folders
// on the server so sub-folder paths stay in sync after a parent rename.
func (a *app) remoteRenameFolder(targets []vault.FolderRenameTarget) {
	if !a.ensureSessionReady() {
		return
	}
	sess := a.session
	a.folderDialog.Set(nil)
	go func() {
		ctx := context.Background()
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() { a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error") })
			return
		}
		var updated []vault.Folder
		var failErr error
		for _, t := range targets {
			f, err := sess.UpdateFolder(ctx, t.ID, t.NewName)
			if err != nil {
				failErr = err
				break
			}
			updated = append(updated, f)
		}
		a.post(func() {
			if len(updated) > 0 {
				a.vault.Update(func(v vault.Vault) vault.Vault {
					for _, f := range updated {
						v = v.UpsertFolder(f)
					}
					return v
				})
			}
			if failErr != nil {
				a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(failErr), "error")
				a.beginSyncQuiet()
			}
		})
	}()
}

// remoteCreateFolder creates any missing ancestor levels and the new folder
// on the server, expanding ancestors in the rail.
func (a *app) remoteCreateFolder(path string) {
	if !a.ensureSessionReady() {
		return
	}
	sess := a.session
	a.folderDialog.Set(nil)
	if path == "" {
		return
	}
	// Vaultwarden keeps a folder's whole path in its name, so "Work/Dev"
	// is one folder unless Work exists too: the missing levels are made
	// above it first, as the local vault's addFolder does.
	levels := vault.FolderSegments(path)
	runRemote(a, func(ctx context.Context) ([]vault.Folder, error) {
		var made []vault.Folder
		for i := range levels {
			p := strings.Join(levels[:i+1], "/")
			if _, ok := a.vault.Peek().FolderByPath(p); ok {
				continue
			}
			f, err := sess.CreateFolder(ctx, p)
			if err != nil {
				return made, err
			}
			made = append(made, f)
		}
		return made, nil
	}, func(made []vault.Folder) {
		a.vault.Update(func(v vault.Vault) vault.Vault {
			for _, f := range made {
				v = v.UpsertFolder(f)
			}
			return v
		})
		for _, f := range made {
			if parent := vault.FolderParent(f.Name); parent != "" {
				if p, ok := a.vault.Peek().FolderByPath(parent); ok {
					a.expanded.Add(p.ID)
				}
			}
		}
	})
}

// ask asks about an irreversible action, over the dimmed window.
func (a *app) ask(title, message string, do func()) {
	a.confirmTitle.Set(title)
	a.confirmMessage.Set(message)
	a.confirmDo = do
	a.confirmOpen.Set(true)
}

// deleteForever asks to remove a cipher from the vault for good.
func (a *app) deleteForever(c vault.Cipher) {
	if !a.canDeleteCipher(c) {
		return
	}
	a.ask(locales.EditorDeleteItemTitle(c.Name), locales.EditorDeleteItemMessage(), func() {
		sl := a.slotForCipher(c.ID)
		sess := a.session
		if sl != nil {
			sess = sl.Session
		}
		if sess != nil {
			if !a.ensureSlotSessionReady(sl) {
				return
			}
			id := c.ID
			runRemoteVoidForSlot(a, sl, func(ctx context.Context) error {
				return sess.DeleteCipher(ctx, id)
			})
		}
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Remove(c.ID) })
		if a.selected.Peek() == c.ID {
			a.selected.Set("")
			a.selectedAccount.Set("")
		}
		a.watchtowerReturnIfNeeded(c.ID)
	})
}

// removeFolder asks to remove a folder; its items stay, without a folder.
// Deleting a folder deletes the folders under it too (children before parent
// on the server), so a choice inside one of them is cleared as well.
func (a *app) removeFolder(f vault.Folder) {
	plan := a.vault.Peek().FolderDeletePlan(f.ID)
	msg := locales.EditorDeleteFolderMessage()
	if len(plan) > 1 {
		msg = locales.EditorDeleteFolderCascadeMessage(f.Name, len(plan)-1)
	}
	a.ask(locales.EditorDeleteFolderTitle(f.Name), msg, func() {
		curPlan := a.vault.Peek().FolderDeletePlan(f.ID)
		if len(curPlan) == 0 {
			return
		}
		drop := make(map[string]bool, len(curPlan))
		for _, g := range curPlan {
			drop[g.ID] = true
		}
		applyLocal := func() {
			a.vault.Update(func(v vault.Vault) vault.Vault { return v.RemoveFolder(f.ID) })
			if cur := a.folder.Peek(); cur != "" && drop[cur] {
				a.folder.Set("")
			}
			for id := range drop {
				a.expanded.Delete(id)
			}
		}
		if a.session != nil {
			if !a.ensureSessionReady() {
				return
			}
			sess := a.session
			go func() {
				ctx := context.Background()
				if err := sess.EnsureToken(ctx); err != nil {
					a.post(func() { a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error") })
					return
				}
				var failErr error
				for _, g := range curPlan {
					if err := sess.DeleteFolder(ctx, g.ID); err != nil {
						failErr = err
						break
					}
				}
				a.post(func() {
					if failErr != nil {
						a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(failErr), "error")
						a.beginSyncQuiet()
						return
					}
					applyLocal()
				})
			}()
			return
		}
		applyLocal()
	})
}

// ArchiveCipher moves c to the archive (to == true) or restores it to the
// active vault (to == false). When backed by a server session, local state
// updates only after the server confirms so older servers without archive
// support or stale conflicts never diverge from the server.
func (a *app) ArchiveCipher(c vault.Cipher, to bool) {
	if !a.canArchiveCipher(c) {
		return
	}
	if c.Archived() == to {
		return
	}
	sl := a.slotForCipher(c.ID)
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		id := c.ID
		runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
			return sess.ArchiveCipher(ctx, id, to)
		}, func(stored vault.Cipher) {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
			if a.selected.Peek() == id {
				a.selected.Set("")
				a.selectedAccount.Set("")
			}
			if to {
				a.watchtowerReturnIfNeeded(id)
			}
		})
		return
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Archive(c.ID, to) })
	if a.selected.Peek() == c.ID {
		a.selected.Set("")
		a.selectedAccount.Set("")
	}
	if to {
		a.watchtowerReturnIfNeeded(c.ID)
	}
}

// TrashCipher moves c to the trash, or restores it when it is there. The
// choice is cleared when it was the item acted on.
func (a *app) TrashCipher(c vault.Cipher, to bool) {
	if to {
		if !a.canDeleteCipher(c) {
			return
		}
	} else {
		if !a.canRestoreCipher(c) {
			return
		}
	}
	sl := a.slotForCipher(c.ID)
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		id := c.ID
		runRemoteVoidForSlot(a, sl, func(ctx context.Context) error {
			return sess.TrashCipher(ctx, id, to)
		})
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Trash(c.ID, to) })
	if a.selected.Peek() == c.ID {
		a.selected.Set("")
		a.selectedAccount.Set("")
	}
	a.watchtowerReturnIfNeeded(c.ID)
}

// toggleFavorite flips c's favorite flag, which the list orders by. On a
// server session the flag is saved through the partial update, which
// changes nothing but the folder and the flag.
func (a *app) toggleFavorite(c vault.Cipher) {
	if c.ReadOnly() {
		a.refuseReadOnlyFor(c)
		return
	}
	want := !c.Favorite
	sl := a.slotForCipher(c.ID)
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		id, folderID := c.ID, c.FolderID
		// Show the change at once; the server's answer confirms it.
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.SetFavorite(c.ID, want) })
		runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
			return sess.PartialCipher(ctx, id, folderID, want)
		}, func(stored vault.Cipher) {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
		})
		return
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.SetFavorite(c.ID, want) })
}

// newItem opens the new-item dialog.
func (a *app) newItem() {
	a.newSeed = nil
	if sl := a.targetWriteSlot(); sl != nil {
		a.targetAccountID.Set(sl.ID)
	}
	a.newOpen.Set(true)
}

// editCipher opens the edit dialog for c, checking Reprompt if set.
// A read-only item (a type newer than this version) is refused: its
// payload was never decrypted, so an edit would drop it.
func (a *app) editCipher(c vault.Cipher) {
	if !a.canEditCipher(c) {
		return
	}
	a.withReprompt(c, func() {
		cp := c
		a.editing.Set(&cp)
	})
}

// showNew clears the filter that would hide a just-made or opened item: the
// trash, archive, send, vault, collection, type, folder, or search.
func (a *app) showNew(c vault.Cipher) {
	a.leaveWatchtower()
	switch {
	case c.Deleted():
		a.scope.Set(vault.ScopeTrash)
	case c.Archived():
		a.scope.Set(vault.ScopeArchive)
	default:
		if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			a.scope.Set(vault.ScopeAll)
		}
	}
	if vf := a.vaultFilter.Peek(); vf != "" {
		if (vf == vault.VaultPersonal && c.IsOrg()) || (vf != vault.VaultPersonal && c.OrganizationID != vf) {
			a.vaultFilter.Set("")
		}
	}
	if col := a.collection.Peek(); col != "" {
		if !vault.CipherHasAnyCollection(c, a.vault.Peek().CollectionSet(col)) {
			a.collection.Set("")
		}
	}
	if k := a.kind.Peek(); k != 0 && k != c.Type {
		a.kind.Set(0)
	}
	if f := a.folder.Peek(); f != "" {
		if f == vault.FolderNone {
			if c.FolderID != "" {
				a.folder.Set("")
			}
		} else if !a.vault.Peek().FolderSet(f)[c.FolderID] {
			a.folder.Set("")
		}
	}
	if a.query.Peek() != "" {
		a.query.Set("")
	}
	if a.globalQuery.Peek() != "" {
		a.globalQuery.Set("")
	}
}

// newItemEditor is the new-item form: a type picker, a name field, the
// folder, and the fields of the chosen type. When cloning, it starts pre-filled
// from a.newSeed.
func (a *app) newItemEditor(panel ui.Element) {
	seed := vault.Cipher{Type: vault.TypeLogin}
	if curFolder := a.folder.Peek(); curFolder != "" && curFolder != vault.FolderNone {
		seed.FolderID = curFolder
	}
	v := a.vault.Peek()
	if curCol := a.collection.Peek(); curCol != "" {
		if col, ok := v.CollectionByID(curCol); ok && col.CanEditItems() {
			seed.OrganizationID = col.OrganizationID
			seed.CollectionIDs = []string{col.ID}
		}
	} else if vf := a.vaultFilter.Peek(); vf != "" && vf != vault.VaultPersonal {
		if cols := v.WritableCollections(vf); len(cols) > 0 {
			seed.OrganizationID = vf
			seed.CollectionIDs = []string{cols[0].ID}
		}
	}
	if a.newSeed != nil {
		seed = *a.newSeed
		a.newSeed = nil
	}
	d := newDraft(seed)
	a.editorForm(panel, locales.EditorNewItem(), d, true, func(d *draft, name string) {
		c := d.cipher(name)
		c.ID = ""
		if c.IsOrg() {
			c.Edit = true
			c.ViewPassword = true
		}
		additions, removed := d.attachmentChanges()
		stored := a.commitWithAttachments(c, false, additions, removed)
		a.newOpen.Set(false)
		a.showNew(stored)
	})
}

// itemEditor is the edit form for the cipher orig: the fields of its type
// starting from what the item holds, and its name, folder, and notes.
func (a *app) itemEditor(panel ui.Element, orig vault.Cipher) {
	d := newDraft(orig)
	a.editorForm(panel, locales.EditorEditType(typeNounLabel(orig.Type)), d, false, func(d *draft, name string) {
		c := d.cipher(name)
		c.ID = orig.ID
		c.CreatedAt = orig.CreatedAt
		c.DeletedAt = orig.DeletedAt
		c.ArchivedAt = orig.ArchivedAt
		additions, removed := d.attachmentChanges()
		a.commitWithAttachments(c, true, additions, removed)
		a.editing.Set(nil)
	})
}

// newFolder opens the new-folder dialog.
func (a *app) newFolder() { a.folderDialog.Set(&folderRequest{}) }

// renameFolder opens the folder dialog on the existing folder f.
func (a *app) renameFolder(f vault.Folder) {
	a.folderDialog.Set(&folderRequest{ID: f.ID, Name: f.Name})
}

// folderEditor is the new-folder and rename-folder form: one name field.
func (a *app) folderEditor(panel ui.Element, req *folderRequest) {
	name := ui.NewSignal(req.Name)
	err := ui.NewSignal("")
	title := locales.EditorFolderNew()
	placeholder := locales.EditorFolderNewPlaceholder()
	parentPath := ""
	if req.ID != "" {
		title = locales.EditorFolderRename()
		placeholder = locales.EditorFolderRenamePlaceholder()
	} else if req.Parent != "" {
		title = locales.EditorFolderNewSubfolder()
		placeholder = locales.EditorFolderSubPlaceholder()
		if f, ok := a.vault.Peek().FolderByID(req.Parent); ok {
			parentPath = f.Name
		}
	}
	save := func() {
		n := strings.TrimSpace(name.Peek())
		if n == "" {
			err.Set(locales.EditorFolderErrName())
			return
		}
		if _, ok := vault.FolderPath(n); !ok {
			err.Set(locales.EditorFolderErrName())
			return
		}
		if !a.commitFolder(req, n) {
			err.Set(locales.EditorFolderErrConflict())
			return
		}
	}
	panel.Style(dlgBody, s.Width(420))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
			ui.Icon(folderSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			if parentPath != "" {
				ui.Text(locales.EditorInsideFolder(parentPath)).Style(dlgSub)
			} else {
				ui.Text(locales.EditorFolderOrganize()).Style(dlgSub)
			}
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(func() { a.folderDialog.Set(nil) }).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})
	ui.Column().Style(dlgSection).Children(func() {
		a.textField(locales.FieldName(), name, placeholder, true)
		ui.Show(func() bool { return err.Get() != "" }, func() {
			ui.Text(err).Style(dlgError)
		})
		ui.Show(func() bool { return req.ID == "" }, func() {
			ui.Text(locales.EditorFolderHint()).Style(dlgHint)
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(func() { a.folderDialog.Set(nil) })
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}
