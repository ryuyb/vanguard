package app

import (
	"fmt"
	"strings"
	"time"

	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rail is the first column: an optional Account/Vault Switcher (when multiple
// accounts are signed in or the active account belongs to organizations), the
// vault's sections, organizations & shared collections tree, personal folder
// tree, and pinned Send + Trash footer.
func (a *app) rail() {
	hasOrgs := func() bool { return len(a.displayVault().ActiveOrganizations()) > 0 }
	showSwitcher := func() bool { return a.hasMultipleAccounts() || hasOrgs() }

	ui.Column().Style(rail).Children(func() {
		ui.Show(showSwitcher, func() {
			a.vaultSwitcher()
		})

		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(railSectionRow, s.PaddingTop(8)).Children(func() {
					ui.Text(strings.ToUpper(locales.RailVault())).Style(railSectionText)
				})
				a.railEntry(vault.ScopeAll, locales.RailAllItems())
				a.railEntry(vault.ScopeFavorites, locales.RailFavorites())
				a.railWatchtowerEntry()

				ui.Show(a.isMergedView, func() {
					a.mergedAccountsRailSections()
				})

				ui.Show(func() bool { return !a.isMergedView() }, func() {
					ui.Show(func() bool {
						return hasOrgs() && a.vaultFilter.Get() != vault.VaultPersonal
					}, func() {
						a.orgsSection()
					})

					// The Folders section shows even while it is empty, so a new
					// vault can make its first one.
					ui.Row().Style(railSectionRow).Children(func() {
						ui.Text(strings.ToUpper(locales.RailFolders())).Style(railSectionText)
						a.railButton(locales.RailNewFolder(), plusSVG, a.newFolder)
					})
					ui.Column().Style(railTree).Children(func() {
						ui.For(func() []vault.FolderNode { return a.displayVault().FolderTree() }, func(n vault.FolderNode) string {
							return n.Folder.ID
						}, func(n vault.FolderNode) {
							a.folderBranch(n)
						})
						a.noFolderEntry()
					})
				})
			})
		})

		ui.Box().Style(s.Height(1), s.Margin(8, 12, 6, 12), s.Background(cDivider))
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text(strings.ToUpper(locales.GeneratorRailTools())).Style(railSectionText)
		})
		a.railGeneratorEntry()
		a.railSendEntry()
		a.railEntry(vault.ScopeArchive, locales.RailArchive())
		a.railEntry(vault.ScopeTrash, locales.RailTrash())
	})
}

// railGeneratorEntry is the pinned Password generator entry in the sidebar's
// bottom Tools area. It opens the standalone generator page in the main window
// without changing the vault's filters or selection.
func (a *app) railGeneratorEntry() {
	chosen := func() bool { return a.generatorOpen.Get() }
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).Role(ui.RoleButton).Label(locales.GeneratorTitle()).Focusable().
		OnClick(func() {
			if a.generatorOpen.Peek() {
				a.closeGeneratorPage()
			} else {
				a.openGeneratorPage()
			}
		}).Children(func() {
		ui.Icon(generatorDiceSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(locales.GeneratorTitle()).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
	})
}

// mergedAccountsRailSections renders per-account collapsible sections in the
// rail while browsing All unlocked accounts, plus a quiet Locked Accounts list
// at the bottom for one-click unlock.
func (a *app) mergedAccountsRailSections() {
	ui.For(func() []*accountSlot { return a.unlockedSlots() }, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
		slotID := sl.ID
		collapsed := func() bool { return a.collapsedAccounts.Has(slotID) }
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Grow(1), s.Basis(0)).
				Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
				OnClick(func() { a.switchAccount(slotID) }).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color()), s.NoShrink(true))
				ui.Text(sl.displayLabel()).Style(railSectionText, s.TextColor(cTextSecondary), s.SingleLine(true))
			})
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
				OnClick(func() { a.collapsedAccounts.Toggle(slotID) }).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted),
					s.Rotate(func() float32 {
						if collapsed() {
							return -90
						}
						return 0
					}),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
				)
			})
		})

		ui.Show(func() bool { return !collapsed() }, func() {
			ui.Column().Style(railTree).Children(func() {
				ui.For(func() []vault.Organization { return sl.Vault.Get().ActiveOrganizations() }, func(o vault.Organization) string {
					return o.ID
				}, func(o vault.Organization) {
					a.orgGroupForVault(o, func() vault.Vault { return sl.Vault.Get() }, func() bool { return false })
				})
				ui.For(func() []vault.FolderNode { return sl.Vault.Get().FolderTree() }, func(n vault.FolderNode) string {
					return n.Folder.ID
				}, func(n vault.FolderNode) {
					a.folderBranch(n)
				})
			})
		})
	})

	ui.Show(func() bool { return len(a.lockedSlots()) > 0 }, func() {
		ui.Row().Style(railSectionRow).Children(func() {
			ui.Text(strings.ToUpper(locales.AccountLockedSection())).Style(railSectionText)
		})
		ui.Column().Style(railTree).Children(func() {
			ui.For(func() []*accountSlot { return a.lockedSlots() }, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
				slotID := sl.ID
				ui.Row().Style(railItem).Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
					OnClick(func() { a.switchAccount(slotID) }).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(sl.color().Alpha(0.55)), s.NoShrink(true))
					ui.Text(sl.displayLabel()).Style(railLabel, s.TextColor(cTextMuted), s.Grow(1), s.Basis(0), s.SingleLine(true))
					ui.Icon(lockSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
				})
			})
		})
	})
}

// vaultSwitcher is the Scheme 1 context selector at the top of the rail:
// switches between All unlocked accounts, individual signed-in accounts (and
// their organizations), and "+ Add account…". When only one account is signed
// in, it acts as the organization vault switcher.
func (a *app) vaultSwitcher() {
	trigger := ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Height(36), s.Padding(0, 9), s.Margin(4, 8, 4, 8), s.Radius(9),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.5))),
		uiColorFast,
	).Role(ui.RoleButton).Label(locales.RailSwitchVault()).Tooltip(locales.RailSwitchVault()).Focusable().
		OnClick(func() { a.vaultMenuOpen.Set(!a.vaultMenuOpen.Peek()) }).
		Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Width(20), s.Height(20), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
				if a.hasMultipleAccounts() {
					if a.isMergedView() {
						return s.Of(base, s.Background(cAccentSoft))
					}
					if sl := a.activeSlotTracked(); sl != nil {
						return s.Of(base, s.Background(sl.color().Alpha(0.16)))
					}
				}
				switch a.vaultFilter.Get() {
				case "":
					return s.Of(base, s.Background(cAccentSoft))
				case vault.VaultPersonal:
					return s.Of(base, s.Background(cSuccessSoft))
				default:
					return s.Of(base, s.Background(cOrgSoft))
				}
			})).Children(func() {
				ui.Icon(func() *ui.SVG {
					if a.hasMultipleAccounts() {
						if a.isMergedView() {
							return theme.AllIcon
						}
						return theme.IdentityIcon
					}
					switch a.vaultFilter.Get() {
					case "":
						return theme.AllIcon
					case vault.VaultPersonal:
						return theme.IdentityIcon
					default:
						return orgSVG
					}
				}).Style(s.Width(12), s.Height(12), s.Dynamic(func() s.Attr {
					if a.hasMultipleAccounts() {
						if a.isMergedView() {
							return s.TextColor(cAccent)
						}
						if sl := a.activeSlotTracked(); sl != nil {
							return s.TextColor(sl.color())
						}
					}
					switch a.vaultFilter.Get() {
					case "":
						return s.TextColor(cAccent)
					case vault.VaultPersonal:
						return s.TextColor(cSuccess)
					default:
						return s.TextColor(cOrg)
					}
				}))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(0)).Children(func() {
				ui.Text(func() string {
					if a.hasMultipleAccounts() {
						if a.isMergedView() {
							return locales.AccountAllCount(len(a.unlockedSlots()))
						}
						if sl := a.activeSlotTracked(); sl != nil {
							if vf := a.vaultFilter.Get(); vf != "" && vf != vault.VaultPersonal {
								if name := sl.Vault.Get().OrganizationName(vf); name != "" {
									return sl.displayLabel() + " · " + name
								}
							}
							return sl.displayLabel()
						}
					}
					vf := a.vaultFilter.Get()
					switch vf {
					case "":
						return locales.RailAllVaults()
					case vault.VaultPersonal:
						return locales.RailMyVault()
					default:
						if name := a.displayVault().OrganizationName(vf); name != "" {
							return name
						}
						return locales.RailAllVaults()
					}
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
				ui.Show(a.hasMultipleAccounts, func() {
					ui.Text(func() string {
						if a.isMergedView() {
							return locales.AccountServersCount(len(a.slots))
						}
						if sl := a.activeSlotTracked(); sl != nil {
							return sl.host()
						}
						return ""
					}).Style(s.FontSize(10), s.TextColor(cTextMuted), s.SingleLine(true))
				})
			})
			ui.Icon(chevronsUpDownSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
		})

	ui.Popover(trigger, a.vaultMenuOpen, a.vaultSwitcherMenu, ui.Placement{
		Side:       ui.SideBottom,
		Align:      s.Start,
		Offset:     5,
		MatchWidth: true,
	})
}

func (a *app) vaultSwitcherMenu(panel ui.Element) {
	panel.Style(catPanel, s.MinWidth(236))
	selectVault := func(vf string) {
		a.leaveWatchtower()
		a.closeGeneratorPage()
		a.vaultFilter.Set(vf)
		a.collection.Set("")
		a.folder.Set("")
		if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			a.scope.Set(vault.ScopeAll)
		}
		a.clearMultiSelection()
		a.selected.Set("")
		a.vaultMenuOpen.Set(false)
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		if a.hasMultipleAccounts() {
			// Merged "All unlocked accounts" row.
			mergedOn := a.isMergedView
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if mergedOn() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(locales.AccountAllTitle()).Focusable().
				OnClick(func() { a.selectAllAccounts() }).Children(func() {
				ui.Icon(theme.AllIcon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(cAccent))
				ui.Text(locales.AccountAllTitle()).Style(s.Grow(1), s.Basis(0), s.SingleLine(true))
				ui.Text(func() string {
					return fmt.Sprint(a.mergedUnlockedVaultTracked().Count(vault.Filter{Scope: vault.ScopeAll}))
				}).Style(railCount)
			})

			ui.Box().Style(s.Height(1), s.Margin(4, 6), s.Background(cDivider))

			// Each signed-in account (with lock/unlock indicator and nested orgs).
			ui.For(func() []*accountSlot {
				a.accountsRev.Get()
				return a.slots
			}, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
				slotID := sl.ID
				chosen := func() bool {
					return !a.isMergedView() && a.activeAccountID.Get() == slotID && a.vaultFilter.Get() == ""
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if chosen() {
							return catItemOn
						}
						return catItem
					})).Role(ui.RoleButton).Label(sl.displayLabel()).Focusable().
						OnClick(func() { a.switchAccount(slotID) }).Children(func() {
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(sl.color()), s.NoShrink(true))
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(0)).Children(func() {
							ui.Text(sl.displayLabel()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
							ui.Text(sl.host()).Style(s.FontSize(10.5), s.TextColor(cTextMuted), s.SingleLine(true))
						})
						ui.Show(sl.Locked.Get, func() {
							ui.Icon(lockSVG).Style(s.Width(12), s.Height(12), s.TextColor(cWarning), s.NoShrink(true))
						})
						ui.Show(func() bool { return !sl.Locked.Get() }, func() {
							ui.Box().Style(railAction).Tooltip(locales.MenuLockNow()).Label(locales.MenuLockNow()).Role(ui.RoleButton).Focusable().
								OnClick(func() { a.lockSlot(sl) }).Children(func() {
								ui.Icon(lockSVG).Style(s.Width(11), s.Height(11))
							})
						})
					})

					// Nested organizations under this unlocked account.
					ui.Show(func() bool { return !sl.Locked.Get() && len(sl.Vault.Get().ActiveOrganizations()) > 0 }, func() {
						ui.For(func() []vault.Organization { return sl.Vault.Get().ActiveOrganizations() }, func(o vault.Organization) string {
							return o.ID
						}, func(o vault.Organization) {
							orgID := o.ID
							orgChosen := func() bool {
								return !a.isMergedView() && a.activeAccountID.Get() == slotID && a.vaultFilter.Get() == orgID
							}
							ui.Row().Style(s.Dynamic(func() s.Attr {
								if orgChosen() {
									return s.Of(catItemOn, s.PaddingLeft(24))
								}
								return s.Of(catItem, s.PaddingLeft(24))
							})).Role(ui.RoleButton).Label(o.Name).Focusable().
								OnClick(func() {
									a.switchAccount(slotID)
									selectVault(orgID)
								}).Children(func() {
								ui.Icon(orgSVG).Style(s.Width(12), s.Height(12), s.TextColor(cOrg), s.NoShrink(true))
								ui.Text(o.Name).Style(s.FontSize(12), s.Grow(1), s.Basis(0), s.SingleLine(true))
							})
						})
					})
				})
			})

			ui.Box().Style(s.Height(1), s.Margin(4, 6), s.Background(cDivider))
			ui.Row().Style(catItem).Role(ui.RoleButton).Label(locales.AccountAddEllipsis()).Focusable().
				OnClick(func() { a.openAddAccountDialog() }).Children(func() {
				ui.Icon(plusSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccent), s.NoShrink(true))
				ui.Text(locales.AccountAddEllipsis()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cAccent), s.Grow(1), s.SingleLine(true))
			})
			return
		}

		menuRow := func(id, label string, icon *ui.SVG, tint s.Color, manage bool) {
			chosen := func() bool { return a.vaultFilter.Get() == id }
			count := func() int {
				return a.displayVault().Count(vault.Filter{Vault: id, Scope: vault.ScopeAll})
			}
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return catItemOn
				}
				return catItem
			})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() { selectVault(id) }).Children(func() {
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
					if chosen() {
						return tint
					}
					return cTextMuted
				}))
				ui.Text(label).Style(s.Grow(1), s.Basis(0), s.SingleLine(true))
				ui.Show(func() bool { return count() > 0 }, func() {
					ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
						if chosen() {
							return railCountOn
						}
						return railCount
					}))
				})
				ui.Show(func() bool { return manage }, func() {
					ui.Box().Style(railAction).Role(ui.RoleButton).Label(locales.OrgAdminManageEllipsis()).Tooltip(locales.OrgAdminManageEllipsis()).Focusable().
						OnClick(func() {
							a.vaultMenuOpen.Set(false)
							a.openOrgAdmin(id)
						}).Children(func() {
						ui.Icon(settingsSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted))
					})
				})
			})
		}

		menuRow("", locales.RailAllVaults(), theme.AllIcon, cAccent, false)
		menuRow(vault.VaultPersonal, locales.RailMyVault(), theme.IdentityIcon, cSuccess, false)
		ui.Box().Style(s.Height(1), s.Margin(4, 6), s.Background(cDivider))
		ui.For(func() []vault.Organization { return a.displayVault().ActiveOrganizations() }, func(o vault.Organization) string {
			return o.ID
		}, func(o vault.Organization) {
			menuRow(o.ID, o.Name, orgSVG, cOrg, orgAdminCanManage(o))
		})
	})
}

// orgsSection renders the Organizations / Collections section in the rail.
func (a *app) orgsSection() {
	visibleOrgs := func() []vault.Organization {
		v := a.displayVault()
		if vf := a.vaultFilter.Get(); vf != "" && vf != vault.VaultPersonal {
			if o, ok := v.OrganizationByID(vf); ok && o.Active() {
				return []vault.Organization{o}
			}
			return nil
		}
		return v.ActiveOrganizations()
	}
	singleOrgMode := func() bool {
		return len(visibleOrgs()) == 1
	}

	ui.Row().Style(railSectionRow).Children(func() {
		ui.Text(func() string {
			orgs := visibleOrgs()
			if len(orgs) == 1 {
				return strings.ToUpper(locales.RailCollections())
			}
			return strings.ToUpper(locales.RailOrganizations())
		}).Style(railSectionText)
		ui.Show(func() bool {
			orgs := visibleOrgs()
			return len(orgs) == 1 && orgs[0].CanCreateCollections()
		}, func() {
			a.railButton(locales.RailNewCollection(), plusSVG, func() {
				orgs := visibleOrgs()
				if len(orgs) == 1 {
					a.newCollection(orgs[0].ID, "")
				}
			})
		})
	})

	ui.Column().Style(railTree).Children(func() {
		ui.For(visibleOrgs, func(o vault.Organization) string { return o.ID }, func(o vault.Organization) {
			a.orgGroup(o, singleOrgMode)
		})
	})
}

func (a *app) orgGroup(o vault.Organization, singleOrgMode func() bool) {
	a.orgGroupForVault(o, a.displayVault, singleOrgMode)
}

func (a *app) orgGroupForVault(o vault.Organization, getVault func() vault.Vault, singleOrgMode func() bool) {
	orgID := o.ID
	org := func() vault.Organization {
		if latest, ok := getVault().OrganizationByID(orgID); ok {
			return latest
		}
		return o
	}
	expanded := func() bool {
		return singleOrgMode() || !a.collapsedOrgs.Has(orgID)
	}

	ui.Show(func() bool { return !singleOrgMode() }, func() {
		count := func() int {
			sc := a.scope.Get()
			if sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
				sc = vault.ScopeAll
			}
			return getVault().Count(vault.Filter{
				Vault: orgID, Scope: sc, Type: a.kind.Get(),
			})
		}
		ui.Row().Style(railItem, s.PaddingLeft(8)).OnClick(func() {
			a.collapsedOrgs.Toggle(orgID)
		}).ContextMenu(func(m *ui.Menu) {
			cur := org()
			if cur.CanCreateCollections() {
				m.Item(locales.RailNewCollection()).OnClick(func() {
					a.newCollection(orgID, "")
				})
			}
			if orgAdminCanManage(cur) {
				m.Separator()
				m.Item(locales.OrgAdminManageEllipsis()).OnClick(func() {
					a.openOrgAdmin(orgID)
				})
			}
		}).Children(func() {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(o.Name).Focusable().OnClick(func() {
				a.collapsedOrgs.Toggle(orgID)
			}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted),
					s.Rotate(func() float32 {
						if !a.collapsedOrgs.Has(orgID) {
							return 0
						}
						return -90
					}),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
				)
			})
			ui.Icon(orgSVG).Style(s.Width(14), s.Height(14), s.TextColor(cOrg), s.NoShrink(true))
			ui.Text(func() string { return org().Name }).Style(railLabel, s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0), s.SingleLine(true))
			ui.Show(func() bool { return count() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(count()) }).Style(railCount)
			})
		})
	})

	ui.Show(expanded, func() {
		ui.Column().Style(railTree).Children(func() {
			ui.For(func() []vault.CollectionNode {
				return getVault().CollectionTree(orgID)
			}, func(n vault.CollectionNode) string {
				return n.Collection.ID
			}, func(n vault.CollectionNode) {
				a.collectionBranch(n, singleOrgMode)
			})
		})
	})
}

func (a *app) collectionBranch(n vault.CollectionNode, singleOrgMode func() bool) {
	col := n.Collection
	depth := strings.Count(col.Name, "/")
	chosen := func() bool {
		onList := a.railListChosen()
		return onList && a.collection.Get() == col.ID
	}
	hasChildren := len(n.Children) > 0

	ui.Row().Style(s.Dynamic(func() s.Attr {
		basePad := float32(10 + depth*14)
		if !singleOrgMode() {
			basePad += 12
		}
		if chosen() {
			return s.Of(railItemOn, s.PaddingLeft(basePad))
		}
		return s.Of(railItem, s.PaddingLeft(basePad))
	})).OnClick(func() {
		a.leaveWatchtower()
		a.closeGeneratorPage()
		if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			a.scope.Set(vault.ScopeAll)
		}
		a.folder.Set("")
		a.collection.Set(col.ID)
		a.clearMultiSelection()
		a.selected.Set("")
	}).ContextMenu(func(m *ui.Menu) {
		v := a.vault.Peek()
		org, ok := v.OrganizationByID(col.OrganizationID)
		if !ok {
			return
		}
		added := false
		if org.CanCreateCollections() {
			m.Item(locales.CollectionNewSub()).OnClick(func() {
				a.newCollection(col.OrganizationID, col.Name)
			})
			added = true
		}
		if org.CanEditCollection(col) {
			m.Item(locales.CollectionRename()).OnClick(func() {
				a.renameCollection(col)
			})
			added = true
		}
		if org.CanDeleteCollection(col) {
			if added {
				m.Separator()
			}
			m.Item(locales.CollectionDelete()).Danger().OnClick(func() {
				a.removeCollection(col)
			})
		}
	}).Children(func() {
		if hasChildren {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(
				func() string {
					if a.expandedCols.Has(col.ID) {
						return locales.FolderCollapse(vault.FolderBase(col.Name))
					}
					return locales.FolderExpand(vault.FolderBase(col.Name))
				}).Focusable().OnClick(func() {
				a.expandedCols.Toggle(col.ID)
			}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.Dynamic(func() s.Attr {
					rot := func() float32 {
						if a.expandedCols.Has(col.ID) {
							return 0
						}
						return -90
					}
					if chosen() {
						return s.Of(s.TextColor(cAccent), s.Rotate(rot))
					}
					return s.Of(s.TextColor(cTextMuted), s.Rotate(rot))
				}), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}))
			})
		} else {
			ui.Box().Style(chevronSpacer)
		}
		ui.Icon(collectionSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(14), s.Height(14), s.TextColor(cAccent))
			}
			return s.Of(s.Width(14), s.Height(14), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(vault.FolderBase(col.Name)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.Basis(0), s.SingleLine(true))
		if col.HidePasswords {
			ui.Icon(eyeOffSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true)).Tooltip(locales.CollectionPermHidden())
		} else if col.ReadOnly && !col.Manage {
			ui.Icon(eyeSVG).Style(s.Width(11), s.Height(11), s.TextColor(cTextMuted), s.NoShrink(true)).Tooltip(locales.CollectionPermReadOnly())
		}
		count := func() int {
			sc := a.scope.Get()
			if sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
				sc = vault.ScopeAll
			}
			return a.displayVault().Count(vault.Filter{
				Vault: a.vaultFilter.Get(), Scope: sc, Collection: col.ID, Type: a.kind.Get(),
			})
		}
		ui.Show(func() bool { return count() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})

	if hasChildren {
		ui.Show(func() bool { return a.expandedCols.Has(col.ID) }, func() {
			ui.Column().Style(railTree,
				s.Enter(s.Opacity(0), s.Y(-4)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Opacity: true, Pose: true}),
			).Children(func() {
				ui.For(n.Children, func(c vault.CollectionNode) string { return c.Collection.ID }, func(c vault.CollectionNode) {
					a.collectionBranch(c, singleOrgMode)
				})
			})
		})
	}
}

// railButton is a small icon button on a section header, as the plus that
// adds a folder or collection.
func (a *app) railButton(label string, icon *ui.SVG, do func()) {
	ui.Box().Style(railAction).Tooltip(label).Label(label).Role(ui.RoleButton).Focusable().
		OnClick(do).Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
	})
}

// railListChosen reports whether the vault list rows (scopes, folders,
// collections and no-folder) may show as selected. The standalone generator
// and Security watchtower pages own the content panes, so while one is open
// its own rail entry is the only highlight.
func (a *app) railListChosen() bool {
	return !a.generatorOpen.Get() && !a.wtActive.Get()
}

// railEntry is one section of the rail: its icon, its name, and how many
// ciphers it holds with the vault and type filters' choices.
func (a *app) railEntry(sc vault.Scope, label string) {
	chosen := func() bool {
		onList := a.railListChosen()
		matches := a.scope.Get() == sc && a.folder.Get() == "" && a.collection.Get() == ""
		return onList && matches
	}
	dropKey := "scope:" + string(sc)
	row := ui.Row().Style(s.Dynamic(func() s.Attr {
		if sc == vault.ScopeTrash && a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cDanger.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(cDanger.Alpha(0.45)))
		}
		if sc == vault.ScopeArchive && a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.5)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	})).OnClick(func() {
		a.leaveWatchtower()
		a.closeGeneratorPage()
		a.scope.Set(sc)
		a.folder.Set("")
		a.collection.Set("")
		a.clearMultiSelection()
		a.selected.Set("")
	})
	if sc == vault.ScopeArchive {
		row.OnDragOver(func(p cipherDragPayload, over bool) {
			if over && len(p.IDs) > 0 {
				a.dragOverTarget.Set(dropKey)
			} else if a.dragOverTarget.Peek() == dropKey {
				a.dragOverTarget.Set("")
			}
		}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
			a.dragOverTarget.Set("")
			if len(p.IDs) > 0 {
				a.archiveMany(p.IDs, true)
			}
		})
	}
	if sc == vault.ScopeTrash {
		row.ContextMenu(func(m *ui.Menu) {
			hasTrash := a.vault.Peek().Count(vault.Filter{Vault: a.vaultFilter.Peek(), Scope: vault.ScopeTrash}) > 0
			m.Item(locales.TrashEmptyButton()).Danger().Disabled(!hasTrash).OnClick(a.emptyTrash)
		}).OnDragOver(func(p cipherDragPayload, over bool) {
			if over && len(p.IDs) > 0 {
				a.dragOverTarget.Set(dropKey)
			} else if a.dragOverTarget.Peek() == dropKey {
				a.dragOverTarget.Set("")
			}
		}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
			a.dragOverTarget.Set("")
			if len(p.IDs) > 0 {
				a.trashMany(p.IDs, true)
			}
		})
	}
	row.Children(func() {
		ui.Icon(scopeIcon(sc)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		ui.Show(func() bool {
			return a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: sc, Type: a.kind.Get()}) > 0
		}, func() {
			ui.Text(func() string {
				return fmt.Sprint(a.displayVault().Count(vault.Filter{Vault: a.vaultFilter.Get(), Scope: sc, Type: a.kind.Get()}))
			}).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})
}

// railWatchtowerEntry opens the security watchtower. Its badge counts the
// checks with a finding; the merged view leaves the count to each account's
// own report instead of adding accounts together.
func (a *app) railWatchtowerEntry() {
	chosen := func() bool { return a.wtActive.Get() }
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if chosen() {
			return railItemOn
		}
		return railItem
	})).Role(ui.RoleButton).Label(locales.RailWatchtower()).Focusable().
		OnClick(a.openWatchtower).Children(func() {
		ui.Icon(shieldSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(locales.RailWatchtower()).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1))
		ui.Show(func() bool { return a.wtPendingCount() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprint(a.wtPendingCount()) }).Style(
				s.Padding(1, 6), s.Radius(99), s.Background(cWarningSoft),
				s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cWarning), s.NoShrink(true),
			)
		})
	})
}

// noFolderEntry shows items that have no folder assigned, and accepts drops to
// unassign dragged items from their current folder.
func (a *app) noFolderEntry() {
	chosen := func() bool {
		onList := a.railListChosen()
		return onList && a.folder.Get() == vault.FolderNone
	}
	count := func() int {
		sc := a.scope.Get()
		if sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			sc = vault.ScopeAll
		}
		return a.vault.Get().Count(vault.Filter{
			Vault: a.vaultFilter.Get(), Scope: sc, Folder: vault.FolderNone, Type: a.kind.Get(),
		})
	}
	dropKey := "folder:" + vault.FolderNone
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.5)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(10)).OnClick(func() {
		a.leaveWatchtower()
		a.closeGeneratorPage()
		if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			a.scope.Set(vault.ScopeAll)
		}
		a.collection.Set("")
		a.folder.Set(vault.FolderNone)
		a.clearMultiSelection()
		a.selected.Set("")
	}).OnDragOver(func(p cipherDragPayload, over bool) {
		if over && len(p.IDs) > 0 {
			a.dragOverTarget.Set(dropKey)
		} else if a.dragOverTarget.Peek() == dropKey {
			a.dragOverTarget.Set("")
		}
	}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
		a.dragOverTarget.Set("")
		if len(p.IDs) > 0 {
			a.moveCiphersToFolder(p.IDs, "")
		}
	}).Children(func() {
		ui.Box().Style(chevronSpacer)
		ui.Icon(folderOffSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(locales.RailNoFolder()).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.SingleLine(true))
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

// folderBranch is one node of the rail's folder tree: the folder's row,
// then its subfolders when it is open. A leaf has no chevron; a folder
// with subfolders can be closed and opened without choosing it.
func (a *app) folderBranch(n vault.FolderNode) {
	depth := strings.Count(n.Folder.Name, "/")
	chosen := func() bool {
		onList := a.railListChosen()
		return onList && a.folder.Get() == n.Folder.ID
	}
	hasChildren := len(n.Children) > 0

	dropKey := "folder:" + n.Folder.ID
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.dragOverTarget.Get() == dropKey {
			return s.Of(railItem, s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.5)))
		}
		if chosen() {
			return railItemOn
		}
		return railItem
	}), s.PaddingLeft(float32(10+depth*14))).OnClick(func() {
		a.leaveWatchtower()
		a.closeGeneratorPage()
		if sc := a.scope.Peek(); sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
			a.scope.Set(vault.ScopeAll)
		}
		a.collection.Set("")
		a.folder.Set(n.Folder.ID)
		a.clearMultiSelection()
		a.selected.Set("")
	}).OnDragOver(func(p cipherDragPayload, over bool) {
		if over && len(p.IDs) > 0 {
			a.dragOverTarget.Set(dropKey)
		} else if a.dragOverTarget.Peek() == dropKey {
			a.dragOverTarget.Set("")
		}
	}).OnDrop(func(p cipherDragPayload, _ ui.Point) {
		a.dragOverTarget.Set("")
		if len(p.IDs) > 0 {
			a.moveCiphersToFolder(p.IDs, n.Folder.ID)
		}
	}).ContextMenu(func(m *ui.Menu) {
		f := n.Folder
		m.Item(locales.FolderNewSubfolder()).OnClick(func() {
			a.folderDialog.Set(&folderRequest{Parent: f.ID})
		})
		m.Item(locales.FolderRename()).OnClick(func() { a.renameFolder(f) })
		m.Item(locales.FolderDelete()).Danger().OnClick(func() { a.removeFolder(f) })
	}).Children(func() {
		if hasChildren {
			ui.Box().Style(chevronButton).Role(ui.RoleButton).Label(
				func() string {
					if a.expanded.Has(n.Folder.ID) {
						return locales.FolderCollapse(vault.FolderBase(n.Folder.Name))
					}
					return locales.FolderExpand(vault.FolderBase(n.Folder.Name))
				}).Focusable().OnClick(func() {
				a.expanded.Toggle(n.Folder.ID)
			}).Children(func() {
				ui.Icon(chevronSVG).Style(s.Width(11), s.Height(11), s.Dynamic(func() s.Attr {
					rot := func() float32 {
						if a.expanded.Has(n.Folder.ID) {
							return 0
						}
						return -90
					}
					if chosen() {
						return s.Of(s.TextColor(cAccent), s.Rotate(rot))
					}
					return s.Of(s.TextColor(cTextMuted), s.Rotate(rot))
				}), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}))
			})
		} else {
			ui.Box().Style(chevronSpacer)
		}
		ui.Icon(folderSVG).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return s.Of(s.Width(15), s.Height(15), s.TextColor(cAccent))
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(cTextMuted))
		}), s.NoShrink(true))
		ui.Text(vault.FolderBase(n.Folder.Name)).Style(s.Dynamic(func() s.Attr {
			if chosen() {
				return railLabelOn
			}
			return railLabel
		}), s.Grow(1), s.SingleLine(true))
		count := func() int {
			sc := a.scope.Get()
			if sc == vault.ScopeTrash || sc == vault.ScopeArchive || sc == vault.ScopeSend {
				sc = vault.ScopeAll
			}
			return a.displayVault().Count(vault.Filter{
				Vault: a.vaultFilter.Get(), Scope: sc, Folder: n.Folder.ID, Type: a.kind.Get(),
			})
		}
		ui.Show(func() bool { return count() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return railCountOn
				}
				return railCount
			}))
		})
	})

	if hasChildren {
		ui.Show(func() bool { return a.expanded.Has(n.Folder.ID) }, func() {
			ui.Column().Style(railTree,
				s.Enter(s.Opacity(0), s.Y(-4)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Opacity: true, Pose: true}),
			).Children(func() {
				ui.For(n.Children, func(c vault.FolderNode) string { return c.Folder.ID }, func(c vault.FolderNode) {
					a.folderBranch(c)
				})
			})
		})
	}
}
