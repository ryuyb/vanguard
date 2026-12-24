package app

import (
	"strconv"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sendTypePickPillMatch struct{}

const (
	sendPresetKeep  = "keep"
	sendPresetNever = "never"
	sendPreset1h    = "1h"
	sendPreset1d    = "1d"
	sendPreset2d    = "2d"
	sendPreset3d    = "3d"
	sendPreset7d    = "7d"
	sendPreset30d   = "30d"
)

func (a *app) sendDialogs() {
	ui.DialogFor(a.sendEditorReq, func(req *sendEditorRequest, panel ui.Element) {
		panel.Style(dialogAnim)
		if req.Editing {
			panel.Label(locales.SendEditorEditTitle())
		} else {
			panel.Label(locales.SendEditorNewTitle())
		}
		a.sendEditorDialog(panel, req)
	})
	ui.DialogFor(a.sendPasswordPrompt, func(req *sendDownloadPrompt, panel ui.Element) {
		panel.Label(locales.SendDownloadPasswordTitle()).Style(dialogAnim)
		a.sendPasswordDownloadDialog(panel, req)
	})
}

func (a *app) sendEditorDialog(panel ui.Element, req *sendEditorRequest) {
	orig := req.Send
	editing := req.Editing
	gen := newGeneratorState(16)

	kind := ui.NewSignal(orig.Type)
	name := ui.NewSignal(orig.Name)
	textVal := ""
	hideTextVal := false
	if orig.Text != nil {
		textVal = orig.Text.Text
		hideTextVal = orig.Text.Hidden
	}
	textBody := ui.NewSignal(textVal)
	hideText := ui.NewSignal(hideTextVal)

	initFileName, initFileSize := "", ""
	if orig.File != nil {
		initFileName = orig.File.FileName
		initFileSize = sendFileSizeLabel(orig.File)
	}
	stagedFileName := ui.NewSignal(initFileName)
	stagedFileSize := ui.NewSignal(initFileSize)
	var stagedFileBytes []byte

	delDefault := sendPreset7d
	if editing && !orig.DeletionDate.IsZero() {
		delDefault = sendPresetKeep
	}
	delPreset := ui.NewSignal(delDefault)

	expDefault := sendPresetNever
	if editing && orig.ExpirationDate != nil && !orig.ExpirationDate.IsZero() {
		expDefault = sendPresetKeep
	}
	expPreset := ui.NewSignal(expDefault)

	maxAccessStr := ""
	if orig.MaxAccessCount != nil && *orig.MaxAccessCount > 0 {
		maxAccessStr = strconv.Itoa(*orig.MaxAccessCount)
	}
	maxAccess := ui.NewSignal(maxAccessStr)

	password := ui.NewSignal("")
	showPassword := ui.NewSignal(false)
	if !editing && req.InitialPassword != "" {
		password = ui.NewSignal(req.InitialPassword)
		showPassword = ui.NewSignal(true)
	}
	notes := ui.NewSignal(orig.Notes)
	hideEmail := ui.NewSignal(orig.HideEmail)
	disabled := ui.NewSignal(orig.Disabled)
	copyAfterSave := ui.NewSignal(!editing)
	optionsOpen := ui.NewSignal(editing && (orig.HasPassword || orig.Notes != "" || orig.HideEmail || orig.Disabled || (orig.ExpirationDate != nil && !orig.ExpirationDate.IsZero())))

	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	closeDlg := func() {
		if busy.Peek() {
			return
		}
		a.closeGeneratorHistoryModal()
		a.sendEditorReq.Set(nil)
	}

	delOptions := func() []string {
		if editing && !orig.DeletionDate.IsZero() {
			return []string{sendPresetKeep, sendPreset1h, sendPreset1d, sendPreset2d, sendPreset3d, sendPreset7d, sendPreset30d}
		}
		return []string{sendPreset1h, sendPreset1d, sendPreset2d, sendPreset3d, sendPreset7d, sendPreset30d}
	}
	delOptionLabel := func(code string) string {
		if code == sendPresetKeep {
			return locales.SendEditorPresetKeep(stamp(orig.DeletionDate))
		}
		return sendPresetLabel(code)
	}

	expOptions := func() []string {
		if editing && orig.ExpirationDate != nil && !orig.ExpirationDate.IsZero() {
			return []string{sendPresetKeep, sendPresetNever, sendPreset1h, sendPreset1d, sendPreset2d, sendPreset3d, sendPreset7d, sendPreset30d}
		}
		return []string{sendPresetNever, sendPreset1h, sendPreset1d, sendPreset2d, sendPreset3d, sendPreset7d, sendPreset30d}
	}
	expOptionLabel := func(code string) string {
		switch code {
		case sendPresetKeep:
			if orig.ExpirationDate != nil {
				return locales.SendEditorPresetKeep(stamp(*orig.ExpirationDate))
			}
		case sendPresetNever:
			if editing && orig.ExpirationDate != nil && !orig.ExpirationDate.IsZero() {
				return locales.SendEditorPresetClearExp()
			}
			return locales.SendEditorPresetNever()
		}
		return sendPresetLabel(code)
	}

	submit := func() {
		if busy.Peek() {
			return
		}
		trimmedName := strings.TrimSpace(name.Peek())
		if trimmedName == "" {
			errMsg.Set(locales.SendEditorErrName())
			return
		}
		curKind := kind.Peek()
		if !editing && curKind == vault.SendTypeFile && len(stagedFileBytes) == 0 && stagedFileName.Peek() == "" {
			errMsg.Set(locales.SendEditorErrFile())
			return
		}

		var maxPtr *int
		if rawMax := strings.TrimSpace(maxAccess.Peek()); rawMax != "" {
			n, err := strconv.Atoi(rawMax)
			if err != nil || n <= 0 {
				errMsg.Set(locales.SendEditorErrMaxAccess())
				return
			}
			maxPtr = &n
		}

		now := time.Now().UTC()
		delDate := resolveSendDuration(delPreset.Peek(), now, orig.DeletionDate)
		var expPtr *time.Time
		switch ep := expPreset.Peek(); ep {
		case sendPresetNever:
			expPtr = nil
		case sendPresetKeep:
			expPtr = orig.ExpirationDate
		default:
			t := resolveSendDuration(ep, now, time.Time{})
			if t.After(delDate) {
				t = delDate
			}
			expPtr = &t
		}

		next := orig
		next.Type = curKind
		next.Name = trimmedName
		next.Notes = strings.TrimSpace(notes.Peek())
		next.DeletionDate = delDate
		next.ExpirationDate = expPtr
		next.MaxAccessCount = maxPtr
		next.HideEmail = hideEmail.Peek()
		next.Disabled = disabled.Peek()
		if curKind == vault.SendTypeText {
			next.Text = &vault.SendText{
				Text:   textBody.Peek(),
				Hidden: hideText.Peek(),
			}
			next.File = nil
		}

		errMsg.Set("")
		busy.Set(true)
		a.saveSend(next, editing, stagedFileName.Peek(), stagedFileBytes, password.Peek(), copyAfterSave.Peek(), func(msg string) {
			busy.Set(false)
			if msg != "" {
				errMsg.Set(msg)
			}
		})
	}

	title := locales.SendEditorNewTitle()
	sub := locales.SendEditorNewSub()
	if editing {
		title = locales.SendEditorEditTitle()
		sub = locales.SendEditorEditSub()
	}

	panel.Style(dlgBody).Children(func() {
		// Header
		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(sendSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(dlgTitle)
				ui.Text(sub).Style(dlgSub)
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(closeDlg).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		// Type picker (Text | File) when creating
		if !editing {
			sendEditorTypePicker(kind, errMsg)
		}

		// Scrollable form body
		ui.ScrollView().Style(dlgScroll).Children(func() {
			ui.Column().Style(dlgFields).Children(func() {
				// Section 1: Content
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(strings.ToUpper(locales.SendEditorSectionContent())).Style(dlgSectionHead)
					a.textField(locales.FieldName(), name, locales.SendEditorNamePlaceholder(), !editing)

					ui.Show(func() bool { return kind.Get() == vault.SendTypeText }, func() {
						ui.Column().Style(s.Gap(8)).Children(func() {
							ui.Field(locales.SendTextLabel(), func() {
								ui.TextArea(textBody).Placeholder(locales.SendEditorTextPlaceholder()).Style(dlgAreaMono, s.Height(86))
							})
							ui.Checkbox(hideText, locales.SendEditorHideText()).Style(s.FontSize(12), s.TextColor(cTextSecondary))
						})
					})

					ui.Show(func() bool { return kind.Get() == vault.SendTypeFile }, func() {
						a.sendEditorFileSection(editing, name, stagedFileName, stagedFileSize, errMsg, func(data []byte) {
							stagedFileBytes = data
						})
					})
				})

				// Section 2: Expiration & limits
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(strings.ToUpper(locales.SendEditorSectionLimits())).Style(dlgSectionHead)
					ui.Row().Style(dlgRow).Children(func() {
						ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
							ui.Field(locales.SendEditorDeletionDate(), func() {
								ui.SelectNamed(delPreset, delOptions, delOptionLabel).Label(locales.SendEditorDeletionDate()).Style(dlgSelect)
							})
						})
						ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
							a.textField(locales.SendEditorMaxAccess(), maxAccess, locales.SendEditorMaxAccessPlaceholder(), false)
						})
					})
				})

				// Section 3: Collapsible Security & options
				a.sendEditorOptionsSection(editing, orig.HasPassword, optionsOpen, gen, password, showPassword, expPreset, expOptions, expOptionLabel, notes, hideEmail, disabled)

				ui.Show(func() bool { return errMsg.Get() != "" }, func() {
					ui.Text(func() string { return errMsg.Get() }).Style(dlgError, s.Wrap(true))
				})
			})
		})

		// Footer
		ui.Row().Style(dlgFoot).Children(func() {
			if !editing {
				ui.Checkbox(copyAfterSave, locales.SendEditorCopyAfterSave()).Style(s.FontSize(11.5), s.TextColor(cTextSecondary))
			} else {
				ui.Row().Style(dlgFootNote).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(13), s.Height(13), s.TextColor(cSuccess), s.NoShrink(true))
					ui.Text(locales.EditorEncrypted())
				})
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
				ui.Button(func() string {
					if busy.Get() {
						return locales.SendEditorSaving()
					}
					if editing {
						return locales.CommonSave()
					}
					return locales.SendEditorCreateButton()
				}).Style(dlgSave).Disabled(busy.Get).OnClick(submit)
			})
		})
	})
}

func sendEditorTypePicker(kind *ui.Signal[vault.SendType], errMsg *ui.Signal[string]) {
	sendTypePill := s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(7), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: sendTypePickPillMatch{}}),
	)
	ui.Row().Style(typeTrack).Children(func() {
		tab := func(t vault.SendType, label string, icon *ui.SVG, tint s.Color) {
			chosen := func() bool { return kind.Get() == t }
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if chosen() {
					return s.Of(typePickOn, s.Grow(1), s.Basis(0))
				}
				return s.Of(typePick, s.Grow(1), s.Basis(0))
			})).Role(ui.RoleTab).Label(label).Focusable().OnClick(func() {
				kind.Set(t)
				errMsg.Set("")
			}).Children(func() {
				ui.Show(chosen, func() {
					ui.Box().Style(sendTypePill)
				})
				ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
					if chosen() {
						return tint
					}
					return cTextMuted
				}), s.NoShrink(true))
				ui.Text(label)
			})
		}
		tab(vault.SendTypeText, locales.SendTypeText(), theme.NoteIcon, cAccent)
		tab(vault.SendTypeFile, locales.SendTypeFile(), paperclipSVG, cTeal)
	})
}

func (a *app) sendEditorFileSection(
	editing bool,
	name, stagedFileName, stagedFileSize, errMsg *ui.Signal[string],
	onBytes func([]byte),
) {
	ui.Column().Style(s.Gap(8)).Children(func() {
		if editing {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
				s.Padding(9, 12), s.Radius(9), s.Background(cCardBg),
				s.BorderWidth(1), s.BorderColor(cCardBorder),
			).Children(func() {
				ui.Icon(paperclipSVG).Style(s.Width(15), s.Height(15), s.TextColor(cTeal), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
					ui.Text(func() string { return stagedFileName.Get() }).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
					ui.Text(locales.SendEditorFileImmutable()).Style(dlgHint)
				})
			})
			return
		}
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
			s.Padding(10, 12), s.Radius(9), s.Background(cCardBg),
			s.BorderWidth(1), s.BorderColor(cInputBorder),
		).Children(func() {
			ui.Box().Style(
				s.Width(32), s.Height(32), s.Radius(8), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.Background(cTealSoft),
			).Children(func() {
				ui.Icon(paperclipSVG).Style(s.Width(15), s.Height(15), s.TextColor(cTeal))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					if fn := stagedFileName.Get(); fn != "" {
						return fn
					}
					return locales.SendEditorChooseFile()
				}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
				ui.Text(func() string {
					if sz := stagedFileSize.Get(); sz != "" {
						return sz
					}
					return locales.SendEditorFileHint()
				}).Style(dlgHint, s.SingleLine(true))
			})
			ui.Row().Style(heroButton, s.NoShrink(true)).Role(ui.RoleButton).Label(locales.SendEditorChooseFile()).Focusable().
				OnClick(func() {
					errMsg.Set("")
					a.pickSendFile(func(fn string, data []byte, pickErr string) {
						if pickErr != "" {
							errMsg.Set(pickErr)
							return
						}
						onBytes(data)
						stagedFileName.Set(fn)
						stagedFileSize.Set(formatByteSize(len(data)))
						if strings.TrimSpace(name.Peek()) == "" {
							name.Set(fn)
						}
					})
				}).Children(func() {
				ui.Text(func() string {
					if stagedFileName.Get() != "" {
						return locales.SendEditorChangeFile()
					}
					return locales.SendEditorChooseFile()
				})
			})
		})
	})
}

func (a *app) sendEditorOptionsSection(
	editing, hasExistingPassword bool,
	optionsOpen *ui.Signal[bool],
	gen *generatorState,
	password *ui.Signal[string],
	showPassword *ui.Signal[bool],
	expPreset *ui.Signal[string],
	expOptions func() []string,
	expOptionLabel func(string) string,
	notes *ui.Signal[string],
	hideEmail, disabled *ui.Signal[bool],
) {
	ui.Column().Style(dlgSection, s.Padding(0), s.Gap(0), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Padding(11, 14), s.Hover(s.Background(cHoverBg.Alpha(0.6))),
			s.Cursor(s.CursorPointer), uiColorFast,
		).Role(ui.RoleButton).Label(locales.SendEditorOptionsToggle()).Focusable().OnClick(func() {
			optionsOpen.Set(!optionsOpen.Peek())
		}).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.SendEditorOptionsToggle()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
			})
			ui.Icon(chevronSVG).Style(
				s.Width(12), s.Height(12), s.TextColor(cTextMuted),
				s.Rotate(func() float32 {
					if optionsOpen.Get() {
						return 180
					}
					return 0
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
			)
		})

		ui.Show(optionsOpen.Get, func() {
			ui.Column().Style(s.Padding(12, 14, 14, 14), s.Gap(11), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
				ui.Row().Style(dlgRow).Children(func() {
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						pwPlaceholder := locales.SendEditorPasswordPlaceholder()
						if editing && hasExistingPassword {
							pwPlaceholder = locales.SendEditorPasswordKeepPlaceholder()
						}
						ui.Field(locales.SendEditorPasswordLabel(), func() {
							ui.Box().Style(s.Width(s.Fill)).Children(func() {
								ui.TextInput(password).
									Placeholder(pwPlaceholder).
									Password(func() bool { return !showPassword.Get() }).
									Style(dlgInputMono, s.PaddingRight(96))
								ui.Row().Style(s.Position(s.Absolute), s.Right(4), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Gap(3)).Children(func() {
									ui.Row().Style(dlgGenBtn).Role(ui.RoleButton).Label(locales.EditorGeneratePassword()).Focusable().
										OnClick(func() {
											a.generateIntoEditor(gen, password, showPassword)
										}).Children(func() {
										ui.Text(locales.EditorGenerate())
									})
									ui.Box().Style(
										s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
										s.TextColor(cTextMuted), s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
									).Role(ui.RoleButton).Label(func() string { return eyeLabel(showPassword) }).Focusable().
										OnClick(func() { showPassword.Set(!showPassword.Peek()) }).Children(func() {
										ui.Icon(func() *ui.SVG {
											if showPassword.Get() {
												return eyeOffSVG
											}
											return eyeSVG
										}).Style(s.Width(13), s.Height(13))
									})
								})
							})
						})
					})
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						ui.Field(locales.SendEditorExpirationLabel(), func() {
							ui.SelectNamed(expPreset, expOptions, expOptionLabel).Label(locales.SendEditorExpirationLabel()).Style(dlgSelect)
						})
					})
				})
				a.strengthMeter(password)
				a.generatorEditorFooterRow(gen)
				a.generatorHistoryLauncher(func() {
					a.openGeneratorHistoryModal(func(e generatorHistoryEntry) {
						password.Set(e.Value)
						showPassword.Set(true)
						gen.current.Set(crypto.GeneratedPassword{Value: e.Value, Algorithm: e.Algorithm, Bits: e.Bits, Config: e.Config})
						gen.currentID.Set(e.ID)
						gen.draftID.Set("")
						gen.revealed.Set(true)
					})
				}, true)
				a.generatorOptions(gen, true, false)
				a.textField(locales.SendEditorNotesLabel(), notes, locales.SendEditorNotesPlaceholder(), false)
				ui.Checkbox(hideEmail, locales.SendEditorHideEmail()).Style(s.FontSize(12), s.TextColor(cTextSecondary))
				if editing {
					ui.Checkbox(disabled, locales.SendEditorDisable()).Style(s.FontSize(12), s.TextColor(cTextSecondary))
				}
			})
		})
	})
}

func (a *app) sendPasswordDownloadDialog(panel ui.Element, req *sendDownloadPrompt) {
	pw := ui.NewSignal("")
	errMsg := ui.NewSignal("")
	busy := ui.NewSignal(false)

	closeDlg := func() {
		if busy.Peek() {
			return
		}
		a.sendPasswordPrompt.Set(nil)
	}

	submit := func() {
		if busy.Peek() {
			return
		}
		val := pw.Peek()
		if val == "" {
			errMsg.Set(locales.AuthErrWrongPassword())
			return
		}
		errMsg.Set("")
		busy.Set(true)
		a.downloadSendFileWithPassword(req.Send, val, func(msg string) {
			busy.Set(false)
			if msg != "" {
				errMsg.Set(msg)
				return
			}
			a.sendPasswordPrompt.Set(nil)
		})
	}

	panel.Style(s.Width(420), s.MaxWidth(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.SendDownloadPasswordTitle()).Style(dlgTitle)
				ui.Text(locales.SendDownloadPasswordSub(req.Send.Name)).Style(dlgSub, s.Wrap(true))
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
				OnClick(closeDlg).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Field(locales.FieldPassword(), func() {
			ui.TextInput(pw).Password(true).Placeholder(locales.FieldPassword()).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						submit()
						return true
					}
					return false
				}).AutoFocus().Style(dlgInputMono)
		})

		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(func() string { return errMsg.Get() }).Style(dlgError, s.Wrap(true))
		})

		ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.Button(func() string {
				if busy.Get() {
					return locales.SendEditorSaving()
				}
				return locales.SendDownloadButton()
			}).Style(dlgSave).Disabled(busy.Get).OnClick(submit)
		})
	})
}

func sendPresetLabel(code string) string {
	switch code {
	case sendPreset1h:
		return locales.SendEditorPreset1Hour()
	case sendPreset1d:
		return locales.SendEditorPreset1Day()
	case sendPreset2d:
		return locales.SendEditorPreset2Days()
	case sendPreset3d:
		return locales.SendEditorPreset3Days()
	case sendPreset30d:
		return locales.SendEditorPreset30Days()
	}
	return locales.SendEditorPreset7Days()
}

func resolveSendDuration(preset string, now time.Time, fallback time.Time) time.Time {
	switch preset {
	case sendPresetKeep:
		if !fallback.IsZero() {
			return fallback
		}
		return now.Add(7 * 24 * time.Hour)
	case sendPreset1h:
		return now.Add(1 * time.Hour)
	case sendPreset1d:
		return now.Add(24 * time.Hour)
	case sendPreset2d:
		return now.Add(48 * time.Hour)
	case sendPreset3d:
		return now.Add(72 * time.Hour)
	case sendPreset30d:
		return now.Add(30 * 24 * time.Hour)
	default:
		return now.Add(7 * 24 * time.Hour)
	}
}
