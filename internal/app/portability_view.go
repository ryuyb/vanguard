package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"vanguard/internal/portability"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type exportFmtPillMatch struct{}

var (
	portExportBody = s.Of(s.Width(480), s.MaxWidth(s.Fill), s.Gap(14))
	portImportBody = s.Of(s.Width(520), s.MaxWidth(s.Fill), s.Gap(14))

	portSegTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3), s.Width(s.Fill),
		s.Padding(3), s.Radius(10), s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	portSegOpt = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Grow(1), s.Basis(0), s.Height(30), s.Radius(7),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	portSegOptOn = s.Of(
		portSegOpt,
		s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
	)
	portSegPill = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(7), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: exportFmtPillMatch{}}),
	)

	portBadge = s.Of(
		s.Padding(2, 8), s.Radius(99), s.NoShrink(true),
		s.FontSize(11), s.FontWeight(s.Medium),
	)
	portBanner = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(9),
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(10),
	)
	portBannerText = s.Of(
		s.Grow(1), s.Basis(0), s.FontSize(12), s.LineHeight(1.45),
		s.TextColor(cTextPrimary), s.Wrap(true),
	)

	portFileDrop = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12),
		s.Width(s.Fill), s.Padding(12, 14), s.Radius(10),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
	)
	portFileIconBox = s.Of(
		s.Width(34), s.Height(34), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	)
	portTypePill = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
		s.Padding(3, 9), s.Radius(99), s.FontSize(11.5), s.FontWeight(s.Medium),
	)
	portProgressTrack = s.Of(
		s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(7), s.Radius(99),
		s.Overflow(s.Clip), s.Background(cHoverBg),
	)
	portProgressFill = s.Of(
		s.Height(s.Fill), s.Radius(99), s.Background(cAccent),
	)
	portWarnBox = s.Of(
		s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Gap(4),
		s.Background(cWarning.Alpha(0.11)),
	)
	portSaveDisabled = s.Of(
		dlgSave, s.Opacity(0.45), s.Hover(s.Background(cAccent)),
	)
)

/* Export Vault Dialog */

func (a *app) exportDialog() {
	ui.Dialog(a.exportOpen, func(panel ui.Element) {
		panel.Label(locales.ExportDialogTitle()).Style(dialogAnim)

		format := ui.NewSignal(portability.FormatBitwardenEncryptedJSON)
		filePwd := ui.NewSignal("")
		filePwdConfirm := ui.NewSignal("")
		masterPwd := ui.NewSignal("")
		showFilePwd := ui.NewSignal(false)
		showFileConfirm := ui.NewSignal(false)
		showMasterPwd := ui.NewSignal(false)
		filePwdErr := ui.NewSignal("")
		fileConfirmErr := ui.NewSignal("")
		masterErr := ui.NewSignal("")
		exportErr := ui.NewSignal("")

		closeDlg := func() {
			if a.exportBusy.Peek() {
				return
			}
			filePwd.Set("")
			filePwdConfirm.Set("")
			masterPwd.Set("")
			a.exportOpen.Set(false)
		}

		var confirmEl, masterEl ui.Element
		submit := func() {
			if a.exportBusy.Peek() {
				return
			}
			f := format.Peek()
			ok := true
			fp := filePwd.Peek()
			fc := filePwdConfirm.Peek()
			mp := masterPwd.Peek()

			if f == portability.FormatBitwardenEncryptedJSON {
				switch {
				case fp == "":
					filePwdErr.Set(locales.ExportErrFilePwdRequired())
					ok = false
				case utf8.RuneCountInString(fp) < 8:
					filePwdErr.Set(locales.ExportErrFilePwdShort())
					ok = false
				default:
					filePwdErr.Set("")
				}
				switch {
				case fc == "":
					fileConfirmErr.Set(locales.ExportErrFilePwdConfirm())
					ok = false
				case fc != fp:
					fileConfirmErr.Set(locales.ExportErrFilePwdMismatch())
					ok = false
				default:
					fileConfirmErr.Set("")
				}
			} else {
				filePwdErr.Set("")
				fileConfirmErr.Set("")
			}

			if mp == "" {
				masterErr.Set(locales.ExportErrMasterRequired())
				ok = false
			} else {
				masterErr.Set("")
			}
			if !ok {
				return
			}

			exportErr.Set("")
			a.performExport(f, fp, mp, func(errMsg string) {
				if errMsg == "" {
					filePwd.Set("")
					filePwdConfirm.Set("")
					masterPwd.Set("")
					return
				}
				if errMsg == locales.AuthErrWrongPassword() {
					masterErr.Set(errMsg)
				} else {
					exportErr.Set(errMsg)
				}
			})
		}

		activeCounts := func() (total, csvSupported, folders, attachments int) {
			v := a.vault.Get()
			folders = len(v.Folders)
			for _, c := range v.Ciphers {
				if c.Deleted() {
					continue
				}
				total++
				attachments += len(c.Attachments)
				if c.Type == vault.TypeLogin || c.Type == vault.TypeNote {
					csvSupported++
				}
			}
			return total, csvSupported, folders, attachments
		}

		ui.Column().Style(portExportBody).Children(func() {
			// Header
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(exportSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(locales.ExportDialogTitle()).Style(dlgTitle)
					ui.Text(func() string {
						total, _, folders, _ := activeCounts()
						return locales.ExportDialogSubtitle(total, folders)
					}).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
					OnClick(closeDlg).
					Children(func() { ui.Icon(closeSVG).Style(s.Width(14), s.Height(14)) })
			})

			// Format segmented selector + status badge
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(locales.ExportFormatLabel()).Style(dlgLabel)
					ui.Box().Style(portBadge, s.Dynamic(func() s.Attr {
						switch format.Get() {
						case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
							return s.Of(s.Background(cDanger.Alpha(0.10)), s.TextColor(cDanger))
						case portability.FormatBitwardenCSV:
							return s.Of(s.Background(cWarning.Alpha(0.12)), s.TextColor(cWarning))
						default:
							return s.Of(s.Background(cSuccessSoft), s.TextColor(cSuccess))
						}
					})).Children(func() {
						ui.Text(func() string {
							switch format.Get() {
							case portability.FormatBitwardenJSON:
								return locales.ExportBadgePlain()
							case portability.FormatBitwardenZIP:
								return locales.ExportBadgeZIP()
							case portability.FormatBitwardenCSV:
								return locales.ExportBadgeCSV()
							default:
								return locales.ExportBadgeEncrypted()
							}
						})
					})
				})

				ui.Row().Style(portSegTrack).Children(func() {
					for _, opt := range []struct {
						val   portability.Format
						label func() string
						icon  *ui.SVG
					}{
						{portability.FormatBitwardenEncryptedJSON, locales.ExportFormatEncJSON, lockSVG},
						{portability.FormatBitwardenJSON, locales.ExportFormatPlainJSON, nil},
						{portability.FormatBitwardenZIP, locales.ExportFormatZIP, nil},
						{portability.FormatBitwardenCSV, locales.ExportFormatCSV, nil},
					} {
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if format.Get() == opt.val {
								return portSegOptOn
							}
							return portSegOpt
						})).Role(ui.RoleButton).Label(opt.label()).Focusable().
							OnClick(func() {
								format.Set(opt.val)
								exportErr.Set("")
							}).
							Children(func() {
								ui.Show(func() bool { return format.Get() == opt.val }, func() {
									ui.Box().Style(portSegPill)
								})
								if opt.icon != nil {
									ui.Icon(opt.icon).Style(s.Width(12), s.Height(12), s.NoShrink(true))
								}
								ui.Text(opt.label)
							})
					}
				})
			})

			// Dynamic info / warning banner
			ui.Row().Style(portBanner, s.Dynamic(func() s.Attr {
				switch format.Get() {
				case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
					return s.Background(cDanger.Alpha(0.09))
				case portability.FormatBitwardenCSV:
					return s.Background(cWarning.Alpha(0.11))
				default:
					return s.Background(cAccentSoft)
				}
			})).Children(func() {
				ui.Icon(func() *ui.SVG {
					if format.Get() == portability.FormatBitwardenEncryptedJSON {
						return shieldSVG
					}
					return warnSVG
				}).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.MarginTop(1), s.TextColor(func() s.Color {
					switch format.Get() {
					case portability.FormatBitwardenJSON, portability.FormatBitwardenZIP:
						return cDanger
					case portability.FormatBitwardenCSV:
						return cWarning
					default:
						return cAccent
					}
				}))
				ui.Text(func() string {
					total, sup, _, atts := activeCounts()
					switch format.Get() {
					case portability.FormatBitwardenJSON:
						return locales.ExportBannerPlain()
					case portability.FormatBitwardenZIP:
						return locales.ExportBannerZIP(atts)
					case portability.FormatBitwardenCSV:
						return locales.ExportBannerCSV(sup, total)
					default:
						if atts > 0 {
							return locales.ExportBannerEncryptedWithAttachments(atts)
						}
						return locales.ExportBannerEncrypted()
					}
				}).Style(portBannerText)
			})

			// File encryption password section (Encrypted JSON only)
			ui.Show(func() bool { return format.Get() == portability.FormatBitwardenEncryptedJSON }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(strings.ToUpper(locales.ExportFilePwdSection())).Style(dlgSectionHead)
					a.passwordField(
						locales.ExportFilePwdLabel(),
						filePwd,
						locales.ExportFilePwdPlaceholder(),
						filePwdErr,
						showFilePwd,
						true,
						func() {
							if confirmEl.Valid() {
								confirmEl.Focus()
							}
						},
					)
					confirmEl = a.passwordField(
						locales.ExportFilePwdConfirmLabel(),
						filePwdConfirm,
						locales.ExportFilePwdConfirmPlaceholder(),
						fileConfirmErr,
						showFileConfirm,
						false,
						func() {
							if masterEl.Valid() {
								masterEl.Focus()
							}
						},
					)
					ui.Text(locales.ExportFilePwdHint()).Style(dlgHint, s.Wrap(true))
				})
			})

			// Master password re-authentication section
			ui.Column().Style(dlgSection).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(strings.ToUpper(locales.ExportVerifySection())).Style(dlgSectionHead)
					if email := a.user.Email; email != "" {
						ui.Text(email).Style(s.FontSize(11), s.TextColor(cTextMuted))
					}
				})
				masterEl = a.passwordField(
					locales.ExportMasterPwdLabel(),
					masterPwd,
					locales.ExportMasterPwdPlaceholder(),
					masterErr,
					showMasterPwd,
					false,
					submit,
				)
			})

			ui.Show(func() bool { return exportErr.Get() != "" }, func() {
				ui.Text(func() string { return exportErr.Get() }).Style(dlgError, s.Wrap(true))
			})

			// Footer
			ui.Row().Style(dlgFoot).Children(func() {
				ui.Row().Style(dlgFootNote).Children(func() {
					ui.Icon(lockSVG).Style(s.Width(12), s.Height(12))
					ui.Text(locales.ExportFootNote())
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
						OnClick(closeDlg).
						Children(func() { ui.Text(locales.CommonCancel()) })
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if a.exportBusy.Get() {
							return portSaveDisabled
						}
						return dlgSave
					})).Role(ui.RoleButton).Label(locales.ExportDialogTitle()).Focusable().
						OnClick(submit).
						Children(func() {
							ui.Text(func() string {
								if a.exportBusy.Get() {
									return locales.ExportBusy()
								}
								switch format.Get() {
								case portability.FormatBitwardenJSON:
									return locales.ExportSubmitPlain()
								case portability.FormatBitwardenZIP:
									return locales.ExportSubmitZIP()
								case portability.FormatBitwardenCSV:
									return locales.ExportSubmitCSV()
								default:
									return locales.ExportSubmitEncrypted()
								}
							})
						})
				})
			})
		})
	})
}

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

func (a *app) importDialog() {
	ui.Dialog(a.importOpen, func(panel ui.Element) {
		panel.Label(locales.ImportDialogTitle()).Style(dialogAnim)

		selectedFormatLabel := ui.NewSignal(locales.ImportFormatAuto())
		fileName := ui.NewSignal("")
		fileSize := ui.NewSignal(0)
		rawBytes := ui.NewSignalFunc([]byte(nil), func(x, y []byte) bool { return len(x) == 0 && len(y) == 0 })

		needPassword := ui.NewSignal(false)
		decryptBusy := ui.NewSignal(false)
		filePwd := ui.NewSignal("")
		showFilePwd := ui.NewSignal(false)
		unlockErr := ui.NewSignal("")

		bundleSig := ui.NewSignalFunc[*portability.ImportBundle](nil, func(x, y *portability.ImportBundle) bool { return x == y })
		targetFolderLabel := ui.NewSignal(locales.ImportTargetFolderKeep())
		skipDuplicates := ui.NewSignal(true)
		warningsOpen := ui.NewSignal(false)
		importErr := ui.NewSignal("")

		planMemo := ui.NewMemoFunc(func() portability.ImportPlan {
			b := bundleSig.Get()
			if b == nil {
				return portability.ImportPlan{}
			}
			target := targetFolderLabel.Get()
			if target == locales.ImportTargetFolderKeep() {
				target = ""
			}
			return portability.PlanImport(a.vault.Get(), b, target, skipDuplicates.Get())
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

		parseCurrent := func(pwd string) {
			data := rawBytes.Peek()
			if len(data) == 0 {
				return
			}
			fmtChoice := importFormatForLabel(selectedFormatLabel.Peek())
			importErr.Set("")
			unlockErr.Set("")
			decryptBusy.Set(true)
			a.parseImportFileAsync(fileName.Peek(), data, fmtChoice, pwd, func(b *portability.ImportBundle, err error) {
				decryptBusy.Set(false)
				if err != nil {
					if errors.Is(err, portability.ErrPasswordRequired) {
						bundleSig.Set(nil)
						needPassword.Set(true)
						return
					}
					if errors.Is(err, portability.ErrWrongPassword) {
						needPassword.Set(true)
						unlockErr.Set(locales.ImportErrWrongPassword())
						return
					}
					bundleSig.Set(nil)
					needPassword.Set(false)
					importErr.Set(friendlyImportError(err))
					return
				}
				needPassword.Set(false)
				filePwd.Set("")
				warningsOpen.Set(false)
				bundleSig.Set(b)
			})
		}

		// Re-parse automatically if user switches the source format after picking a file.
		ui.Watch(selectedFormatLabel.Get, func(cur, prev string) {
			if cur != prev && len(rawBytes.Peek()) > 0 && !a.importBusy.Peek() {
				parseCurrent("")
			}
		})

		pickFile := func() {
			if a.importBusy.Peek() {
				return
			}
			a.pickImportFile(func(name string, data []byte, errMsg string) {
				if errMsg != "" {
					importErr.Set(errMsg)
					return
				}
				fileName.Set(name)
				fileSize.Set(len(data))
				rawBytes.Set(data)
				bundleSig.Set(nil)
				needPassword.Set(false)
				filePwd.Set("")
				unlockErr.Set("")
				importErr.Set("")
				parseCurrent("")
			})
		}

		unlockEncrypted := func() {
			if decryptBusy.Peek() {
				return
			}
			pwd := filePwd.Peek()
			if pwd == "" {
				unlockErr.Set(locales.ExportErrFilePwdRequired())
				return
			}
			parseCurrent(pwd)
		}

		closeDlg := func() {
			if a.importCancel != nil {
				a.importCancel()
				a.importCancel = nil
			}
			filePwd.Set("")
			a.importBusy.Set(false)
			a.importOpen.Set(false)
		}

		submitImport := func() {
			if a.importBusy.Peek() {
				return
			}
			plan := planMemo.Peek()
			if plan.Bundle == nil || plan.ToImportCount == 0 {
				return
			}
			importErr.Set("")
			a.executeImport(plan, func(errMsg string) {
				if errMsg != "" {
					importErr.Set(errMsg)
				}
			})
		}

		folderChoices := func() []string {
			v := a.vault.Peek()
			opts := make([]string, 0, len(v.Folders)+1)
			opts = append(opts, locales.ImportTargetFolderKeep())
			for _, f := range v.Folders {
				opts = append(opts, f.Name)
			}
			return opts
		}

		ui.Column().Style(portImportBody).Children(func() {
			// Header
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(importSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(locales.ImportDialogTitle()).Style(dlgTitle)
					ui.Text(locales.ImportDialogSubtitle()).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
					OnClick(closeDlg).
					Children(func() { ui.Icon(closeSVG).Style(s.Width(14), s.Height(14)) })
			})

			// Source format & file picker section
			ui.Column().Style(dlgSection).Children(func() {
				ui.Column().Style(dlgField).Children(func() {
					ui.Text(locales.ImportFormatLabel()).Style(dlgLabel)
					ui.Select(selectedFormatLabel, importFormatLabels()).
						Label(locales.ImportFormatLabel()).
						Style(dlgSelect)
				})

				// Empty file picker state
				ui.Show(func() bool { return fileName.Get() == "" }, func() {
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
							OnClick(pickFile).
							Children(func() { ui.Text(locales.ImportChooseFileButton()) })
					})
				})

				// Picked file summary chip
				ui.Show(func() bool { return fileName.Get() != "" }, func() {
					ui.Row().Style(portFileDrop).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Grow(1), s.Basis(0)).Children(func() {
							ui.Box().Style(portFileIconBox, s.Background(cAccentSoft)).Children(func() {
								ui.Icon(fileSVG).Style(s.Width(16), s.Height(16), s.TextColor(cAccent))
							})
							ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
								ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
									ui.Text(func() string { return fileName.Get() }).
										Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
									ui.Show(func() bool { return bundleSig.Get() != nil || needPassword.Get() }, func() {
										ui.Box().Style(portBadge, s.Background(cAccentSoft), s.TextColor(cAccent)).Children(func() {
											ui.Text(func() string {
												if needPassword.Get() {
													return locales.ImportFormatBWEncJSON()
												}
												if b := bundleSig.Get(); b != nil {
													return formatLabel(b.Format)
												}
												return ""
											})
										})
									})
								})
								ui.Text(func() string {
									sz := formatByteSize(fileSize.Get())
									if needPassword.Get() {
										return locales.ImportFileLockedMeta(sz)
									}
									return locales.ImportFileParsedMeta(sz)
								}).Style(s.FontSize(11.5), s.TextColor(cTextMuted))
							})
						})
						ui.Show(func() bool { return !a.importBusy.Get() }, func() {
							ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.ImportChangeFileButton()).Focusable().
								OnClick(pickFile).
								Children(func() { ui.Text(locales.ImportChangeFileButton()) })
						})
					})
				})
			})

			// Step 2: Inline encrypted JSON unlock section
			ui.Show(func() bool { return needPassword.Get() && !a.importBusy.Get() }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
						ui.Icon(lockSVG).Style(s.Width(14), s.Height(14), s.TextColor(cAccent))
						ui.Text(locales.ImportUnlockTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
					})
					a.passwordField(
						locales.ExportFilePwdLabel(),
						filePwd,
						locales.ImportUnlockPlaceholder(),
						unlockErr,
						showFilePwd,
						true,
						unlockEncrypted,
					)
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
						ui.Text(locales.ImportUnlockHint()).Style(dlgHint, s.Grow(1), s.Basis(0), s.Wrap(true))
						ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.ImportUnlockButton()).Focusable().
							OnClick(unlockEncrypted).
							Children(func() {
								ui.Text(func() string {
									if decryptBusy.Get() {
										return locales.ImportUnlockingButton()
									}
									return locales.ImportUnlockButton()
								})
							})
					})
				})
			})

			// Step 3: Preview summary + target folder & dedup options
			ui.Show(func() bool { return bundleSig.Get() != nil && !a.importBusy.Get() }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					// Preview card
					ui.Column().Style(dlgSection).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Text(strings.ToUpper(locales.ImportPreviewSection())).Style(dlgSectionHead)
							ui.Text(func() string {
								p := planMemo.Get()
								return locales.ImportPreviewSummary(p.Counts.Total(), len(p.NewFolders)+len(p.ReusedFolders))
							}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
						})

						// Cipher type count pills
						ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6)).Children(func() {
							typePill(vault.TypeLogin, func() int { return planMemo.Get().Counts.Login })
							typePill(vault.TypeNote, func() int { return planMemo.Get().Counts.Note })
							typePill(vault.TypeCard, func() int { return planMemo.Get().Counts.Card })
							typePill(vault.TypeIdentity, func() int { return planMemo.Get().Counts.Identity })
							typePill(vault.TypeSSHKey, func() int { return planMemo.Get().Counts.SSHKey })
							typePill(vault.TypeBankAccount, func() int { return planMemo.Get().Counts.BankAccount })
							typePill(vault.TypeDriversLicense, func() int { return planMemo.Get().Counts.DriversLicense })
							typePill(vault.TypePassport, func() int { return planMemo.Get().Counts.Passport })
							ui.Show(func() bool { return planMemo.Get().AttachmentCount > 0 }, func() {
								ui.Row().Style(portTypePill, s.Background(cHoverBg), s.TextColor(cTextSecondary)).Children(func() {
									ui.Icon(paperclipSVG).Style(s.Width(11), s.Height(11), s.NoShrink(true))
									ui.Text(func() string {
										return locales.ImportPreviewAttachments(planMemo.Get().AttachmentCount)
									})
								})
							})
						})

						// Folder summary & optional warnings toggle
						ui.Row().Style(
							s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
							s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
						).Children(func() {
							ui.Text(func() string {
								p := planMemo.Get()
								return locales.ImportFolderSummary(len(p.NewFolders), len(p.ReusedFolders))
							}).Style(s.FontSize(11.5), s.TextColor(cTextSecondary))

							ui.Show(func() bool {
								b := bundleSig.Get()
								return b != nil && len(b.Warnings) > 0
							}, func() {
								ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).
									Role(ui.RoleButton).Focusable().
									OnClick(func() { warningsOpen.Set(!warningsOpen.Peek()) }).
									Children(func() {
										ui.Text(func() string {
											b := bundleSig.Get()
											if b == nil {
												return ""
											}
											return locales.ImportWarningsToggle(len(b.Warnings))
										}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cWarning))
									})
							})
						})

						// Expandable warnings list
						ui.Show(warningsOpen.Get, func() {
							ui.Column().Style(portWarnBox).Children(func() {
								ui.For(func() []portability.ImportWarning {
									b := bundleSig.Get()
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

					// Options card (target folder + dedup)
					ui.Column().Style(dlgSection).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
							ui.Text(locales.ImportTargetFolderLabel()).Style(dlgLabel, s.NoShrink(true))
							ui.Select(targetFolderLabel, folderChoices()).
								Label(locales.ImportTargetFolderLabel()).
								Style(dlgSelect, s.Width(240))
						})
						ui.Column().Style(s.Gap(4), s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Checkbox(skipDuplicates, locales.ImportSkipDuplicates()).Style(s.FontSize(12.5))
								ui.Show(func() bool { return planMemo.Get().DuplicateCount > 0 }, func() {
									ui.Box().Style(portBadge, s.Background(cHoverBg), s.TextColor(cTextSecondary)).Children(func() {
										ui.Text(func() string {
											return locales.ImportDuplicatesDetected(planMemo.Get().DuplicateCount)
										})
									})
								})
							})
							ui.Text(locales.ImportSkipDuplicatesDesc()).Style(dlgHint, s.PaddingLeft(22), s.Wrap(true))
						})
					})
				})
			})

			// Step 4: Batch upload progress
			ui.Show(a.importBusy.Get, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text(locales.ImportProgressTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
						ui.Text(func() string {
							p := a.importProgress.Get()
							pct := 0
							if p.Total > 0 {
								pct = p.Done * 100 / p.Total
							}
							return fmt.Sprintf("%d / %d (%d%%)", p.Done, p.Total, pct)
						}).Style(s.FontSize(12), s.Font("SF Mono"), s.FontWeight(s.Semibold), s.TextColor(cAccent))
					})
					ui.Row().Style(portProgressTrack).Children(func() {
						ui.Box().Style(portProgressFill, s.Dynamic(func() s.Attr {
							p := a.importProgress.Get()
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
						p := a.importProgress.Get()
						return locales.ImportProgressBatch(p.Batch, p.TotalBatches)
					}).Style(dlgHint)
				})
			})

			ui.Show(func() bool { return importErr.Get() != "" }, func() {
				ui.Text(func() string { return importErr.Get() }).Style(dlgError, s.Wrap(true))
			})

			// Footer
			ui.Row().Style(dlgFoot).Children(func() {
				ui.Row().Style(dlgFootNote).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(12), s.Height(12))
					ui.Text(locales.ImportFootNote())
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
						OnClick(closeDlg).
						Children(func() { ui.Text(locales.CommonCancel()) })

					canImport := func() bool {
						if a.importBusy.Get() || needPassword.Get() {
							return false
						}
						return planMemo.Get().ToImportCount > 0
					}
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if canImport() {
							return dlgSave
						}
						return portSaveDisabled
					})).Role(ui.RoleButton).Label(locales.ImportDialogTitle()).Focusable().
						OnClick(submitImport).
						Children(func() {
							ui.Text(func() string {
								if a.importBusy.Get() {
									return locales.ImportBusy()
								}
								if needPassword.Get() {
									return locales.ImportSubmitNeedUnlock()
								}
								p := planMemo.Get()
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
