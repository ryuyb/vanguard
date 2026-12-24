package app

import (
	"errors"
	"fmt"
	"strings"

	"vanguard/internal/portability"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

/* Import Data Dialog */

type importFormatChoice struct {
	format portability.Format
	label  func() string
}

var importFormatChoices = []importFormatChoice{
	{portability.FormatAuto, locales.ImportFormatAuto},
	{portability.FormatBitwardenJSON, locales.ImportFormatBWJSON},
	{portability.FormatBitwardenZIP, locales.ImportFormatBWZIP},
	{portability.FormatBitwardenCSV, locales.ImportFormatBWCSV},
	{portability.Format1Password1PUX, locales.ImportFormat1PUX},
	{portability.Format1PasswordCSV, locales.ImportFormat1PCSV},
	{portability.FormatAppleCSV, locales.ImportFormatAppleCSV},
	{portability.FormatChromeCSV, locales.ImportFormatChromeCSV},
	{portability.FormatFirefoxCSV, locales.ImportFormatFirefoxCSV},
}

func importFormatLabels() []string {
	out := make([]string, len(importFormatChoices))
	for i, c := range importFormatChoices {
		out[i] = c.label()
	}
	return out
}

func importFormatForLabel(label string) portability.Format {
	for _, c := range importFormatChoices {
		if c.label() == label {
			return c.format
		}
	}
	return portability.FormatAuto
}

type importDialogState struct {
	a *app

	selectedFormatLabel *ui.Signal[string]
	fileName            *ui.Signal[string]
	fileSize            *ui.Signal[int]
	rawBytes            *ui.Signal[[]byte]

	needPassword *ui.Signal[bool]
	decryptBusy  *ui.Signal[bool]
	filePwd      *ui.Signal[string]
	showFilePwd  *ui.Signal[bool]
	unlockErr    *ui.Signal[string]

	bundleSig         *ui.Signal[*portability.ImportBundle]
	targetFolderLabel *ui.Signal[string]
	skipDuplicates    *ui.Signal[bool]
	warningsOpen      *ui.Signal[bool]
	importErr         *ui.Signal[string]
	planMemo          *ui.Memo[portability.ImportPlan]
}

func (a *app) newImportDialogState() *importDialogState {
	st := &importDialogState{
		a:                   a,
		selectedFormatLabel: ui.NewSignal(locales.ImportFormatAuto()),
		fileName:            ui.NewSignal(""),
		fileSize:            ui.NewSignal(0),
		rawBytes:            ui.NewSignalFunc([]byte(nil), func(x, y []byte) bool { return len(x) == 0 && len(y) == 0 }),
		needPassword:        ui.NewSignal(false),
		decryptBusy:         ui.NewSignal(false),
		filePwd:             ui.NewSignal(""),
		showFilePwd:         ui.NewSignal(false),
		unlockErr:           ui.NewSignal(""),
		bundleSig:           ui.NewSignalFunc[*portability.ImportBundle](nil, func(x, y *portability.ImportBundle) bool { return x == y }),
		targetFolderLabel:   ui.NewSignal(locales.ImportTargetFolderKeep()),
		skipDuplicates:      ui.NewSignal(true),
		warningsOpen:        ui.NewSignal(false),
		importErr:           ui.NewSignal(""),
	}
	st.planMemo = ui.NewMemoFunc(func() portability.ImportPlan {
		b := st.bundleSig.Get()
		if b == nil {
			return portability.ImportPlan{}
		}
		target := st.targetFolderLabel.Get()
		if target == locales.ImportTargetFolderKeep() {
			target = ""
		}
		return portability.PlanImport(a.vault.Get(), b, target, st.skipDuplicates.Get())
	}, func(x, y portability.ImportPlan) bool {
		return x.Bundle == y.Bundle &&
			x.TargetFolder == y.TargetFolder &&
			x.SkipDuplicates == y.SkipDuplicates &&
			x.DuplicateCount == y.DuplicateCount &&
			x.ToImportCount == y.ToImportCount &&
			x.AttachmentCount == y.AttachmentCount &&
			len(x.NewFolders) == len(y.NewFolders) &&
			len(x.ReusedFolders) == len(y.ReusedFolders)
	})
	return st
}

func (st *importDialogState) parseCurrent(pwd string) {
	data := st.rawBytes.Peek()
	if len(data) == 0 {
		return
	}
	fmtChoice := importFormatForLabel(st.selectedFormatLabel.Peek())
	st.importErr.Set("")
	st.unlockErr.Set("")
	st.decryptBusy.Set(true)
	st.a.parseImportFileAsync(st.fileName.Peek(), data, fmtChoice, pwd, func(b *portability.ImportBundle, err error) {
		st.decryptBusy.Set(false)
		if err != nil {
			if errors.Is(err, portability.ErrPasswordRequired) {
				st.bundleSig.Set(nil)
				st.needPassword.Set(true)
				return
			}
			if errors.Is(err, portability.ErrWrongPassword) {
				st.needPassword.Set(true)
				st.unlockErr.Set(locales.ImportErrWrongPassword())
				return
			}
			st.bundleSig.Set(nil)
			st.needPassword.Set(false)
			st.importErr.Set(friendlyImportError(err))
			return
		}
		st.needPassword.Set(false)
		st.filePwd.Set("")
		st.warningsOpen.Set(false)
		st.bundleSig.Set(b)
	})
}

func (st *importDialogState) pickFile() {
	if st.a.importBusy.Peek() {
		return
	}
	st.a.pickImportFile(func(name string, data []byte, errMsg string) {
		if errMsg != "" {
			st.importErr.Set(errMsg)
			return
		}
		st.fileName.Set(name)
		st.fileSize.Set(len(data))
		st.rawBytes.Set(data)
		st.bundleSig.Set(nil)
		st.needPassword.Set(false)
		st.filePwd.Set("")
		st.unlockErr.Set("")
		st.importErr.Set("")
		st.parseCurrent("")
	})
}

func (st *importDialogState) unlockEncrypted() {
	if st.decryptBusy.Peek() {
		return
	}
	pwd := st.filePwd.Peek()
	if pwd == "" {
		st.unlockErr.Set(locales.ExportErrFilePwdRequired())
		return
	}
	st.parseCurrent(pwd)
}

func (st *importDialogState) closeDialog() {
	if st.a.importCancel != nil {
		st.a.importCancel()
		st.a.importCancel = nil
	}
	st.filePwd.Set("")
	st.a.importBusy.Set(false)
	st.a.importOpen.Set(false)
}

func (st *importDialogState) submitImport() {
	if st.a.importBusy.Peek() {
		return
	}
	plan := st.planMemo.Peek()
	if plan.Bundle == nil || plan.ToImportCount == 0 {
		return
	}
	st.importErr.Set("")
	st.a.executeImport(plan, func(errMsg string) {
		if errMsg != "" {
			st.importErr.Set(errMsg)
		}
	})
}

func (st *importDialogState) folderChoices() []string {
	v := st.a.vault.Peek()
	opts := make([]string, 0, len(v.Folders)+1)
	opts = append(opts, locales.ImportTargetFolderKeep())
	for _, f := range v.Folders {
		opts = append(opts, f.Name)
	}
	return opts
}

func (st *importDialogState) sourceSection() {
	ui.Column().Style(dlgSection).Children(func() {
		ui.Column().Style(dlgField).Children(func() {
			ui.Text(locales.ImportFormatLabel()).Style(dlgLabel)
			ui.Select(st.selectedFormatLabel, importFormatLabels()).
				Label(locales.ImportFormatLabel()).
				Style(dlgSelect)
		})

		ui.Show(func() bool { return st.fileName.Get() == "" }, func() {
			ui.Row().Style(portFileDrop).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(11), s.Grow(1), s.Basis(0)).Children(func() {
					ui.Box().Style(portFileIconBox, s.Background(cInputBg)).Children(func() {
						ui.Icon(fileSVG).Style(s.Width(17), s.Height(17), s.TextColor(cTextMuted))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
						ui.Text(locales.ImportChooseFileTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
						ui.Text(locales.ImportChooseFileHint()).Style(s.FontSize(11.5), s.TextColor(cTextMuted))
					})
				})
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.ImportChooseFileButton()).Focusable().
					OnClick(st.pickFile).
					Children(func() { ui.Text(locales.ImportChooseFileButton()) })
			})
		})

		ui.Show(func() bool { return st.fileName.Get() != "" }, func() {
			ui.Row().Style(portFileDrop).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Grow(1), s.Basis(0)).Children(func() {
					ui.Box().Style(portFileIconBox, s.Background(cAccentSoft)).Children(func() {
						ui.Icon(fileSVG).Style(s.Width(16), s.Height(16), s.TextColor(cAccent))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(func() string { return st.fileName.Get() }).
								Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
							ui.Show(func() bool { return st.bundleSig.Get() != nil || st.needPassword.Get() }, func() {
								ui.Box().Style(portBadge, s.Background(cAccentSoft), s.TextColor(cAccent)).Children(func() {
									ui.Text(func() string {
										if st.needPassword.Get() {
											return locales.ImportFormatBWEncJSON()
										}
										if b := st.bundleSig.Get(); b != nil {
											return formatLabel(b.Format)
										}
										return ""
									})
								})
							})
						})
						ui.Text(func() string {
							sz := formatByteSize(st.fileSize.Get())
							if st.needPassword.Get() {
								return locales.ImportFileLockedMeta(sz)
							}
							return locales.ImportFileParsedMeta(sz)
						}).Style(s.FontSize(11.5), s.TextColor(cTextMuted))
					})
				})
				ui.Show(func() bool { return !st.a.importBusy.Get() }, func() {
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.ImportChangeFileButton()).Focusable().
						OnClick(st.pickFile).
						Children(func() { ui.Text(locales.ImportChangeFileButton()) })
				})
			})
		})
	})
}

func (st *importDialogState) unlockSection() {
	ui.Show(func() bool { return st.needPassword.Get() && !st.a.importBusy.Get() }, func() {
		ui.Column().Style(dlgSection).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(14), s.Height(14), s.TextColor(cAccent))
				ui.Text(locales.ImportUnlockTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
			})
			st.a.passwordField(
				locales.ExportFilePwdLabel(),
				st.filePwd,
				locales.ImportUnlockPlaceholder(),
				st.unlockErr,
				st.showFilePwd,
				true,
				st.unlockEncrypted,
			)
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
				ui.Text(locales.ImportUnlockHint()).Style(dlgHint, s.Grow(1), s.Basis(0), s.Wrap(true))
				ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.ImportUnlockButton()).Focusable().
					OnClick(st.unlockEncrypted).
					Children(func() {
						ui.Text(func() string {
							if st.decryptBusy.Get() {
								return locales.ImportUnlockingButton()
							}
							return locales.ImportUnlockButton()
						})
					})
			})
		})
	})
}

func (st *importDialogState) previewSection() {
	ui.Show(func() bool { return st.bundleSig.Get() != nil && !st.a.importBusy.Get() }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Column().Style(dlgSection).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(strings.ToUpper(locales.ImportPreviewSection())).Style(dlgSectionHead)
					ui.Text(func() string {
						p := st.planMemo.Get()
						return locales.ImportPreviewSummary(p.Counts.Total(), len(p.NewFolders)+len(p.ReusedFolders))
					}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
				})

				ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6)).Children(func() {
					typePill(vault.TypeLogin, func() int { return st.planMemo.Get().Counts.Login })
					typePill(vault.TypeNote, func() int { return st.planMemo.Get().Counts.Note })
					typePill(vault.TypeCard, func() int { return st.planMemo.Get().Counts.Card })
					typePill(vault.TypeIdentity, func() int { return st.planMemo.Get().Counts.Identity })
					typePill(vault.TypeSSHKey, func() int { return st.planMemo.Get().Counts.SSHKey })
					typePill(vault.TypeBankAccount, func() int { return st.planMemo.Get().Counts.BankAccount })
					typePill(vault.TypeDriversLicense, func() int { return st.planMemo.Get().Counts.DriversLicense })
					typePill(vault.TypePassport, func() int { return st.planMemo.Get().Counts.Passport })
					ui.Show(func() bool { return st.planMemo.Get().AttachmentCount > 0 }, func() {
						ui.Row().Style(portTypePill, s.Background(cHoverBg), s.TextColor(cTextSecondary)).Children(func() {
							ui.Icon(paperclipSVG).Style(s.Width(11), s.Height(11), s.NoShrink(true))
							ui.Text(func() string {
								return locales.ImportPreviewAttachments(st.planMemo.Get().AttachmentCount)
							})
						})
					})
				})

				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
				).Children(func() {
					ui.Text(func() string {
						p := st.planMemo.Get()
						return locales.ImportFolderSummary(len(p.NewFolders), len(p.ReusedFolders))
					}).Style(s.FontSize(11.5), s.TextColor(cTextSecondary))

					ui.Show(func() bool {
						b := st.bundleSig.Get()
						return b != nil && len(b.Warnings) > 0
					}, func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).
							Role(ui.RoleButton).Focusable().
							OnClick(func() { st.warningsOpen.Set(!st.warningsOpen.Peek()) }).
							Children(func() {
								ui.Text(func() string {
									b := st.bundleSig.Get()
									if b == nil {
										return ""
									}
									return locales.ImportWarningsToggle(len(b.Warnings))
								}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cWarning))
							})
					})
				})

				ui.Show(st.warningsOpen.Get, func() {
					ui.Column().Style(portWarnBox).Children(func() {
						ui.For(func() []portability.ImportWarning {
							b := st.bundleSig.Get()
							if b == nil {
								return nil
							}
							if len(b.Warnings) > 5 {
								return b.Warnings[:5]
							}
							return b.Warnings
						}, func(w portability.ImportWarning) string {
							return fmt.Sprintf("%d:%s:%s", w.Row, w.ItemName, w.Message)
						}, func(w portability.ImportWarning) {
							line := w.Message
							if w.ItemName != "" {
								line = w.ItemName + ": " + w.Message
							}
							ui.Text("• "+line).Style(s.FontSize(11), s.TextColor(cTextSecondary), s.Wrap(true))
						})
					})
				})
			})

			ui.Column().Style(dlgSection).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
					ui.Text(locales.ImportTargetFolderLabel()).Style(dlgLabel, s.NoShrink(true))
					ui.Select(st.targetFolderLabel, st.folderChoices()).
						Label(locales.ImportTargetFolderLabel()).
						Style(dlgSelect, s.Width(240))
				})
				ui.Column().Style(s.Gap(4), s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Checkbox(st.skipDuplicates, locales.ImportSkipDuplicates()).Style(s.FontSize(12.5))
						ui.Show(func() bool { return st.planMemo.Get().DuplicateCount > 0 }, func() {
							ui.Box().Style(portBadge, s.Background(cHoverBg), s.TextColor(cTextSecondary)).Children(func() {
								ui.Text(func() string {
									return locales.ImportDuplicatesDetected(st.planMemo.Get().DuplicateCount)
								})
							})
						})
					})
					ui.Text(locales.ImportSkipDuplicatesDesc()).Style(dlgHint, s.PaddingLeft(22), s.Wrap(true))
				})
			})
		})
	})
}

func (st *importDialogState) progressSection() {
	ui.Show(st.a.importBusy.Get, func() {
		ui.Column().Style(dlgSection).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(locales.ImportProgressTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
				ui.Text(func() string {
					p := st.a.importProgress.Get()
					pct := 0
					if p.Total > 0 {
						pct = p.Done * 100 / p.Total
					}
					return fmt.Sprintf("%d / %d (%d%%)", p.Done, p.Total, pct)
				}).Style(s.FontSize(12), s.Font("SF Mono"), s.FontWeight(s.Semibold), s.TextColor(cAccent))
			})
			ui.Row().Style(portProgressTrack).Children(func() {
				ui.Box().Style(portProgressFill, s.Dynamic(func() s.Attr {
					p := st.a.importProgress.Get()
					pct := float32(8)
					if p.Total > 0 && p.Done > 0 {
						pct = float32(p.Done*100) / float32(p.Total)
						if pct < 8 {
							pct = 8
						}
					}
					return s.Width(s.Percent(pct))
				}))
			})
			ui.Text(func() string {
				p := st.a.importProgress.Get()
				return locales.ImportProgressBatch(p.Batch, p.TotalBatches)
			}).Style(dlgHint)
		})
	})
}

func (st *importDialogState) footer() {
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Row().Style(dlgFootNote).Children(func() {
			ui.Icon(shieldSVG).Style(s.Width(12), s.Height(12))
			ui.Text(locales.ImportFootNote())
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
				OnClick(st.closeDialog).
				Children(func() { ui.Text(locales.CommonCancel()) })

			canImport := func() bool {
				if st.a.importBusy.Get() || st.needPassword.Get() {
					return false
				}
				return st.planMemo.Get().ToImportCount > 0
			}
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if canImport() {
					return dlgSave
				}
				return portSaveDisabled
			})).Role(ui.RoleButton).Label(locales.ImportDialogTitle()).Focusable().
				OnClick(st.submitImport).
				Children(func() {
					ui.Text(func() string {
						if st.a.importBusy.Get() {
							return locales.ImportBusy()
						}
						if st.needPassword.Get() {
							return locales.ImportSubmitNeedUnlock()
						}
						p := st.planMemo.Get()
						if p.Bundle == nil {
							return locales.ImportSubmitEmpty()
						}
						if p.ToImportCount == 0 {
							return locales.ImportSubmitNoNew()
						}
						return locales.ImportSubmitCount(p.ToImportCount)
					})
				})
		})
	})
}

func (a *app) importDialog() {
	ui.Dialog(a.importOpen, func(panel ui.Element) {
		panel.Label(locales.ImportDialogTitle()).Style(dialogAnim)
		st := a.newImportDialogState()

		// Re-parse automatically if user switches the source format after picking a file.
		ui.Watch(st.selectedFormatLabel.Get, func(cur, prev string) {
			if cur != prev && len(st.rawBytes.Peek()) > 0 && !a.importBusy.Peek() {
				st.parseCurrent("")
			}
		})

		ui.Column().Style(portImportBody).Children(func() {
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(importSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(locales.ImportDialogTitle()).Style(dlgTitle)
					ui.Text(locales.ImportDialogSubtitle()).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
					OnClick(st.closeDialog).
					Children(func() { ui.Icon(closeSVG).Style(s.Width(14), s.Height(14)) })
			})

			st.sourceSection()
			st.unlockSection()
			st.previewSection()
			st.progressSection()

			ui.Show(func() bool { return st.importErr.Get() != "" }, func() {
				ui.Text(func() string { return st.importErr.Get() }).Style(dlgError, s.Wrap(true))
			})

			st.footer()
		})
	})
}

func typePill(t vault.CipherType, count func() int) {
	col := theme.TypeColor(t)
	ui.Show(func() bool { return count() > 0 }, func() {
		ui.Row().Style(portTypePill, s.Background(col.Alpha(0.12)), s.TextColor(col)).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(col))
			ui.Text(func() string {
				return fmt.Sprintf("%s %d", typeGroupLabel(t), count())
			})
		})
	})
}
