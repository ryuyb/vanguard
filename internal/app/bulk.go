package app

import (
	"context"
	"slices"
	"strings"
	"vanguard/internal/bitwarden"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cipherDragPayload is carried when dragging one or more items from the list
// onto a folder, No folder, or Trash in the sidebar.
type cipherDragPayload struct {
	IDs []string
}

func (a *app) clearMultiSelection() {
	if a.selectedMany != nil {
		a.selectedMany.Clear()
	}
}

// activeSelectionIDs returns the current multi-selection IDs (ordered as shown
// in the list when possible) or the single selected ID.
func (a *app) activeSelectionIDs() []string {
	if a.selectedMany != nil && a.selectedMany.PeekLen() > 0 {
		shown := a.shown.Peek()
		var out []string
		seen := map[string]bool{}
		for _, c := range shown {
			if a.selectedMany.PeekHas(c.ID) {
				out = append(out, c.ID)
				seen[c.ID] = true
			}
		}
		if len(out) < a.selectedMany.PeekLen() {
			for _, id := range a.selectedMany.PeekKeys() {
				if !seen[id] {
					out = append(out, id)
				}
			}
		}
		return out
	}
	if id := a.selected.Peek(); id != "" {
		return []string{id}
	}
	return nil
}

// contextTargetIDs returns the IDs a context menu on row c should act on:
// the whole multi-selection when c is part of a multi-selection, else just c.
func (a *app) contextTargetIDs(c vault.Cipher) []string {
	if a.selectedMany != nil && a.selectedMany.PeekLen() > 1 && a.selectedMany.PeekHas(c.ID) {
		return a.activeSelectionIDs()
	}
	return []string{c.ID}
}

// cloneCipher opens the New item dialog pre-filled with a clone of c.
func (a *app) cloneCipher(c vault.Cipher) {
	if !a.canCloneCipher(c) {
		return
	}
	a.withReprompt(c, func() {
		cloned := c.Clone(locales.CloneSuffix())
		a.newSeed = &cloned
		a.newOpen.Set(true)
	})
}

// moveCiphersToFolder moves one or more ciphers to folderID ("" for no folder).
func (a *app) moveCiphersToFolder(ids []string, folderID string) {
	if len(ids) == 0 {
		return
	}
	ids, skipped := a.personalMetaIDs(ids)
	a.noteReadOnlySkipped(skipped)
	if len(ids) == 0 {
		return
	}
	v := a.vault.Peek()
	var targets []vault.Cipher
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID != "" && !c.Deleted() && c.FolderID != folderID {
			targets = append(targets, c)
		}
	}
	if len(targets) == 0 {
		return
	}
	targetIDs := make([]string, len(targets))
	for i, c := range targets {
		targetIDs[i] = c.ID
	}
	if a.session != nil {
		if !a.ensureSessionReady() {
			return
		}
		sess := a.session
		if len(targets) == 1 {
			c := targets[0]
			a.vault.Update(func(v vault.Vault) vault.Vault { return v.MoveCiphers(targetIDs, folderID) })
			runRemote(a, func(ctx context.Context) (vault.Cipher, error) {
				return sess.PartialCipher(ctx, c.ID, folderID, c.Favorite)
			}, func(stored vault.Cipher) {
				a.vault.Update(func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
			})
			return
		}
		a.vault.Update(func(v vault.Vault) vault.Vault { return v.MoveCiphers(targetIDs, folderID) })
		runRemoteVoid(a, func(ctx context.Context) error {
			return sess.MoveCiphers(ctx, targetIDs, folderID)
		})
		return
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.MoveCiphers(targetIDs, folderID) })
}

// setFavoriteMany sets the favorite flag on all ciphers in ids.
func (a *app) setFavoriteMany(ids []string, on bool) {
	if len(ids) == 0 {
		return
	}
	ids, skipped := a.personalMetaIDs(ids)
	a.noteReadOnlySkipped(skipped)
	if len(ids) == 0 {
		return
	}
	v := a.vault.Peek()
	var targets []vault.Cipher
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID != "" && !c.Deleted() && c.Favorite != on {
			targets = append(targets, c)
		}
	}
	if len(targets) == 0 {
		return
	}
	targetIDs := make([]string, len(targets))
	for i, c := range targets {
		targetIDs[i] = c.ID
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.SetFavoriteMany(targetIDs, on) })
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
			var updated []vault.Cipher
			var failErr error
			for _, c := range targets {
				stored, err := sess.PartialCipher(ctx, c.ID, c.FolderID, on)
				if err != nil {
					failErr = err
					continue
				}
				updated = append(updated, stored)
			}
			a.post(func() {
				if len(updated) > 0 {
					a.vault.Update(func(v vault.Vault) vault.Vault {
						for _, st := range updated {
							v = v.Upsert(st)
						}
						return v
					})
				}
				if failErr != nil {
					a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(failErr), "error")
				}
			})
		}()
	}
}

// trashMany moves all ciphers in ids to the trash (to == true) or restores them.
func (a *app) trashMany(ids []string, to bool) {
	if len(ids) == 0 {
		return
	}
	var skippedRO, skippedPerm bool
	if to {
		ids, skippedRO, skippedPerm = a.deletableIDs(ids)
	} else {
		ids, skippedRO, skippedPerm = a.restorableIDs(ids)
	}
	a.noteBulkSkipped(skippedRO, skippedPerm)
	if len(ids) == 0 {
		return
	}
	if len(ids) == 1 {
		if c := a.vault.Peek().ByID(ids[0]); c.ID != "" {
			a.TrashCipher(c, to)
			a.clearMultiSelection()
		}
		return
	}
	if a.session != nil {
		if !a.ensureSessionReady() {
			return
		}
		sess := a.session
		cp := append([]string(nil), ids...)
		runRemoteVoid(a, func(ctx context.Context) error {
			return sess.TrashCiphers(ctx, cp, to)
		})
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.TrashMany(ids, to) })
	a.refreshSSHAgentState()
	a.clearMultiSelection()
	a.selected.Set("")
}

// deleteManyForever prompts for confirmation and permanently removes ids.
func (a *app) deleteManyForever(ids []string) {
	if len(ids) == 0 {
		return
	}
	ids, skippedRO, skippedPerm := a.deletableIDs(ids)
	a.noteBulkSkipped(skippedRO, skippedPerm)
	if len(ids) == 0 {
		return
	}
	if len(ids) == 1 {
		if c := a.vault.Peek().ByID(ids[0]); c.ID != "" {
			a.deleteForever(c)
		}
		return
	}
	cp := append([]string(nil), ids...)
	a.ask(locales.BulkDeleteTitle(len(cp)), locales.BulkDeleteMessage(len(cp)), func() {
		if a.session != nil {
			if !a.ensureSessionReady() {
				return
			}
			sess := a.session
			runRemoteVoid(a, func(ctx context.Context) error {
				return sess.DeleteCiphers(ctx, cp)
			})
		}
		a.vault.Update(func(v vault.Vault) vault.Vault { return v.RemoveMany(cp) })
		a.refreshSSHAgentState()
		a.clearMultiSelection()
		a.selected.Set("")
	})
}

// emptyTrash prompts for confirmation and permanently deletes every trashed
// cipher in the current vault scope that the user has permission to delete.
func (a *app) emptyTrash() {
	v := a.vault.Peek()
	vf := a.vaultFilter.Peek()
	var ids []string
	skippedPerm := false
	for _, c := range v.Ciphers {
		if !c.Deleted() || c.ReadOnly() {
			continue
		}
		if vf == vault.VaultPersonal && c.IsOrg() {
			continue
		}
		if vf != "" && vf != vault.VaultPersonal && c.OrganizationID != vf {
			continue
		}
		if !c.CanDeleteIn(v) {
			skippedPerm = true
			continue
		}
		ids = append(ids, c.ID)
	}
	if len(ids) == 0 {
		if skippedPerm {
			a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoDeletePermission(), "")
		}
		return
	}
	a.ask(locales.TrashEmptyTitle(), locales.TrashEmptyMessage(len(ids)), func() {
		if a.session != nil {
			if !a.ensureSessionReady() {
				return
			}
			sess := a.session
			runRemoteVoid(a, func(ctx context.Context) error {
				return sess.DeleteCiphers(ctx, ids)
			})
		}
		a.vault.Update(func(v vault.Vault) vault.Vault { return v.RemoveMany(ids) })
		a.refreshSSHAgentState()
		a.clearMultiSelection()
		a.selected.Set("")
	})
}

// moveFolderSubmenu appends a "Move to folder" submenu listing No folder and
// all vault folders sorted by path.
func (a *app) moveFolderSubmenu(m *ui.Menu, ids []string, currentFolderID string, hasSingleCurrent bool) {
	folders := slices.Clone(a.vault.Peek().Folders)
	slices.SortFunc(folders, func(x, y vault.Folder) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	m.Submenu(locales.DetailMoveToFolder(), func(sub *ui.Menu) {
		noneItem := sub.Item(locales.EditorNoFolder()).OnClick(func() {
			a.moveCiphersToFolder(ids, "")
		})
		if hasSingleCurrent && currentFolderID == "" {
			noneItem.Checked(true)
		}
		if len(folders) > 0 {
			sub.Separator()
		}
		for _, f := range folders {
			it := sub.Item(f.Name).OnClick(func() {
				a.moveCiphersToFolder(ids, f.ID)
			})
			if hasSingleCurrent && currentFolderID == f.ID {
				it.Checked(true)
			}
		}
	})
}

// bulkContextMenu builds the context menu for multiple selected items.
func (a *app) bulkContextMenu(ids []string, m *ui.Menu) {
	if a.readOnlyCount(ids) == len(ids) {
		m.Item(locales.ToastReadOnlyBody()).Disabled(true)
		return
	}
	v := a.vault.Peek()
	allTrashed := true
	anyNotFav := false
	anyPersonal := false
	anyDeletable := false
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" {
			continue
		}
		if !c.Deleted() {
			allTrashed = false
		}
		if !c.Favorite {
			anyNotFav = true
		}
		if !c.IsOrg() && !c.ReadOnly() && !c.Deleted() {
			anyPersonal = true
		}
		if c.CanDeleteIn(v) {
			anyDeletable = true
		}
	}
	if allTrashed {
		m.Item(locales.BulkRestore()).OnClick(func() { a.trashMany(ids, false) })
		m.Separator()
		m.Item(locales.BulkDeleteForever()).Danger().Disabled(!anyDeletable).OnClick(func() { a.deleteManyForever(ids) })
		return
	}
	a.moveFolderSubmenu(m, ids, "", false)
	if anyPersonal && len(v.WritableOrganizations()) > 0 {
		m.Item(locales.BulkMoveToOrg()).OnClick(func() { a.openShareDialog(ids) })
	}
	if anyNotFav {
		m.Item(locales.BulkFavorite()).OnClick(func() { a.setFavoriteMany(ids, true) })
	} else {
		m.Item(locales.BulkUnfavorite()).OnClick(func() { a.setFavoriteMany(ids, false) })
	}
	m.Separator()
	m.Item(locales.BulkMoveToTrash()).Danger().Disabled(!anyDeletable).OnClick(func() { a.trashMany(ids, true) })
}

// bulkDetailView is rendered in the detail pane when more than one item is
// selected in the list.
func (a *app) bulkDetailView() {
	ui.Column().Style(emptyState, s.Gap(14)).Children(func() {
		ui.Box().Style(emptyTile).Children(func() {
			ui.Icon(theme.AllIcon).Style(s.Width(28), s.Height(28), s.TextColor(cAccent))
		})
		ui.Text(func() string {
			return locales.BulkSelectedTitle(a.selectedMany.Len())
		}).Style(emptyTitle)
		ui.Text(locales.BulkSelectedHint()).Style(mutedText)

		isTrash := func() bool { return a.scope.Get() == vault.ScopeTrash }

		ui.Show(func() bool { return !isTrash() }, func() {
			ui.Column().Style(s.Align(s.Center), s.Gap(10), s.PaddingTop(6)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.DetailMoveToFolder()).Focusable().
						PopoverMenuButton(func(m *ui.Menu) {
							ids := a.activeSelectionIDs()
							folders := slices.Clone(a.vault.Peek().Folders)
							slices.SortFunc(folders, func(x, y vault.Folder) int {
								return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
							})
							m.Item(locales.EditorNoFolder()).OnClick(func() { a.moveCiphersToFolder(ids, "") })
							if len(folders) > 0 {
								m.Separator()
							}
							for _, f := range folders {
								m.Item(f.Name).OnClick(func() { a.moveCiphersToFolder(ids, f.ID) })
							}
						}, ui.PopoverMenuButtonOptions{
							Placement: ui.Placement{Side: ui.SideBottom, Align: s.Center},
						}).Children(func() {
						ui.Icon(folderSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
						ui.Text(locales.DetailMoveToFolder())
					})
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.BulkFavorite()).Focusable().
						OnClick(func() { a.setFavoriteMany(a.activeSelectionIDs(), true) }).
						Children(func() {
							ui.Icon(starFilledSVG).Style(s.Width(13), s.Height(13), s.TextColor(cWarning))
							ui.Text(locales.BulkFavorite())
						})
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.BulkUnfavorite()).Focusable().
						OnClick(func() { a.setFavoriteMany(a.activeSelectionIDs(), false) }).
						Children(func() {
							ui.Icon(starSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
							ui.Text(locales.BulkUnfavorite())
						})
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Show(func() bool {
						return len(a.vault.Get().WritableOrganizations()) > 0
					}, func() {
						ui.Row().Style(dlgCancel).
							Role(ui.RoleButton).Label(locales.BulkMoveToOrg()).Focusable().
							OnClick(func() { a.openShareDialog(a.activeSelectionIDs()) }).
							Children(func() {
								ui.Icon(orgSVG).Style(s.Width(13), s.Height(13), s.TextColor(cOrg))
								ui.Text(locales.BulkMoveToOrg())
							})
					})
					ui.Row().Style(dlgCancel, s.TextColor(cDanger), s.BorderColor(cDanger.Alpha(0.35))).
						Role(ui.RoleButton).Label(locales.BulkMoveToTrash()).Focusable().
						OnClick(func() { a.trashMany(a.activeSelectionIDs(), true) }).
						Children(func() { ui.Text(locales.BulkMoveToTrash()) })
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.BulkClearSelection()).Focusable().
						OnClick(func() {
							a.clearMultiSelection()
							a.selected.Set("")
						}).
						Children(func() { ui.Text(locales.BulkClearSelection()) })
				})
			})
		})

		ui.Show(isTrash, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingTop(6)).Children(func() {
				ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.BulkRestore()).Focusable().
					OnClick(func() { a.trashMany(a.activeSelectionIDs(), false) }).
					Children(func() { ui.Text(locales.BulkRestore()) })
				ui.Row().Style(dlgCancel, s.TextColor(cDanger), s.BorderColor(cDanger.Alpha(0.35))).
					Role(ui.RoleButton).Label(locales.BulkDeleteForever()).Focusable().
					OnClick(func() { a.deleteManyForever(a.activeSelectionIDs()) }).
					Children(func() { ui.Text(locales.BulkDeleteForever()) })
				ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.BulkClearSelection()).Focusable().
					OnClick(func() {
						a.clearMultiSelection()
						a.selected.Set("")
					}).
					Children(func() { ui.Text(locales.BulkClearSelection()) })
			})
		})
	})
}
