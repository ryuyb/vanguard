package app

import (
	"net/url"
	"strings"
	"time"

	"vanguard/internal/keys"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/i18n"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// detailPane is the third column: the chosen cipher, or a note asking for
// one. The cipher changes under the pane as the choice moves, so ui.For
// makes its fields anew for each, keyed by ID.
func (a *app) detailPane() {
	multiSelected := func() bool {
		return a.selectedMany != nil && a.selectedMany.Len() > 1
	}
	chosen := func() []vault.Cipher {
		if multiSelected() {
			return nil
		}
		if c := a.chosenCipher.Get(); c.ID != "" {
			return []vault.Cipher{c}
		}
		return nil
	}
	ui.Box().Style(detail).Children(func() {
		ui.Show(multiSelected, func() {
			a.bulkDetailView()
		})
		ui.Show(func() bool { return !multiSelected() && a.chosenCipher.Get().ID == "" }, func() {
			isVaultEmpty := func() bool {
				return a.displayVault().Count(vault.Filter{Scope: vault.ScopeAll}) == 0
			}
			ui.Column().Style(emptyState).Children(func() {
				ui.Box().Style(emptyTile).Children(func() {
					ui.Icon(func() *ui.SVG {
						if isVaultEmpty() {
							return shieldSVG
						}
						return theme.AllIcon
					}).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
				})
				ui.Text(func() string {
					if isVaultEmpty() {
						return locales.EmptyVaultTitle()
					}
					return locales.DetailChooseItem()
				}).Style(emptyTitle)
				ui.Text(func() string {
					if isVaultEmpty() {
						return locales.EmptyVaultHint()
					}
					return locales.DetailChooseItemHint(keys.Keys("CmdOrCtrl+K"))
				}).Style(mutedText)
				ui.Show(isVaultEmpty, func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingTop(6)).Children(func() {
						ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.TopNewItem()).Focusable().
							OnClick(a.newItem).
							Children(func() { ui.Text(locales.TopNewItemButton()) })
						ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.EmptyVaultImportButton()).Focusable().
							OnClick(a.openImportDialog).
							Children(func() { ui.Text(locales.EmptyVaultImportButton()) })
					})
				})
			})
		})
		ui.For(chosen, func(c vault.Cipher) string { return c.ID }, a.detailView)
	})
}

// detailView is one cipher: its hero, elevated field cards, and quiet footer
// timestamps.
func (a *app) detailView(c vault.Cipher) {
	ui.Column().Style(detailEnter).Children(func() {
		a.hero(c)
		if c.ReadOnly() {
			a.readOnlyBanner(c)
		} else if !c.CanViewPassword() {
			a.hiddenSecretsBanner()
		}
		if c.Archived() && !c.Deleted() {
			a.archivedBanner(c)
		}
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(contentCol).Children(func() {
					a.watchtowerHints(c)
					a.fieldCard(c)
					a.looseFields(c)
				})
			})
		})
		a.meta(c)
	})
}

// archivedBanner shows that the item is in the Archive (excluded from normal
// views, Quick Access, and autofill) and offers one-click Unarchive when
// permitted.
func (a *app) archivedBanner(c vault.Cipher) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(9),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(8, 12), s.Radius(10),
		s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Margin(6, 28, 0, 28),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.Grow(1), s.Basis(0)).Children(func() {
			ui.Icon(archiveSVG).Style(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
			ui.Text(locales.DetailArchivedBanner()).Style(
				s.FontSize(12), s.TextColor(cTextSecondary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
			)
		})
		if c.CanArchive() {
			ui.Row().Style(heroButton, s.NoShrink(true)).
				Role(ui.RoleButton).Label(locales.DetailUnarchive()).Focusable().
				OnClick(func() { a.ArchiveCipher(c, false) }).
				Children(func() {
					ui.Text(locales.DetailUnarchive())
				})
		}
	})
}

// hiddenSecretsBanner calmly explains that secrets are hidden by organization
// policy while personal folder and favorite actions remain available.
func (a *app) hiddenSecretsBanner() {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(8, 12), s.Radius(10),
		s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Margin(6, 28, 0, 28),
	).Children(func() {
		ui.Icon(lockSVG).Style(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
		ui.Text(locales.DetailHiddenBanner()).Style(
			s.FontSize(12), s.TextColor(cTextSecondary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
		)
	})
}

// readOnlyBanner explains why a read-only item cannot be edited: either its
// type is newer than this version understands, or its payload is sealed with
// Bitwarden V2 blob encryption.
func (a *app) readOnlyBanner(c vault.Cipher) {
	hint := locales.DetailReadOnlyHint()
	if c.BlobEncrypted {
		hint = locales.DetailV2ReadOnlyHint()
	}
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Width(s.Fill), s.MaxWidth(700), s.AlignSelf(s.Center),
		s.Padding(9, 12), s.Radius(10),
		s.Background(cWarning.Alpha(0.11)),
		s.BorderWidth(1), s.BorderColor(cWarning.Alpha(0.28)),
		s.Margin(8, 28, 0, 28),
	).Children(func() {
		ui.Icon(warnSVG).Style(s.Width(15), s.Height(15), s.TextColor(cWarning), s.NoShrink(true))
		ui.Text(hint).Style(
			s.FontSize(12), s.TextColor(cTextPrimary), s.LineHeight(1.4), s.Wrap(true), s.Grow(1), s.Basis(0),
		)
	})
}

// hero is the cipher's badge, name, type/folder/host subtitle, and primary
// item actions (favorite, edit, more).
func (a *app) hero(c vault.Cipher) {
	ui.Row().Style(hero).Children(func() {
		a.cipherTile(c, 50, 13, 24, 21, true)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(cipherDisplayName(c)).Style(heroTitle)
				if c.IsOrg() {
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
						s.Padding(2, 7), s.Radius(6), s.NoShrink(true),
						s.Background(cOrgSoft),
					).Children(func() {
						ui.Icon(orgSVG).Style(s.Width(11), s.Height(11), s.TextColor(cOrg), s.NoShrink(true))
						ui.Text(func() string {
							return a.displayVault().OrganizationName(c.OrganizationID)
						}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cOrg), s.SingleLine(true))
					})
				}
			})
			ui.Text(func() string {
				v := a.displayVault()
				base := describeCipher(c, v)
				if host := primaryHost(c); host != "" {
					base += " · " + host
				}
				if a.hasMultipleAccounts() {
					if sl := a.slotForCipherTracked(c.ID); sl != nil {
						base += " · " + sl.displayLabel() + " (" + sl.host() + ")"
					}
				}
				return base
			}).Style(heroSub)
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			if c.ReadOnly() {
				ui.Row().Style(
					s.Padding(3, 9), s.Radius(99), s.NoShrink(true),
					s.Background(cInputBg), s.BorderWidth(0.5), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Text(locales.DetailReadOnlyBadge()).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
				})
				a.actionMenu(c)
				return
			}
			a.favButton(c)
			if c.CanEdit() && !c.Deleted() {
				ui.Row().Style(heroButton).Tooltip(locales.DetailEditItem()).Label(locales.DetailEditItem()).Role(ui.RoleButton).Focusable().
					OnClick(func() { a.editCipher(c) }).Children(func() {
					ui.Icon(editSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
					ui.Text(locales.DetailEdit())
				})
			} else if !c.Deleted() {
				badge := locales.DetailViewOnlyBadge()
				badgeIcon := eyeSVG
				if !c.CanViewPassword() {
					badge = locales.DetailViewOnlyHiddenBadge()
					badgeIcon = eyeOffSVG
				}
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
					s.Padding(4, 9), s.Radius(99), s.NoShrink(true),
					s.Background(cInputBg), s.BorderWidth(0.5), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Icon(badgeIcon).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(badge).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
				})
			}
			a.actionMenu(c)
		})
	})
}

// primaryHost returns the hostname of a login's first website for the hero
// subtitle, or empty when none applies.
func primaryHost(c vault.Cipher) string {
	if c.Login == nil || len(c.Login.URIs) == 0 {
		return ""
	}
	raw := strings.TrimSpace(c.Login.URIs[0].URI)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Hostname()
}

// favButton is the hero's star: a click adds the item to favorites or
// takes it out, without a menu in the way.
func (a *app) favButton(c vault.Cipher) {
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if c.Favorite {
			return favButtonOn
		}
		return favButton
	})).Tooltip(favoriteLabel(c)).Label(favoriteLabel(c)).Role(ui.RoleButton).Focusable().OnClick(func() {
		a.toggleFavorite(c)
	}).Children(func() {
		ui.Icon(func() *ui.SVG {
			if c.Favorite {
				return starFilledSVG
			}
			return starSVG
		}).Style(s.Width(14), s.Height(14))
	})
}

// itemMenu is the item's actions, shared by the hero's ⋯ button and the
// list's context menu.
func (a *app) itemMenu(c vault.Cipher, m *ui.Menu) {
	if c.ReadOnly() {
		// An unsupported type or V2 blob-encrypted item: shown, but nothing
		// that would write it back is offered.
		m.Item(readOnlyBodyFor(c)).Disabled(true)
		return
	}
	v := a.displayVaultPeek()
	if c.Deleted() {
		m.Item(locales.DetailRestore()).Disabled(!c.CanRestoreIn(v)).OnClick(func() { a.TrashCipher(c, false) })
		m.Separator()
		m.Item(locales.DetailDeleteForever()).Danger().Disabled(!c.CanDeleteIn(v)).OnClick(func() { a.deleteForever(c) })
		return
	}
	if c.Archived() {
		m.Item(locales.DetailUnarchive()).Disabled(!c.CanArchive()).OnClick(func() { a.ArchiveCipher(c, false) })
		if c.CanEdit() {
			m.Item(locales.DetailEditItem()).OnClick(func() { a.editCipher(c) })
		}
		if c.CanClone() {
			m.Item(locales.DetailCloneItem()).OnClick(func() { a.cloneCipher(c) })
		} else {
			m.Item(locales.DetailCloneItem()).Disabled(true)
		}
		a.moveFolderSubmenu(m, []string{c.ID}, c.FolderID, true)
		m.Separator()
		m.Item(locales.DetailMoveToTrash()).Danger().Disabled(!c.CanDeleteIn(v)).OnClick(func() { a.TrashCipher(c, true) })
		m.Item(locales.DetailDeleteForever()).Danger().Disabled(!c.CanDeleteIn(v)).OnClick(func() { a.deleteForever(c) })
		return
	}
	if c.CanEdit() {
		m.Item(locales.DetailEditItem()).OnClick(func() { a.editCipher(c) })
	}
	if c.CanClone() {
		m.Item(locales.DetailCloneItem()).OnClick(func() { a.cloneCipher(c) })
	} else {
		m.Item(locales.DetailCloneItem()).Disabled(true)
	}
	a.moveFolderSubmenu(m, []string{c.ID}, c.FolderID, true)
	if c.IsOrg() {
		if c.CanAssignCollectionsIn(v) {
			m.Item(locales.DetailAssignCollections()).OnClick(func() { a.openAssignCollections(c) })
		}
	} else if len(v.WritableOrganizations()) > 0 {
		m.Item(locales.DetailMoveToOrg()).OnClick(func() { a.openShareDialog([]string{c.ID}) })
	}
	if c.CanEdit() {
		m.Item(locales.DetailAddAttachment()).OnClick(func() { a.attachFileToCipher(c) })
	}
	m.Item(locales.DetailArchive()).Disabled(!c.CanArchive()).OnClick(func() { a.ArchiveCipher(c, true) })
	m.Separator()
	m.Item(locales.DetailMoveToTrash()).Danger().Disabled(!c.CanDeleteIn(v)).OnClick(func() { a.TrashCipher(c, true) })
}

func (a *app) actionMenu(c vault.Cipher) {
	ui.Box().Style(heroIconButton, s.NoShrink(true)).Tooltip(locales.DetailMoreActions()).Label(locales.DetailMoreActions()).
		Role(ui.RoleButton).Focusable().
		PopoverMenuButton(func(m *ui.Menu) {
			a.itemMenu(c, m)
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
		}).Children(func() {
		ui.Icon(moreSVG).Style(s.Width(14), s.Height(14))
	})
}

// fieldCard is the cipher's own fields, in the primary elevated card.
func (a *app) fieldCard(c vault.Cipher) {
	rows := a.cardRows(c)
	if len(rows) == 0 {
		return
	}
	a.card(rows)
}

// card lays rows out in one elevated card, each row following 1Password's
// interaction model: clean at rest, showing the primary cue ("Copy" or "Open")
// on hover with the entire span from the left edge through the cue clickable,
// and an optional dropdown ("▾") to its right when extra actions exist.
func (a *app) card(rows []detailRow) {
	ui.Column().Style(fieldCard).Children(func() {
		for i, row := range rows {
			style := cardRow
			if i == 0 {
				style = cardRowFirst
			}
			a.renderDetailRow(row, style)
		}
	})
}

func (a *app) renderDetailRow(row detailRow, rowStyle s.Attr) {
	flashing := ui.NewSignal(false)
	flashSeq := 0
	alive := ui.NewSignal(true)
	ui.OnCleanup(func() { alive.Set(false) })

	triggerPrimary := func() {
		if row.primary == nil {
			return
		}
		row.primary.do()
		flashSeq++
		seq := flashSeq
		flashing.Set(true)
		ui.Current().After(220*time.Millisecond, func() {
			if alive.Peek() && flashSeq == seq {
				flashing.Set(false)
			}
		})
	}

	hasMore := len(row.more) > 0

	ui.Row().Group().Style(rowStyle).Children(func() {
		// Adornment sits flush right at rest and fades out on hover when the
		// row has a primary action, so every row aligns cleanly without shift.
		if row.adorn != nil {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if flashing.Get() {
					return s.Of(rowAdornAbs, s.Opacity(0))
				}
				if row.primary != nil {
					return rowAdornAbsHover
				}
				return rowAdornAbs
			})).Children(func() {
				row.adorn(a)
			})
		}

		// Primary clickable span: full height from the far left edge through
		// the right edge of the Copy/Open cap, highlighting as one unit.
		hit := ui.Row()
		if row.primary != nil {
			hit.Style(s.Dynamic(func() s.Attr {
				if flashing.Get() {
					return rowPrimaryFlash
				}
				return rowPrimaryHit
			}), s.Cursor(s.CursorPointer)).
				Role(ui.RoleButton).
				Label(row.primary.label).
				Focusable().
				OnClick(triggerPrimary)
		} else {
			hit.Style(rowPrimaryStatic)
		}
		hit.Children(func() {
			ui.Column().Style(rowContentCol).Children(func() {
				if row.label != "" {
					ui.Text(row.label).Style(fieldLabel)
				}
				row.value(a)
			})
			if row.primary != nil {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					if flashing.Get() {
						return rowCueCapFlash
					}
					return rowCueCap
				})).Children(func() {
					ui.Text(row.primary.cue)
				})
			}
		})

		// Optional full-height dropdown button flush top/right/bottom with its
		// own independent hover highlight.
		if hasMore {
			subject := row.moreSubject
			if subject == "" {
				subject = row.label
			}
			ui.Box().Style(rowMoreBtn).
				Role(ui.RoleButton).
				Label(locales.DetailMoreOptionsFor(subject)).
				Tooltip(locales.DetailMoreOptions()).
				Focusable().
				PopoverMenuButton(func(m *ui.Menu) {
					for _, act := range row.more {
						item := m.Item(act.label()).OnClick(act.do)
						if act.danger {
							item.Danger()
						}
					}
				}, ui.PopoverMenuButtonOptions{
					Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
				}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(13), s.Height(13))
			})
		}
	})
}

// looseFields renders each secondary group (websites, custom fields, notes)
// as its own full-width elevated card.
func (a *app) looseFields(c vault.Cipher) {
	if c.Login != nil {
		if uris := a.uriRows(c); len(uris) > 0 {
			a.card(uris)
		}
	}
	if custom := a.customRows(c); len(custom) > 0 {
		a.card(custom)
	}
	if c.IsOrg() {
		a.orgCollectionsCard(c)
	}
	if notes := a.notesRows(c); len(notes) > 0 {
		a.card(notes)
	}
	if atts := a.attachmentRows(c); len(atts) > 0 {
		a.card(atts)
	}
}

// orgCollectionsCard displays the organization badge and shared collection
// chips for an organization cipher, with a quick Collections… action when
// the user has permission to update assignments.
func (a *app) orgCollectionsCard(c vault.Cipher) {
	ui.Column().Style(fieldCard, s.Padding(12, 16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text(locales.DetailOrgCollections()).Style(fieldLabel)
			ui.Show(func() bool {
				return !c.Deleted() && c.CanAssignCollectionsIn(a.vault.Get())
			}, func() {
				ui.Row().Style(
					s.Padding(3, 9), s.Radius(7), s.NoShrink(true),
					s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
					s.Hover(s.Background(cHoverBg)), uiColorFast, s.Cursor(s.CursorPointer),
				).Role(ui.RoleButton).Label(locales.DetailAssignCollections()).Focusable().
					OnClick(func() { a.openAssignCollections(c) }).
					Children(func() {
						ui.Text(locales.DetailAssignCollections()).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
					})
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
				s.Padding(4, 9), s.Radius(7), s.Background(cOrgSoft), s.NoShrink(true),
			).Children(func() {
				ui.Icon(orgSVG).Style(s.Width(12), s.Height(12), s.TextColor(cOrg), s.NoShrink(true))
				ui.Text(func() string {
					return a.vault.Get().OrganizationName(c.OrganizationID)
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cOrg), s.SingleLine(true))
			})
			for _, cid := range c.CollectionIDs {
				colID := cid
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
					s.Padding(4, 8), s.Radius(7), s.NoShrink(true),
					s.Background(cInputBg), s.BorderWidth(0.5), s.BorderColor(cCardBorder),
					s.Hover(s.Background(cHoverBg)), uiColorFast, s.Cursor(s.CursorPointer),
				).Role(ui.RoleButton).Label(func() string {
					return a.vault.Get().CollectionName(colID)
				}).Focusable().OnClick(func() {
					if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive {
						a.scope.Set(vault.ScopeAll)
					}
					a.folder.Set("")
					a.collection.Set(colID)
					if a.vaultFilter.Peek() == vault.VaultPersonal {
						a.vaultFilter.Set(c.OrganizationID)
					}
				}).Children(func() {
					ui.Icon(collectionSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(func() string {
						if name := a.vault.Get().CollectionName(colID); name != "" {
							return name
						}
						return colID
					}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
				})
			}
		})
	})
}

// meta is the quiet metadata footer at the bottom of the detail pane.
func (a *app) meta(c vault.Cipher) {
	ui.Row().Style(metaBar).Children(func() {
		ui.Text(func() string {
			return locales.DetailEditedAndCreated(stamp(c.UpdatedAt), stamp(c.CreatedAt))
		}).Style(metaText)
		if c.ArchivedAt != nil {
			ui.Text(locales.DetailArchivedDate(stamp(*c.ArchivedAt))).Style(metaText)
		}
		if c.Login != nil && !c.Login.PasswordRevisionDate.IsZero() {
			ui.Text(locales.DetailPasswordChanged(stamp(c.Login.PasswordRevisionDate))).Style(metaText)
		}
		if len(c.PasswordHistory) > 0 && c.CanViewPassword() {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
				s.Padding(2, 7), s.Radius(6),
				s.TextColor(cAccent), s.Background(cAccentSoft),
				s.Hover(s.Background(cAccent.Alpha(0.18))),
				s.Cursor(s.CursorPointer), s.NoShrink(true),
			).Role(ui.RoleButton).Label(locales.DetailPasswordHistory(len(c.PasswordHistory))).Focusable().
				OnClick(func() { a.openPasswordHistory(c) }).
				Children(func() {
					ui.Icon(historySVG).Style(s.Width(11), s.Height(11))
					ui.Text(locales.DetailPasswordHistory(len(c.PasswordHistory))).Style(s.FontSize(11), s.FontWeight(s.Medium))
				})
		}
		if c.IsOrg() && c.CanEdit() && !c.CanDeleteIn(a.vault.Peek()) {
			ui.Text(locales.DetailDeleteRestricted()).Style(metaText)
		}
	})
}

// stamp writes a time as the detail pane shows it: the date in the
// language the app shows, in the user's formats.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return i18n.FormatDate(i18n.Locale(), t, i18n.DateOptions{Date: i18n.MediumStyle})
}

// clock writes a time as a sync status shows it: the hour and the minute,
// in the language and the clock the user's formats ask for.
func clock(t time.Time) string {
	return i18n.FormatDate(i18n.Locale(), t, i18n.DateOptions{Skeleton: "jm"})
}

// masked is a secret as dots, of the same length. Repeat counts runes, so a
// secret of characters outside ASCII still gets one dot each.
func masked(secret string) string {
	return strings.Repeat("•", utf8RuneCount(secret))
}
