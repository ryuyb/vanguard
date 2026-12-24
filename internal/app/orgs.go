package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// collectionRequest is the collection dialog's subject: creating a new
// collection (ID == "") or renaming an existing one (ID != "") inside OrgID.
type collectionRequest struct {
	OrgID      string
	ID         string
	Name       string
	ParentPath string
}

// shareRequest is the Move to Organization dialog's subject: one or more
// personal cipher IDs to re-encrypt and move into an organization.
type shareRequest struct {
	CipherIDs []string
}

// newCollection opens the create-collection dialog for orgID (optionally
// nested under parentPath).
func (a *app) newCollection(orgID, parentPath string) {
	a.collectionDialog.Set(&collectionRequest{OrgID: orgID, ParentPath: parentPath})
}

// renameCollection opens the rename-collection dialog for col.
func (a *app) renameCollection(col vault.Collection) {
	a.collectionDialog.Set(&collectionRequest{
		OrgID: col.OrganizationID,
		ID:    col.ID,
		Name:  col.Name,
	})
}

// removeCollection asks for confirmation and deletes col from its organization.
func (a *app) removeCollection(col vault.Collection) {
	a.ask(locales.CollectionDeleteTitle(col.Name), locales.CollectionDeleteMessage(), func() {
		sl := a.slotForOrg(col.OrganizationID)
		applyLocal := func() {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.RemoveCollection(col.ID) })
			if a.collection.Peek() == col.ID {
				a.collection.Set("")
			}
			a.expandedCols.Delete(col.ID)
		}
		if sess := a.slotSession(sl); sess != nil {
			if !a.ensureSlotSessionReady(sl) {
				return
			}
			runRemoteVoidForSlot(a, sl, func(ctx context.Context) error {
				return sess.DeleteCollection(ctx, col.OrganizationID, col.ID)
			})
		}
		applyLocal()
	})
}

// openAssignCollections opens the Assign Collections dialog for an org cipher.
func (a *app) openAssignCollections(c vault.Cipher) {
	if !a.canEditCipher(c) {
		return
	}
	cp := c
	a.assignDialog.Set(&cp)
}

// openShareDialog opens the Move to Organization dialog for personal ciphers.
func (a *app) openShareDialog(ids []string) {
	v := a.vault.Peek()
	if len(v.WritableOrganizations()) == 0 {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.ShareNoWritableOrgs(), "")
		return
	}
	var eligible []string
	hasAttachments := false
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" || c.ReadOnly() || c.IsOrg() || c.Deleted() || c.Archived() {
			continue
		}
		if len(c.Attachments) > 0 {
			hasAttachments = true
			continue
		}
		eligible = append(eligible, c.ID)
	}
	if len(eligible) == 0 {
		if hasAttachments {
			a.toast(locales.ShareTitle(), locales.ShareAttachmentsBlocked(), "error")
		}
		return
	}
	if hasAttachments {
		a.toast(locales.ShareTitle(), locales.ShareAttachmentsBlocked(), "")
	}
	a.shareDialog.Set(&shareRequest{CipherIDs: eligible})
}

// collectionChecklist renders a scrollable list of collection checkboxes with
// permission badges. When writableOnly is true, only writable collections are
// shown; otherwise read-only collections are shown disabled.
func (a *app) collectionChecklist(orgID *ui.Signal[string], chosen *ui.Set[string], writableOnly bool) {
	ui.Column().Style(
		s.Width(s.Fill), s.MaxHeight(180), s.Padding(6), s.Gap(2),
		s.Radius(9), s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	).Children(func() {
		cols := func() []vault.Collection {
			oid := orgID.Get()
			if oid == "" {
				return nil
			}
			if writableOnly {
				return a.vault.Get().WritableCollections(oid)
			}
			return a.vault.Get().CollectionsForOrg(oid)
		}
		ui.Show(func() bool { return len(cols()) == 0 }, func() {
			ui.Text(locales.EditorNoWritableCollections()).Style(dlgHint, s.Padding(6, 8))
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(164)).Children(func() {
			ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(cols, func(col vault.Collection) string { return col.ID }, func(col vault.Collection) {
					disabled := !col.CanEditItems()
					checked := ui.NewSignal(chosen.PeekHas(col.ID))
					ui.Watch(checked.Get, func(on, _ bool) {
						if on {
							chosen.Add(col.ID)
						} else {
							chosen.Delete(col.ID)
						}
					})
					rowStyle := s.Of(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
						s.Padding(5, 8), s.Radius(7),
						s.Hover(s.Background(cHoverBg)), uiColorFast,
					)
					if disabled {
						rowStyle = s.Of(
							s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
							s.Padding(5, 8), s.Radius(7), s.Opacity(0.55),
						)
					}
					row := ui.Row().Style(rowStyle)
					if !disabled {
						row.OnClick(func() { checked.Set(!checked.Peek()) })
					}
					row.Children(func() {
						ui.Checkbox(checked, "").Disabled(disabled)
						ui.Icon(collectionSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
						ui.Text(col.Name).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0), s.SingleLine(true))
						ui.Row().Style(
							s.Padding(1, 6), s.Radius(99), s.Background(cInputBg),
							s.BorderWidth(0.5), s.BorderColor(cCardBorder), s.NoShrink(true),
						).Children(func() {
							ui.Text(collectionPermLabel(col)).Style(s.FontSize(10.5), s.TextColor(cTextMuted))
						})
					})
				})
			})
		})
	})
}

// assignCollectionsDialog updates an existing organization cipher's collections.
func (a *app) assignCollectionsDialog(panel ui.Element, c vault.Cipher) {
	orgID := ui.NewSignal(c.OrganizationID)
	chosen := ui.NewSet(c.CollectionIDs...)
	errSig := ui.NewSignal("")
	closeDlg := func() { a.assignDialog.Set(nil) }

	save := func() {
		ids := chosen.PeekKeys()
		if len(ids) == 0 {
			errSig.Set(locales.EditorCollectionsRequired())
			return
		}
		slices.Sort(ids)
		a.commitAssignCollections(c, ids)
		closeDlg()
	}

	orgName := a.vault.Peek().OrganizationName(c.OrganizationID)
	panel.Style(dlgBody, s.Width(450))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cOrgSoft)).Children(func() {
			ui.Icon(collectionSVG).Style(s.Width(17), s.Height(17), s.TextColor(cOrg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(locales.AssignCollectionsTitle()).Style(dlgTitle)
			ui.Text(locales.AssignCollectionsSubtitle(orgName)).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	ui.Column().Style(dlgSection).Children(func() {
		ui.Text(locales.EditorCollectionsLabel()).Style(dlgLabel)
		a.collectionChecklist(orgID, chosen, false)
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(errSig).Style(dlgError)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}

func (a *app) commitAssignCollections(c vault.Cipher, collectionIDs []string) {
	sl := a.slotForCipher(c.ID)
	if sess := a.slotSession(sl); sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.SetCipherCollections(c.ID, collectionIDs) })
		runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
			return sess.UpdateCipherCollections(ctx, c.ID, collectionIDs)
		}, func(stored vault.Cipher) {
			if stored.ID != "" && stored.Name != "" {
				a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
			}
		})
		return
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.SetCipherCollections(c.ID, collectionIDs) })
}

// shareDialogView moves one or more personal ciphers into an organization.
func (a *app) shareDialogView(panel ui.Element, req *shareRequest) {
	v := a.vault.Peek()
	orgs := v.WritableOrganizations()
	initOrg := ""
	if len(orgs) > 0 {
		initOrg = orgs[0].ID
	}
	orgID := ui.NewSignal(initOrg)
	var initCols []string
	if initOrg != "" {
		if cols := v.WritableCollections(initOrg); len(cols) > 0 {
			initCols = []string{cols[0].ID}
		}
	}
	chosen := ui.NewSet(initCols...)
	ui.Watch(orgID.Get, func(next, prev string) {
		if next == prev {
			return
		}
		chosen.Clear()
		if cols := a.vault.Peek().WritableCollections(next); len(cols) > 0 {
			chosen.Add(cols[0].ID)
		}
	})
	errSig := ui.NewSignal("")
	closeDlg := func() { a.shareDialog.Set(nil) }

	subtitle := locales.ShareBulkSubtitle(len(req.CipherIDs))
	if len(req.CipherIDs) == 1 {
		if c := v.ByID(req.CipherIDs[0]); c.ID != "" {
			subtitle = locales.ShareSubtitle(c.Name)
		}
	}

	save := func() {
		oid := orgID.Peek()
		cids := chosen.PeekKeys()
		if oid == "" || len(cids) == 0 {
			errSig.Set(locales.EditorCollectionsRequired())
			return
		}
		slices.Sort(cids)
		a.commitShare(req.CipherIDs, oid, cids)
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(470))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cOrgSoft)).Children(func() {
			ui.Icon(orgSVG).Style(s.Width(17), s.Height(17), s.TextColor(cOrg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(locales.ShareTitle()).Style(dlgTitle)
			ui.Text(subtitle).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	// One-way ownership transfer warning.
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(9),
		s.Padding(9, 12), s.Radius(10),
		s.Background(cWarning.Alpha(0.11)),
		s.BorderWidth(1), s.BorderColor(cWarning.Alpha(0.28)),
	).Children(func() {
		ui.Icon(warnSVG).Style(s.Width(15), s.Height(15), s.TextColor(cWarning), s.NoShrink(true), s.MarginTop(1))
		ui.Text(locales.ShareWarning()).Style(
			s.FontSize(12), s.TextColor(cTextPrimary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
		)
	})

	ui.Column().Style(dlgSection).Children(func() {
		ui.Field(locales.ShareOrgLabel(), func() {
			options := func() []string {
				w := a.vault.Get().WritableOrganizations()
				ids := make([]string, 0, len(w))
				for _, o := range w {
					ids = append(ids, o.ID)
				}
				return ids
			}
			ui.SelectNamed(orgID, options, func(id string) string {
				return a.vault.Get().OrganizationName(id)
			}).Label(locales.ShareOrgLabel()).Style(dlgSelect)
		})
		ui.Text(locales.EditorCollectionsLabel()).Style(dlgLabel)
		a.collectionChecklist(orgID, chosen, true)
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(errSig).Style(dlgError)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.ShareConfirmButton()).Style(dlgSave).OnClick(save)
		})
	})
}

func (a *app) commitShare(cipherIDs []string, orgID string, collectionIDs []string) {
	sl := a.slotForOrg(orgID)
	v := a.slotVaultPeek(sl)
	var targets []vault.Cipher
	for _, id := range cipherIDs {
		c := v.ByID(id)
		if c.ID != "" && !c.IsOrg() && !c.ReadOnly() && len(c.Attachments) == 0 {
			targets = append(targets, c)
		}
	}
	if len(targets) == 0 {
		return
	}

	if sess := a.slotSession(sl); sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		if len(targets) == 1 {
			c := targets[0]
			runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Cipher, error) {
				return sess.ShareCipher(ctx, c, orgID, collectionIDs)
			}, func(stored vault.Cipher) {
				a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
				a.clearMultiSelection()
			})
			return
		}
		go func() {
			ctx := context.Background()
			if err := sess.EnsureToken(ctx); err != nil {
				a.post(func() { a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error") })
				return
			}
			if err := sess.ShareCiphers(ctx, targets, orgID, collectionIDs); err != nil {
				a.post(func() {
					if errors.Is(err, bitwarden.ErrShareWithAttachments) {
						a.toast(locales.ShareTitle(), locales.ShareAttachmentsBlocked(), "error")
					} else {
						a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
					}
				})
				return
			}
			a.post(func() {
				a.clearMultiSelection()
				a.beginSlotSyncWith(sl, true)
			})
		}()
		return
	}

	// Local/test vault fallback.
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		for _, c := range targets {
			c.OrganizationID = orgID
			c.CollectionIDs = slices.Clone(collectionIDs)
			c.Edit = true
			c.ViewPassword = true
			v = v.Upsert(c)
		}
		return v
	})
	a.clearMultiSelection()
}

// collectionEditor creates or renames a shared collection inside req.OrgID.
func (a *app) collectionEditor(panel ui.Element, req *collectionRequest) {
	name := ui.NewSignal(req.Name)
	errSig := ui.NewSignal("")
	title := locales.CollectionDialogNew()
	if req.ID != "" {
		title = locales.CollectionDialogRename()
	} else if req.ParentPath != "" {
		title = locales.CollectionDialogNewSub()
	}
	orgName := a.vault.Peek().OrganizationName(req.OrgID)
	closeDlg := func() { a.collectionDialog.Set(nil) }

	save := func() {
		n := strings.TrimSpace(name.Peek())
		path, ok := vault.FolderPath(n)
		if !ok {
			errSig.Set(locales.CollectionDialogErrName())
			return
		}
		if req.ID == "" && req.ParentPath != "" {
			path = req.ParentPath + "/" + path
		}
		a.commitCollection(req, path)
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(420))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cOrgSoft)).Children(func() {
			ui.Icon(collectionSVG).Style(s.Width(17), s.Height(17), s.TextColor(cOrg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			if req.ParentPath != "" {
				ui.Text(locales.EditorInsideFolder(req.ParentPath)).Style(dlgSub)
			} else {
				ui.Text(locales.CollectionDialogSubtitle(orgName)).Style(dlgSub)
			}
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	ui.Column().Style(dlgSection).Children(func() {
		a.textField(locales.FieldName(), name, locales.EditorFolderNewPlaceholder(), true)
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(errSig).Style(dlgError)
		})
		ui.Show(func() bool { return req.ID == "" }, func() {
			ui.Text(locales.CollectionDialogHint()).Style(dlgHint)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}

func (a *app) commitCollection(req *collectionRequest, path string) {
	sl := a.slotForOrg(req.OrgID)
	if sess := a.slotSession(sl); sess != nil {
		if !a.ensureSlotSessionReady(sl) {
			return
		}
		if req.ID != "" {
			runRemoteForSlot(a, sl, func(ctx context.Context) (vault.Collection, error) {
				return sess.UpdateCollection(ctx, req.OrgID, req.ID, path)
			}, func(col vault.Collection) {
				a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.UpsertCollection(col) })
				a.reloadOrgAdminIfOpen(req.OrgID)
			})
			return
		}
		// Vaultwarden keeps a collection's whole path in its name, so
		// "Team/Ops" is one collection unless Team exists too: the missing
		// levels are made above it first, as folders do.
		levels := vault.FolderSegments(path)
		runRemoteForSlot(a, sl, func(ctx context.Context) ([]vault.Collection, error) {
			var made []vault.Collection
			for i := range levels {
				p := strings.Join(levels[:i+1], "/")
				if _, ok := a.slotVaultPeek(sl).CollectionByPath(req.OrgID, p); ok {
					continue
				}
				col, err := sess.CreateCollection(ctx, req.OrgID, p)
				if err != nil {
					return made, err
				}
				made = append(made, col)
			}
			return made, nil
		}, func(made []vault.Collection) {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
				for _, col := range made {
					v = v.UpsertCollection(col)
				}
				return v
			})
			for _, col := range made {
				if parent := vault.FolderParent(col.Name); parent != "" {
					if p, ok := a.slotVaultPeek(sl).CollectionByPath(col.OrganizationID, parent); ok {
						a.expandedCols.Add(p.ID)
					}
				}
			}
			a.beginSlotSyncWith(sl, true)
			a.reloadOrgAdminIfOpen(req.OrgID)
		})
		return
	}

	// Local/test vault fallback.
	if req.ID != "" {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			if col, ok := v.CollectionByID(req.ID); ok {
				col.Name = path
				return v.UpsertCollection(col)
			}
			return v
		})
		a.reloadOrgAdminIfOpen(req.OrgID)
		return
	}
	levels := vault.FolderSegments(path)
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
		for i := range levels {
			p := strings.Join(levels[:i+1], "/")
			if _, exists := v.CollectionByPath(req.OrgID, p); exists {
				continue
			}
			v = v.UpsertCollection(vault.Collection{
				ID:             "col-" + vault.Slug(p),
				OrganizationID: req.OrgID,
				Name:           p,
				Manage:         true,
			})
		}
		return v
	})
	if parent := vault.FolderParent(path); parent != "" {
		if p, ok := a.slotVaultPeek(sl).CollectionByPath(req.OrgID, parent); ok {
			a.expandedCols.Add(p.ID)
		}
	}
	a.reloadOrgAdminIfOpen(req.OrgID)
}
