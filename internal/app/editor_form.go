package app

import (
	"slices"
	"strconv"
	"strings"
	"vanguard/internal/crypto"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// editorForm is the item form shared by New item and Edit: dynamic type header,
// optional type switcher, grouped Apple Atelier sections, and encrypted footer.
func (a *app) editorForm(panel ui.Element, title string, d *draft, isNew bool, save func(d *draft, name string)) {
	nameErr := ui.NewSignal("")
	colErr := ui.NewSignal("")
	gen := newGeneratorState(20)
	pwShow := ui.NewSignal(false)
	if isNew {
		ui.Watch(d.owner.Get, func(next, prev string) {
			if next == prev {
				return
			}
			colErr.Set("")
			d.collections.Clear()
			if next != "" {
				if cols := a.vault.Peek().WritableCollections(next); len(cols) > 0 {
					d.collections.Add(cols[0].ID)
				}
			}
		})
	}
	closeDlg := func() {
		a.closeGeneratorHistoryModal()
		a.editing.Set(nil)
		a.newOpen.Set(false)
	}
	saveIt := func() {
		n := strings.TrimSpace(d.name.Peek())
		if n == "" {
			nameErr.Set(locales.EditorNameRequired())
			return
		}
		if isNew && d.owner.Peek() != "" && d.collections.PeekLen() == 0 {
			colErr.Set(locales.EditorCollectionsRequired())
			return
		}
		save(d, n)
	}

	panel.Style(dlgBody)
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Dynamic(func() s.Attr {
			return s.Background(theme.TypeColor(d.kind.Get()).Alpha(0.13))
		})).Children(func() {
			ui.Icon(func() *ui.SVG { return theme.TypeIcon(d.kind.Get()) }).Style(
				s.Width(18), s.Height(18),
				s.Dynamic(func() s.Attr { return s.TextColor(theme.TypeColor(d.kind.Get())) }),
			)
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			ui.Text(func() string {
				if isNew {
					return locales.EditorAddNewType(lowerNounLabel(d.kind.Get()))
				}
				return locales.EditorUpdateNote()
			}).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	if isNew {
		a.typePicker(d.kind)
	}

	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			// Basics: compact 2-column Name + Folder card, optional Target
			// Account picker when creating with multiple unlocked accounts,
			// plus Ownership / Collections when organizations are present.
			ui.Column().Style(dlgSection).Children(func() {
				if isNew {
					ui.Show(func() bool { return len(a.unlockedSlots()) > 1 }, func() {
						a.targetAccountField()
					})
				}
				ui.Row().Style(dlgRow).Children(func() {
					ui.Box().Style(s.Grow(3), s.Basis(0)).Children(func() {
						a.nameField(d.name, nameErr)
					})
					ui.Box().Style(s.Grow(2), s.Basis(0)).Children(func() {
						a.folderField(d.folder)
					})
				})
				a.ownershipFields(d, isNew, colErr)
			})
			if d.hideSecrets {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
					s.Padding(8, 12), s.Radius(9), s.Background(cInputBg),
					s.BorderWidth(1), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Icon(lockSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(locales.EditorHiddenPasswordKeepHint()).Style(
						s.FontSize(11.5), s.TextColor(cTextSecondary), s.Wrap(true), s.Grow(1), s.Basis(0),
					)
				})
			}

			// Type-specific fields card.
			ui.Dynamic(func() {
				switch d.kind.Get() {
				case vault.TypeLogin:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionCredentials()).Style(dlgSectionHead)
						a.loginFields(d, gen, pwShow)
					})
				case vault.TypeCard:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionCardDetails()).Style(dlgSectionHead)
						a.cardFields(d)
					})
				case vault.TypeIdentity:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionIdentityDetails()).Style(dlgSectionHead)
						a.identityFields(d)
					})
				case vault.TypeSSHKey:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionSSHKeyPair()).Style(dlgSectionHead)
						a.sshFields(d)
					})
				case vault.TypeBankAccount:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionBankAccount()).Style(dlgSectionHead)
						a.bankAccountFields(d)
					})
				case vault.TypeDriversLicense:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionDriversLicense()).Style(dlgSectionHead)
						a.driversLicenseFields(d)
					})
				case vault.TypePassport:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionPassport()).Style(dlgSectionHead)
						a.passportFields(d)
					})
				case vault.TypeNote:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionSecureNote()).Style(dlgSectionHead)
						a.notesArea(d, locales.FieldNotes(), locales.EditorNotesPlaceholder())
					})
				}
			})

			// Password generator options and recent history for login items.
			ui.Show(func() bool { return d.kind.Get() == vault.TypeLogin && !d.hideSecrets }, func() {
				a.generatorEditorExtras(gen)
			})

			// Notes & Custom fields card.
			ui.Column().Style(dlgSection).Children(func() {
				ui.Text(locales.EditorSectionAdditional()).Style(dlgSectionHead)
				ui.Show(func() bool { return d.kind.Get() != vault.TypeNote }, func() {
					a.notesArea(d, locales.FieldNotes(), locales.EditorOptionalNotes())
				})
				a.customFields(d.fields, d.kind)
				a.attachmentsSection(d.attachments)
			})

			a.repromptField(d.reprompt)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Row().Style(dlgFootNote).Children(func() {
			ui.Icon(shieldSVG).Style(s.Width(13), s.Height(13), s.TextColor(cSuccess), s.NoShrink(true))
			ui.Text(func() string {
				if oid := d.owner.Get(); oid != "" {
					if name := a.vault.Get().OrganizationName(oid); name != "" {
						return locales.EditorEncryptedOrg(name)
					}
				}
				return locales.EditorEncrypted()
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(saveIt)
		})
	})
}

// nameField is the name input of the item form, with its error under it.
func (a *app) nameField(name, err *ui.Signal[string]) {
	ui.Field(locales.FieldName(), func() {
		ui.TextInput(name).Placeholder(locales.EditorNamePlaceholder()).Style(dlgInput).AutoFocus()
	}).Error(func() string {
		if err.Get() == "" {
			return ""
		}
		return locales.EditorNameRequired()
	})
}

// ownershipFields renders the Owner picker (editable on New Item when the
// user belongs to writable organizations, read-only badge on Edit Item for org
// ciphers) and the writable Collections checklist when creating an org item.
func (a *app) ownershipFields(d *draft, isNew bool, colErr *ui.Signal[string]) {
	if isNew {
		ui.Show(func() bool { return len(a.vault.Get().WritableOrganizations()) > 0 }, func() {
			ui.Column().Style(s.Gap(10), s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
				ui.Field(locales.EditorOwnerLabel(), func() {
					options := func() []string {
						orgs := a.vault.Get().WritableOrganizations()
						ids := make([]string, 0, len(orgs)+1)
						ids = append(ids, "")
						for _, o := range orgs {
							ids = append(ids, o.ID)
						}
						return ids
					}
					ui.SelectNamed(d.owner, options, func(id string) string {
						if id == "" {
							return locales.EditorOwnerPersonal()
						}
						return a.vault.Get().OrganizationName(id)
					}).Label(locales.EditorOwnerLabel()).Style(dlgSelect)
				})
				ui.Show(func() bool { return d.owner.Get() != "" }, func() {
					ui.Column().Style(s.Gap(5)).Children(func() {
						ui.Text(locales.EditorCollectionsLabel()).Style(dlgLabel)
						a.collectionChecklist(d.owner, d.collections, true)
						ui.Show(func() bool { return colErr.Get() != "" }, func() {
							ui.Text(colErr).Style(dlgError)
						})
					})
				})
			})
		})
		return
	}
	if d.orig.IsOrg() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8),
			s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
		).Children(func() {
			ui.Text(locales.EditorOwnerLabel()).Style(dlgLabel)
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
				s.Padding(3, 8), s.Radius(6), s.Background(cOrgSoft),
			).Children(func() {
				ui.Icon(orgSVG).Style(s.Width(12), s.Height(12), s.TextColor(cOrg), s.NoShrink(true))
				ui.Text(func() string {
					return a.vault.Get().OrganizationName(d.orig.OrganizationID)
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cOrg))
			})
		})
	}
}

// folderField is the folder picker of the item form: None, or one of the
// vault's folders.
func (a *app) targetAccountField() {
	ui.Field(locales.AccountTargetLabel(), func() {
		options := func() []string {
			unlocked := a.unlockedSlots()
			ids := make([]string, len(unlocked))
			for i, sl := range unlocked {
				ids[i] = sl.ID
			}
			return ids
		}
		ui.SelectNamed(a.targetAccountID, options, func(id string) string {
			if sl := a.slotByID(id); sl != nil {
				return sl.displayLabel() + " (" + sl.host() + ")"
			}
			return id
		}).Style(dlgSelect)
	})
}

func (a *app) folderField(selected *ui.Signal[string]) {
	ui.Field(locales.EditorFolderLabel(), func() {
		options := func() []string {
			v := a.vault.Get()
			ids := make([]string, 0, len(v.Folders)+1)
			ids = append(ids, "")
			folders := slices.Clone(v.Folders)
			slices.SortFunc(folders, func(a, b vault.Folder) int {
				return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
			})
			for _, f := range folders {
				ids = append(ids, f.ID)
			}
			return ids
		}
		ui.SelectNamed(selected, options, func(id string) string {
			if id == "" {
				return locales.EditorNoFolder()
			}
			if name := a.vault.Get().FolderName(id); name != "" {
				return name
			}
			return locales.EditorNoFolder()
		}).Label(locales.EditorFolderLabel()).Style(dlgSelect)
	})
}

// typePicker is the row of type buttons of the new-item form.
func (a *app) typePicker(kind *ui.Signal[vault.CipherType]) {
	ui.Row().Style(typeTrack).Children(func() {
		for _, t := range []vault.CipherType{
			vault.TypeLogin, vault.TypeNote, vault.TypeCard, vault.TypeIdentity, vault.TypeSSHKey,
			vault.TypeBankAccount, vault.TypeDriversLicense, vault.TypePassport,
		} {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if kind.Get() == t {
					return typePickOn
				}
				return typePick
			})).Role(ui.RoleButton).Label(typeNounLabel(t)).Focusable().
				OnClick(func() { kind.Set(t) }).Children(func() {
				ui.Show(func() bool { return kind.Get() == t }, func() {
					ui.Box().Style(typePickPill)
				})
				ui.Icon(theme.TypeIcon(t)).Style(s.Width(14), s.Height(14), s.TextColor(theme.TypeColor(t)))
				ui.Text(typeGroupLabel(t)).Style(s.SingleLine(true))
			})
		}
	})
}

// textField is a labelled single-line input of a dialog.
func (a *app) textField(label string, value *ui.Signal[string], placeholder string, focus bool) {
	ui.Field(label, func() {
		in := ui.TextInput(value).Placeholder(placeholder).Style(dlgInput)
		if focus {
			in.AutoFocus()
		}
	})
}

// notesArea is the notes field of the item form.
func (a *app) notesArea(d *draft, label, placeholder string) {
	ui.Field(label, func() {
		ui.TextArea(d.notes).Placeholder(placeholder).Style(dlgArea)
	})
}

// customFields is the item form's custom fields: a row per field with its
// name, its value (check box for boolean, linked target picker for linked) and
// its kind, each row able to go, and a button adding an empty one.
func (a *app) customFields(fields *ui.Signal[[]*editField], kind *ui.Signal[vault.CipherType]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.EditorCustomFields()).Style(dlgLabel)
			ui.Text(locales.EditorAddField()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAddField()).Focusable().
				OnClick(func() {
					ct := kind.Peek()
					fields.Update(func(rows []*editField) []*editField {
						return append(slices.Clone(rows), newEditField(vault.Field{}, ct))
					})
				})
		})
		ui.Show(func() bool { return len(fields.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoCustomFields()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(fields, func(ef *editField) *editField { return ef }, func(ef *editField) {
				a.customFieldRow(fields, ef, kind)
			})
		})
	})
}

// attachmentsSection lets the user view existing attachments, stage new files,
// or mark attachments for removal before saving the cipher.
func (a *app) attachmentsSection(attachments *ui.Signal[[]*editAttachment]) {
	errSig := ui.NewSignal("")
	ui.Column().Style(dlgField, s.PaddingTop(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.EditorAttachments()).Style(dlgLabel)
			ui.Text(locales.EditorAttachFile()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAttachFile()).Focusable().
				OnClick(func() {
					errSig.Set("")
					a.pickAttachmentFile(func(fileName string, data []byte, errMsg string) {
						if errMsg != "" {
							errSig.Set(errMsg)
							return
						}
						attachments.Update(func(rows []*editAttachment) []*editAttachment {
							return append(slices.Clone(rows), &editAttachment{
								fileName: fileName,
								sizeName: formatByteSize(len(data)),
								data:     data,
							})
						})
					})
				})
		})
		ui.Show(func() bool { return len(attachments.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoAttachments()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(attachments, func(ea *editAttachment) *editAttachment { return ea }, func(ea *editAttachment) {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
					s.Padding(6, 10), s.Radius(8), s.Background(cCardBg),
					s.BorderWidth(1), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Icon(paperclipSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(ea.fileName).Style(s.Grow(1), s.Basis(0), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
					if ea.id == "" {
						ui.Box().Style(portBadge, s.Background(cAccentSoft), s.TextColor(cAccent)).Children(func() {
							ui.Text(locales.EditorAttachmentPending())
						})
					}
					if ea.sizeName != "" {
						ui.Text(ea.sizeName).Style(s.FontSize(11), s.Font("SF Mono"), s.TextColor(cTextMuted), s.NoShrink(true))
					}
					ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveAttachment()).Focusable().
						OnClick(func() {
							attachments.Update(func(rows []*editAttachment) []*editAttachment {
								out := make([]*editAttachment, 0, len(rows))
								for _, r := range rows {
									if r != ea {
										out = append(out, r)
									}
								}
								return out
							})
						}).Children(func() {
						ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
					})
				})
			})
		})
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(func() string { return errSig.Get() }).Style(dlgError, s.Wrap(true))
		})
	})
}

// customFieldRow is one custom field being edited: a name, its value (a
// check box for boolean, a target picker for linked), its kind, and the button
// that takes it out of the form.
func (a *app) customFieldRow(fields *ui.Signal[[]*editField], ef *editField, cipherKind *ui.Signal[vault.CipherType]) {
	linkedOptions := func() []string {
		ct := cipherKind.Get()
		opts := vault.LinkedOptionsFor(ct)
		ids := make([]string, 0, len(opts)+1)
		cur := ef.linkedID.Get()
		foundCur := false
		for _, o := range opts {
			s := strconv.Itoa(o.ID)
			if s == cur {
				foundCur = true
			}
			ids = append(ids, s)
		}
		if cur != "" && !foundCur {
			ids = append(ids, cur)
		}
		return ids
	}
	linkedOptionName := func(raw string) string {
		if n, err := strconv.Atoi(raw); err == nil {
			return linkedFieldTargetLabel(&n)
		}
		return raw
	}
	kindOpts := func() []string {
		return fieldKindsFor(cipherKind.Get(), ef.kind.Get())
	}

	ui.Row().Style(dlgFieldRow).Children(func() {
		ui.TextInput(ef.name).Placeholder(locales.EditorFieldName()).Label(locales.EditorFieldName()).Style(dlgInput, s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return ef.kind.Get() == "boolean" }, func() {
			ui.Box().Style(s.Width(44), s.Height(30), s.NoShrink(true), s.Align(s.Center)).
				Children(func() { ui.Switch(ef.flag, "") })
		})
		ui.Show(func() bool { return ef.kind.Get() == "linked" }, func() {
			ui.SelectNamed(ef.linkedID, linkedOptions, linkedOptionName).Label(locales.EditorFieldLinkedTarget()).
				Style(dlgSelect, s.Grow(1), s.Basis(0), s.Height(34), s.FontSize(12.5))
		})
		ui.Show(func() bool { return ef.kind.Get() != "boolean" && ef.kind.Get() != "linked" }, func() {
			ui.TextInput(ef.value).
				Password(func() bool { return ef.kind.Get() == "hidden" }).
				Placeholder(locales.EditorFieldValuePlaceholder()).Label(locales.EditorFieldValue()).
				Style(dlgInput, s.Grow(1), s.Basis(0))
		})
		ui.SelectNamed(ef.kind, kindOpts, fieldKindLabel).Label(locales.EditorFieldKind()).
			Style(s.Width(98), s.NoShrink(true), s.Height(30), s.FontSize(12))
		ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveField()).Focusable().
			OnClick(func() {
				fields.Update(func(rows []*editField) []*editField {
					out := make([]*editField, 0, len(rows))
					for _, r := range rows {
						if r != ef {
							out = append(out, r)
						}
					}
					return out
				})
			}).Children(func() {
			ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
		})
	})
}

// repromptField is the item form's re-prompt switch: the item asks for the
// master password again before it shows its secrets. The whole row toggles
// it, so a click on the words works too.
func (a *app) repromptField(on *ui.Signal[bool]) {
	ui.Row().Style(dlgReprompt).
		Role(ui.RoleSwitch).Label(locales.EditorReprompt()).Focusable().
		OnClick(func() { on.Set(!on.Peek()) }).
		Children(func() {
			ui.Switch(on, "")
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text(locales.EditorReprompt()).Style(dlgLabel, s.TextColor(cTextPrimary))
				ui.Text(locales.EditorRepromptHint()).Style(dlgHint)
			})
		})
}

// minusSVG is the minus mark: the button that takes a custom field out of
// a form.
var minusSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M5 12h14"/></svg>`))

// smallField is a labelled input in one cell of a row of fields.
func (a *app) smallField(label string, value *ui.Signal[string], placeholder string) {
	ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
		a.textField(label, value, placeholder, false)
	})
}

// monoTextField is a labelled monospaced single-line input for secrets/codes.
func (a *app) monoTextField(label string, value *ui.Signal[string], placeholder string) {
	ui.Field(label, func() {
		ui.TextInput(value).Placeholder(placeholder).Style(dlgInputMono)
	})
}

// editorPasswordField renders a password input with an inline Generate strong
// password button, a Show/Hide toggle, and a live strength meter underneath.
func (a *app) editorPasswordField(pw *ui.Signal[string], gen *generatorState, show *ui.Signal[bool]) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Field(locales.FieldPassword(), func() {
			ui.Box().Style(s.Width(s.Fill)).Children(func() {
				ui.TextInput(pw).
					Placeholder(locales.EditorPasswordPlaceholder()).
					Password(func() bool { return !show.Get() }).
					Style(dlgInputMono, s.PaddingRight(104))
				ui.Row().Style(
					s.Position(s.Absolute), s.Right(5), s.Top(0), s.Bottom(0),
					s.Align(s.Center), s.Gap(4),
				).Children(func() {
					ui.Row().Style(dlgGenBtn).
						Role(ui.RoleButton).
						Label(locales.EditorGeneratePassword()).
						Tooltip(locales.EditorGenerateTooltip()).
						Focusable().
						OnClick(func() {
							a.generateIntoEditor(gen, pw, show)
						}).Children(func() {
						ui.Text(locales.EditorGenerate())
					})
					ui.Box().Style(
						s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
						s.TextColor(cTextMuted),
						s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
					).Role(ui.RoleButton).
						Tooltip(func() string { return eyeLabel(show) }).
						Label(func() string { return eyeLabel(show) }).
						Focusable().
						OnClick(func() { show.Set(!show.Peek()) }).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if show.Get() {
									return eyeOffSVG
								}
								return eyeSVG
							}).Style(s.Width(14), s.Height(14))
						})
				})
			})
		})
		a.strengthMeter(pw)
		a.generatorEditorFooterRow(gen)
		a.generatorHistoryLauncher(func() {
			a.openGeneratorHistoryModal(func(e generatorHistoryEntry) {
				pw.Set(e.Value)
				show.Set(true)
				gen.current.Set(crypto.GeneratedPassword{Value: e.Value, Algorithm: e.Algorithm, Bits: e.Bits, Config: e.Config})
				gen.currentID.Set(e.ID)
				gen.draftID.Set("")
				gen.revealed.Set(true)
			})
		}, true)
	})
}

// loginFields are a login's editable fields: username, password (with generator
// and strength meter), one-time code secret, and structured website URI rows
// with per-URI match detection selectors.
func (a *app) loginFields(d *draft, gen *generatorState, show *ui.Signal[bool]) {
	a.textField(locales.FieldUsername(), d.username, locales.EditorEmailPlaceholder(), false)
	a.editorPasswordField(d.password, gen, show)
	a.monoTextField(locales.EditorOneTimeCodeLabel(), d.totp, locales.EditorOneTimeCodePlaceholder())
	a.uriFields(d.uris)
}

func (a *app) uriFields(uris *ui.Signal[[]*editURI]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.FieldWebsites()).Style(dlgLabel)
			ui.Text(locales.EditorAddURI()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAddURI()).Focusable().
				OnClick(func() {
					uris.Update(func(rows []*editURI) []*editURI {
						return append(slices.Clone(rows), newEditURI(vault.LoginURI{}))
					})
				})
		})
		ui.Show(func() bool { return len(uris.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoURIs()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(uris, func(eu *editURI) *editURI { return eu }, func(eu *editURI) {
				ui.Row().Style(dlgFieldRow).Children(func() {
					ui.TextInput(eu.uri).
						Placeholder(locales.EditorURIPlaceholder()).
						Label(locales.FieldWebsites()).
						Style(dlgInputMono, s.Grow(1), s.Basis(0))
					ui.SelectNamed(eu.match, uriMatchOptions, uriMatchOptionLabel).
						Label(locales.EditorURIMatchLabel()).
						Style(s.Width(116), s.NoShrink(true), s.Height(34), s.FontSize(12))
					ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveURI()).Focusable().
						OnClick(func() {
							uris.Update(func(rows []*editURI) []*editURI {
								out := make([]*editURI, 0, len(rows))
								for _, r := range rows {
									if r != eu {
										out = append(out, r)
									}
								}
								return out
							})
						}).Children(func() {
						ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
					})
				})
			})
		})
	})
}

// cardFields are a card's editable fields, with official brand picker and
// automatic brand detection as the card number changes.
func (a *app) cardFields(d *draft) {
	lastAutoBrand := ""
	if d.orig.Card == nil || d.orig.Card.Brand == "" {
		lastAutoBrand = d.brand.Peek()
	}
	ui.Watch(d.number.Get, func(num, _ string) {
		detected := vault.DetectCardBrand(num)
		cur := d.brand.Peek()
		if cur == "" || cur == lastAutoBrand {
			d.brand.Set(detected)
			lastAutoBrand = detected
		}
	})
	brandOptions := func() []string {
		opts := make([]string, 0, len(vault.CardBrands)+2)
		opts = append(opts, "")
		opts = append(opts, vault.CardBrands...)
		cur := d.brand.Get()
		if cur != "" && !slices.Contains(opts, cur) {
			opts = append(opts, cur)
		}
		return opts
	}
	brandLabel := func(v string) string {
		if v == "" {
			return locales.EditorCardBrandAuto()
		}
		return v
	}

	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorCardholderName(), d.cardholder, locales.EditorCardholderPlaceholder())
		ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Field(locales.EditorBrand(), func() {
				ui.SelectNamed(d.brand, brandOptions, brandLabel).Label(locales.EditorBrand()).Style(dlgSelect)
			})
		})
	})
	a.monoTextField(locales.EditorCardNumber(), d.number, "•••• •••• •••• ••••")
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorExpMonth(), d.expMonth, "09")
		a.smallField(locales.EditorExpYear(), d.expYear, "2028")
		a.smallField(locales.EditorSecurityCode(), d.code, "123")
	})
}

// identityFields are an identity's editable fields: the person, the
// contact details, and the papers.
func (a *app) identityFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorTitle(), d.title, locales.EditorIdentityTitlePlaceholder())
		a.smallField(locales.EditorFirstName(), d.first, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.EditorMiddleName(), d.middle, "")
		a.smallField(locales.EditorLastName(), d.last, locales.EditorLastNamePlaceholder())
	})
	a.textField(locales.FieldCompany(), d.company, locales.EditorCompanyPlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldEmail(), d.email, locales.EditorEmailPlaceholder())
		a.smallField(locales.FieldPhone(), d.phone, locales.EditorPhonePlaceholder())
	})
	a.textField(locales.FieldUsername(), d.userName, locales.EditorUsernamePlaceholder(), false)
	a.textField(locales.EditorAddress(), d.address1, locales.EditorStreetPlaceholder(), false)
	a.textField(locales.EditorAddress2(), d.address2, locales.EditorAddress2Placeholder(), false)
	a.textField(locales.EditorAddress3(), d.address3, locales.EditorAddress3Placeholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorCity(), d.city, locales.EditorCityPlaceholder())
		a.smallField(locales.EditorState(), d.state, locales.EditorStatePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorPostalCode(), d.postal, locales.EditorPostalCodePlaceholder())
		a.smallField(locales.EditorCountry(), d.country, locales.EditorCountryPlaceholder())
	})
	a.textField(locales.FieldSSN(), d.ssn, "000-00-0000", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldPassportNumber(), d.passport, locales.EditorPassportPlaceholder())
		a.smallField(locales.FieldLicenseNumber(), d.lic, locales.EditorLicensePlaceholder())
	})
}

// sshFields are an SSH key's editable fields: the private key, the public
// key, and the fingerprint.
func (a *app) sshFields(d *draft) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Text(locales.EditorPrivateKey()).Style(dlgLabel)
		ui.TextArea(d.priv).Placeholder("-----BEGIN OPENSSH PRIVATE KEY-----").Label(locales.EditorPrivateKey()).Style(dlgAreaMono)
	})
	ui.Column().Style(dlgField).Children(func() {
		ui.Text(locales.EditorPublicKey()).Style(dlgLabel)
		ui.TextArea(d.pub).Placeholder("ssh-ed25519 AAAA…").Label(locales.EditorPublicKey()).Style(dlgAreaMono)
	})
	a.monoTextField(locales.FieldFingerprint(), d.fp, "SHA256:…")
}

// bankAccountFields are a bank account's editable fields.
func (a *app) bankAccountFields(d *draft) {
	a.textField(locales.FieldBankName(), d.bankName, locales.EditorBankNamePlaceholder(), false)
	a.textField(locales.FieldNameOnAccount(), d.nameOnAccount, locales.EditorNameOnAccountPlaceholder(), false)
	a.textField(locales.FieldBankAccountType(), d.accountType, locales.EditorAccountTypePlaceholder(), false)
	a.monoTextField(locales.FieldAccountNumber(), d.accountNumber, locales.EditorAccountNumberPlaceholder())
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldRoutingNumber(), d.routingNumber, locales.EditorRoutingNumberPlaceholder())
		a.smallField(locales.FieldBranchNumber(), d.branchNumber, locales.EditorBranchNumberPlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldPIN(), d.bankPIN, locales.EditorBankPINPlaceholder())
		a.smallField(locales.FieldSwiftCode(), d.swiftCode, locales.EditorSwiftCodePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIBAN(), d.iban, locales.EditorIBANPlaceholder())
		a.smallField(locales.FieldBankContactPhone(), d.bankContactPhone, locales.EditorBankContactPhonePlaceholder())
	})
}

// driversLicenseFields are a driver's license's editable fields.
func (a *app) driversLicenseFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldFirstName(), d.dlFirst, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.FieldMiddleName(), d.dlMiddle, "")
		a.smallField(locales.FieldLastName(), d.dlLast, locales.EditorLastNamePlaceholder())
	})
	a.monoTextField(locales.FieldLicenseNumber(), d.dlNumber, locales.EditorLicensePlaceholder())
	a.textField(locales.FieldDateOfBirth(), d.dlDOB, locales.EditorDatePlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssuingCountry(), d.dlIssuingCountry, locales.EditorIssuingCountryPlaceholder())
		a.smallField(locales.FieldIssuingState(), d.dlIssuingState, locales.EditorIssuingStatePlaceholder())
	})
	a.textField(locales.FieldIssuingAuthority(), d.dlIssuingAuthority, locales.EditorIssuingAuthorityPlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssueDate(), d.dlIssueDate, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldExpirationDate(), d.dlExpirationDate, locales.EditorDatePlaceholder())
	})
	a.textField(locales.FieldLicenseClass(), d.dlLicenseClass, locales.EditorLicenseClassPlaceholder(), false)
}

// passportFields are a passport's editable fields.
func (a *app) passportFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldGivenName(), d.ppGivenName, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.FieldSurname(), d.ppSurname, locales.EditorLastNamePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldDateOfBirth(), d.ppDOB, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldSex(), d.ppSex, locales.EditorSexPlaceholder())
	})
	a.textField(locales.FieldBirthPlace(), d.ppBirthPlace, locales.EditorBirthPlacePlaceholder(), false)
	a.textField(locales.FieldNationality(), d.ppNationality, locales.EditorNationalityPlaceholder(), false)
	a.monoTextField(locales.FieldPassportNumber(), d.ppNumber, locales.EditorPassportPlaceholder())
	a.textField(locales.FieldPassportType(), d.ppType, locales.EditorPassportTypePlaceholder(), false)
	a.monoTextField(locales.FieldNationalIDNumber(), d.ppNationalID, locales.EditorNationalIDPlaceholder())
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssuingCountry(), d.ppIssuingCountry, locales.EditorIssuingCountryPlaceholder())
		a.smallField(locales.FieldIssuingAuthority(), d.ppIssuingAuthority, locales.EditorIssuingAuthorityPlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssueDate(), d.ppIssueDate, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldExpirationDate(), d.ppExpirationDate, locales.EditorDatePlaceholder())
	})
}
