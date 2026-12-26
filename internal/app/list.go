package app

import (
	"fmt"
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The types the category dropdown offers, in its order: every type first,
// then each of them. Their names come from the app's catalogs.
var categoryKinds = []vault.CipherType{
	0,
	vault.TypeLogin,
	vault.TypeCard,
	vault.TypeNote,
	vault.TypeIdentity,
	vault.TypeSSHKey,
	vault.TypeBankAccount,
	vault.TypeDriversLicense,
	vault.TypePassport,
}

// categoryLabel is a type as the category dropdown names it.
func categoryLabel(k vault.CipherType) string {
	if k == 0 {
		return locales.ListCategoryAll()
	}
	return typeGroupLabel(k)
}

// categoryShortLabel is a type as the dropdown's button names it, in a
// word: "All" for every type, "Notes" for secure notes.
func categoryShortLabel(k vault.CipherType) string {
	switch k {
	case 0:
		return locales.ListCategoryAllShort()
	case vault.TypeNote:
		return locales.TypeNotes()
	}
	return typeGroupLabel(k)
}

var sortOptions = []vault.SortBy{
	vault.SortDefault,
	vault.SortNameAsc,
	vault.SortNameDesc,
	vault.SortUpdatedDesc,
	vault.SortCreatedDesc,
}

func sortOptionLabel(by vault.SortBy) string {
	switch by {
	case vault.SortNameAsc:
		return locales.SortNameAsc()
	case vault.SortNameDesc:
		return locales.SortNameDesc()
	case vault.SortUpdatedDesc:
		return locales.SortUpdatedDesc()
	case vault.SortCreatedDesc:
		return locales.SortCreatedDesc()
	}
	return locales.SortDefault()
}

// items is the second column: a compact toolbar with an expandable search
// icon on the left and sort + category controls on the right, over the
// matching list.
func (a *app) items() {
	ui.Column().Style(column).Children(func() {
		ui.Row().Style(listToolbar).Children(func() {
			a.listSearchControl()
			a.sortDropdown()
			a.categoryDropdown()
		})
		a.collectionBanner()
		a.archiveBanner()
		a.trashBanner()
		a.itemList()
	})
}

func (a *app) sortDropdown() {
	trigger := ui.Box().Style(s.Dynamic(func() s.Attr {
		if a.sortBy.Get() != vault.SortDefault {
			return s.Of(listSearchBtn, s.Background(cAccentSoft), s.TextColor(cAccent))
		}
		return listSearchBtn
	})).
		Role(ui.RoleButton).
		Label(locales.ListSortLabel()).
		Tooltip(locales.ListSortLabel()).
		Focusable().
		OnClick(func() { a.sortMenuOpen.Set(!a.sortMenuOpen.Peek()) }).
		Children(func() {
			ui.Icon(sortSVG).Style(s.Width(13), s.Height(13))
		})
	ui.Popover(trigger, a.sortMenuOpen, a.sortMenu, ui.Placement{
		Side:   ui.SideBottom,
		Align:  s.End,
		Offset: 6,
	})
}

func (a *app) sortMenu(panel ui.Element) {
	panel.Style(catPanel, s.MinWidth(176))
	ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
		for _, opt := range sortOptions {
			chosen := func() bool { return a.sortBy.Get() == opt }
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(sortOptionLabel(opt)).Focusable().OnClick(func() {
				a.setSortPreference(opt)
				a.sortMenuOpen.Set(false)
			}).Children(func() {
				ui.Text(sortOptionLabel(opt)).Style(s.Grow(1), s.SingleLine(true))
			})
		}
	})
}

// collectionBanner shows the active collection's path and permission pill at
// the top of the list when browsing a shared collection.
func (a *app) collectionBanner() {
	ui.Show(func() bool {
		cid := a.collection.Get()
		if cid == "" {
			return false
		}
		_, ok := a.vault.Get().CollectionByID(cid)
		return ok
	}, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8),
			s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
			s.Background(cDetailBg),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				ui.Icon(collectionSVG).Style(s.Width(12), s.Height(12), s.TextColor(cOrg), s.NoShrink(true))
				ui.Text(func() string {
					v := a.vault.Get()
					col, ok := v.CollectionByID(a.collection.Get())
					if !ok {
						return ""
					}
					if org := v.OrganizationName(col.OrganizationID); org != "" {
						return org + " / " + col.Name
					}
					return col.Name
				}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
			})
			ui.Row().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(2, 7), s.Radius(99), s.NoShrink(true))
				col, ok := a.vault.Get().CollectionByID(a.collection.Get())
				if !ok {
					return base
				}
				switch {
				case col.Manage:
					return s.Of(base, s.Background(cOrgSoft))
				case !col.ReadOnly:
					return s.Of(base, s.Background(cAccentSoft))
				default:
					return s.Of(base, s.Background(cInputBg), s.BorderWidth(0.5), s.BorderColor(cCardBorder))
				}
			})).Children(func() {
				ui.Text(func() string {
					col, ok := a.vault.Get().CollectionByID(a.collection.Get())
					if !ok {
						return ""
					}
					return collectionPermLabel(col)
				}).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.Dynamic(func() s.Attr {
					col, ok := a.vault.Get().CollectionByID(a.collection.Get())
					if !ok {
						return s.TextColor(cTextMuted)
					}
					switch {
					case col.Manage:
						return s.TextColor(cOrg)
					case !col.ReadOnly:
						return s.TextColor(cAccent)
					default:
						return s.TextColor(cTextSecondary)
					}
				}))
			})
		})
	})
}

func collectionPermLabel(col vault.Collection) string {
	switch {
	case col.Manage:
		return locales.CollectionPermManage()
	case col.ReadOnly && col.HidePasswords:
		return locales.DetailViewOnlyHiddenBadge()
	case col.ReadOnly:
		return locales.CollectionPermReadOnly()
	case col.HidePasswords:
		return locales.CollectionPermEdit() + " · " + locales.CollectionPermHidden()
	default:
		return locales.CollectionPermEdit()
	}
}

// archiveBanner shows the archive count and quiet context while viewing the
// Archive scope. Archived items stay preserved and are never bulk-emptied.
func (a *app) archiveBanner() {
	ui.Show(func() bool {
		return a.scope.Get() == vault.ScopeArchive &&
			a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: vault.ScopeArchive}) > 0
	}, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
			s.Background(cDetailBg),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Icon(archiveSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(func() string {
					return fmt.Sprintf("%s (%d)", locales.RailArchive(), a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: vault.ScopeArchive}))
				}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
			})
		})
	})
}

// trashBanner shows an "Empty trash" action bar at the top of the list while
// viewing the Trash scope with at least one trashed item.
func (a *app) trashBanner() {
	ui.Show(func() bool {
		return a.scope.Get() == vault.ScopeTrash &&
			a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: vault.ScopeTrash}) > 0
	}, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
			s.Background(cDetailBg),
		).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("%s (%d)", locales.RailTrash(), a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: vault.ScopeTrash}))
			}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
			ui.Row().Style(
				s.Padding(3, 9), s.Radius(6),
				s.FontSize(11.5), s.FontWeight(s.Semibold),
				s.TextColor(cDanger), s.Background(cDanger.Alpha(0.10)),
				s.Hover(s.Background(cDanger.Alpha(0.18))),
				s.Cursor(s.CursorPointer), uiColorFast,
			).Role(ui.RoleButton).Label(locales.TrashEmptyButton()).Focusable().
				OnClick(a.emptyTrash).
				Children(func() { ui.Text(locales.TrashEmptyButton()) })
		})
	})
}

// listSearchControl starts as a compact search icon button and morphs smoothly
// into a scoped filter input when clicked.
func (a *app) listSearchControl() {
	expanded := func() bool {
		return a.listSearchOpen.Get() || a.query.Get() != ""
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return !expanded() }, func() {
			ui.Box().Style(listSearchBtn).
				Role(ui.RoleButton).
				Label(locales.ListFilterItems()).
				Tooltip(locales.ListFilterItems()).
				Focusable().
				OnClick(func() { a.listSearchOpen.Set(true) }).
				Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13))
				})
		})
		ui.Show(expanded, func() {
			ui.Box().Style(listSearchWrap).Children(func() {
				ui.TextInput(a.query).
					Placeholder(locales.ListFilterPlaceholder()).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							a.query.Set("")
							a.listSearchOpen.Set(false)
							return true
						}
						return false
					}).
					Label(locales.ListFilterLabel()).
					AutoFocus().
					OnFocus(func(focused bool) {
						if !focused && a.query.Peek() == "" {
							a.listSearchOpen.Set(false)
						}
					}).
					Style(listSearchField)
				ui.Box().Style(s.Position(s.Absolute), s.Left(9), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(searchSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent))
				})
				ui.Box().Style(listSearchClose).
					Role(ui.RoleButton).
					Label(locales.ListCloseFilter()).
					Tooltip(locales.ListCloseFilter()).
					Focusable().
					OnClick(func() {
						a.query.Set("")
						a.listSearchOpen.Set(false)
					}).Children(func() {
					ui.Icon(closeSVG).Style(s.Width(11), s.Height(11))
				})
			})
		})
	})
}

// categoryDropdown filters the current scope/folder by item type from the
// right side of the middle column's toolbar.
func (a *app) categoryDropdown() {
	trigger := ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.kind.Get() != 0 {
			return catTriggerOn
		}
		return catTrigger
	})).
		Role(ui.RoleButton).
		Label(locales.ListFilterByCategory()).
		Tooltip(locales.ListFilterByCategory()).
		Focusable().
		OnClick(func() { a.categoryMenuOpen.Set(!a.categoryMenuOpen.Peek()) }).
		Children(func() {
			ui.Icon(func() *ui.SVG { return theme.TypeIcon(a.kind.Get()) }).
				Style(s.Width(13), s.Height(13), s.NoShrink(true))
			ui.Text(func() string { return categoryShortLabel(a.kind.Get()) }).Style(catTriggerLabel)
			ui.Icon(chevronSVG).Style(
				s.Width(10), s.Height(10), s.NoShrink(true),
				s.Rotate(func() float32 {
					if a.categoryMenuOpen.Get() {
						return 180
					}
					return 0
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
			)
		})
	ui.Popover(trigger, a.categoryMenuOpen, a.categoryMenu, ui.Placement{
		Side:   ui.SideBottom,
		Align:  s.End,
		Offset: 6,
	})
}

func (a *app) categoryMenu(panel ui.Element) {
	panel.Style(catPanel)
	ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
		for _, kind := range categoryKinds {
			chosen := func() bool { return a.kind.Get() == kind }
			count := func() int {
				return a.vault.Get().Count(vault.Filter{
					Vault:      a.vaultFilter.Get(),
					Scope:      a.scope.Get(),
					Folder:     a.folder.Get(),
					Collection: a.collection.Get(),
					Type:       kind,
				})
			}
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(categoryLabel(kind)).Focusable().OnClick(func() {
				a.kind.Set(kind)
				a.clearMultiSelection()
				a.selected.Set("")
				a.categoryMenuOpen.Set(false)
			}).Children(func() {
				ui.Icon(theme.TypeIcon(kind)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
					if chosen() {
						return cAccent
					}
					return cTextMuted
				}))
				ui.Text(categoryLabel(kind)).Style(s.Grow(1), s.SingleLine(true))
				ui.Show(func() bool { return count() > 0 }, func() {
					ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
						if chosen() {
							return railCountOn
						}
						return railCount
					}))
				})
			})
		}
	})
}

// itemList shows the ciphers the filter leaves, the chosen one tinted, or
// says there are none.
func (a *app) itemList() {
	ui.Box().Style(listBox).Children(func() {
		found := func() bool { return len(a.shown.Get()) > 0 }
		ui.Show(found, func() {
			ui.List(a.shown, func(c vault.Cipher) string { return c.ID }, a.itemRow).
				Select(a.selected).
				SelectMany(a.selectedMany).
				MenuKeepsSelection().
				DragRows(func(rows []int) any {
					items := a.shown.Peek()
					ids := make([]string, 0, len(rows))
					for _, idx := range rows {
						if idx >= 0 && idx < len(items) && !items[idx].Deleted() {
							ids = append(ids, items[idx].ID)
						}
					}
					if len(ids) == 0 {
						return nil
					}
					return cipherDragPayload{IDs: ids}
				}).
				DragLabel(func(rows []int) string {
					if len(rows) > 1 {
						return locales.DragMoveCount(len(rows))
					}
					items := a.shown.Peek()
					if len(rows) == 1 && rows[0] >= 0 && rows[0] < len(items) {
						return cipherDisplayName(items[rows[0]])
					}
					return ""
				}).
				RowLabel(cipherDisplayName).
				RowStyle(s.Of(s.Padding(0), s.Margin(1, 0), s.Radius(8))).
				SelectionColor(s.Transparent).
				OnActivate(func(c vault.Cipher) {
					if c.CanEdit() {
						a.editCipher(c)
					}
				}).
				Style(s.Grow(1), s.Background(s.Transparent))
		})
		ui.Show(func() bool { return !found() }, func() {
			ui.Column().Style(emptyState).Children(func() {
				ui.Icon(noMatchSVG).Style(s.Width(28), s.Height(28), s.TextColor(cTextMuted))
				ui.Text(locales.ListNoMatches()).Style(mutedText)
			})
		})
	})
}

// favoriteLabel is the star button's word and accessible name for c.
func favoriteLabel(c vault.Cipher) string {
	if c.Favorite {
		return locales.DetailFavRemove()
	}
	return locales.DetailFavAdd()
}

// itemRow is one cipher in the list: its monogram or tinted type tile, name,
// subtitle, and quick favorite toggle.
func (a *app) itemRow(c vault.Cipher, r ui.ListRow) {
	ui.Row().Group().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowOn
		}
		return rowBase
	})).ContextMenu(func(m *ui.Menu) {
		ids := a.contextTargetIDs(c)
		if len(ids) > 1 {
			a.bulkContextMenu(ids, m)
			return
		}
		a.itemMenu(c, m)
	}).Children(func() {
		a.cipherTile(c, 32, 8, 15, 13, false)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(cipherDisplayName(c)).Style(rowName, s.Grow(1), s.Basis(0))
				if !c.CanViewPassword() {
					ui.Icon(eyeOffSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true)).Tooltip(locales.DetailHiddenByOrg())
				}
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Text(c.Subtitle()).Style(rowSub, s.Grow(1), s.Basis(0))
				if c.IsOrg() {
					ui.Show(func() bool {
						return a.vaultFilter.Get() == "" && a.collection.Get() == ""
					}, func() {
						ui.Row().Style(
							s.Padding(1, 5), s.Radius(4), s.NoShrink(true),
							s.Background(cOrgSoft),
						).Children(func() {
							ui.Text(func() string {
								return a.displayVault().OrganizationName(c.OrganizationID)
							}).Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(cOrg), s.SingleLine(true))
						})
					})
				}
				ui.Show(a.isMergedView, func() {
					if sl := a.slotForCipher(c.ID); sl != nil {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()))
							ui.Text(sl.displayLabel()).Style(s.FontSize(10), s.TextColor(cTextMuted), s.SingleLine(true))
						})
					}
				})
			})
		})
		if !c.ReadOnly() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if c.Favorite {
					return rowStar
				}
				return rowStarIdle
			})).Tooltip(favoriteLabel(c)).Label(favoriteLabel(c)).Role(ui.RoleButton).Focusable().OnClick(func() {
				a.toggleFavorite(c)
			}).Children(func() {
				if c.Favorite {
					ui.Icon(starFilledSVG).Style(s.Width(12), s.Height(12), s.TextColor(cWarning))
				} else {
					ui.Icon(starSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted))
				}
			})
		}
	})
}
